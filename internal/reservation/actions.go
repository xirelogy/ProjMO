package reservation

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"projmo/internal/document"
)

type Create struct {
	Targets   []string          `json:"targets" jsonschema:"Direct record IDs or relative file paths. Reserve the smallest practical scope."`
	Revisions map[string]string `json:"revisions" jsonschema:"Observed reservation revision for each requested target."`
	Purpose   string            `json:"purpose"`
	Reason    string            `json:"reason"`
	TTL       *int64            `json:"ttl_minutes,omitempty" jsonschema:"Positive duration from now. Defaults to 30 minutes."`
	Request   string            `json:"request_id"`
}

type Renew struct {
	ID      string `json:"reservation_id"`
	TTL     *int64 `json:"ttl_minutes,omitempty"`
	Request string `json:"request_id"`
}

type Release struct {
	ID      string `json:"reservation_id"`
	Reason  string `json:"reason"`
	Request string `json:"request_id"`
}

type Action struct {
	Kind      string
	Request   string
	ID        string
	Reason    string
	Purpose   string
	TTL       *int64
	Targets   []string
	Revisions map[string]string
}

type Review struct {
	Entry  Entry
	digest string
}

func (t *transaction) review(r Entry, actor Identity, digest string) Review {
	tokens := []string{digest, actor.instance, r.Revision}
	for _, k := range r.Targets {
		tokens = append(tokens, t.Revision(k))
	}
	return Review{r, document.Hash(document.Encode(tokens))}
}

func expiry(now time.Time, ttl *int64) (time.Time, error) {
	n := int64(30)
	if ttl != nil {
		n = *ttl
	}
	if n <= 0 || n > int64((1<<63-1)/time.Minute) {
		return time.Time{}, errors.New("supply a positive ttl_minutes within the supported duration range")
	}
	return now.Add(time.Duration(n) * time.Minute), nil
}

type Result map[string]any

func (s Snapshot) List(targets []string) Result {
	revisions := map[string]string{}
	for _, target := range targets {
		revisions[target] = s.Revision(target)
	}
	active := []Entry{}
	for _, r := range s.Active {
		for _, target := range r.Targets {
			if len(targets) == 0 || slices.Contains(targets, target) {
				active = append(active, r)
				if len(targets) == 0 {
					for _, k := range r.Targets {
						revisions[k] = s.Revision(k)
					}
				}
				break
			}
		}
	}
	return Result{"reservations": active, "revisions": revisions}
}

// Apply returns a review instead of performing an unapproved revocation.
// The caller must leave all PMO and database locks before asking the user.
func Apply(root *os.Root, actor Identity, a Action, approved *Review) (Result, *Review, error) {
	return apply(root, actor, a, approved, time.Now)
}

func apply(root *os.Root, actor Identity, a Action, approved *Review, clock func() time.Time) (Result, *Review, error) {
	if actor.instance == "" || strings.TrimSpace(a.Request) == "" {
		return nil, nil, errors.New("a unique request_id is required")
	}
	if a.Kind != "renew" && strings.TrimSpace(a.Reason) == "" {
		return nil, nil, errors.New("provide a nonempty reason")
	}
	digest := document.Hash(document.Encode(a))
	var result Result
	var review *Review
	err := transact(root, clock, func(t *transaction) error {
		var prior string
		var raw []byte
		err := t.QueryRow("SELECT digest,result FROM receipts WHERE request=?", a.Request).Scan(&prior, &raw)
		if err == nil {
			if prior != digest {
				return errors.New("request_id already used for another reservation operation")
			}
			return json.Unmarshal(raw, &result)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var r Entry
		if a.Kind == "reserve" {
			if len(a.Targets) == 0 || len(a.Targets) != len(a.Revisions) || strings.TrimSpace(a.Purpose) == "" {
				return errors.New("supply a purpose and one observed revision per target")
			}
			for _, k := range a.Targets {
				if a.Revisions[k] != t.Revision(k) {
					result = t.List(a.Targets)
					result["reserved"] = false
					result["reason"] = "reservation_state_changed"
					result["next_action"] = "Review current reservations and retry with the new revisions and a fresh request_id if compatible."
					return nil
				}
			}
			r = Entry{ID: uuid.NewString(), PID: actor.PID, owner: actor.instance, Created: t.now, Targets: a.Targets, Reason: a.Reason, Purpose: a.Purpose}
		} else {
			for _, entry := range t.Active {
				if entry.ID == a.ID {
					r = entry
					break
				}
			}
			if r.ID == "" {
				return errors.New("reservation expired, released or unknown. No action needed")
			}
			if a.Kind == "revoke" {
				if r.HeldBy(actor) {
					return errors.New("use release_reservation for your own reservation")
				}
				current := t.review(r, actor, digest)
				if approved == nil {
					review = &current
					return nil
				}
				if approved.digest != current.digest {
					return errors.New("reservation changed during approval. Refresh and request a new review")
				}
				if _, err = t.Exec("INSERT INTO revocations VALUES (?,?,?,?)", string(document.Encode(r)), actor.PID, a.Reason, t.now.Format(time.RFC3339Nano)); err != nil {
					return err
				}
				if _, err = t.Exec("DELETE FROM revocations WHERE rowid NOT IN (SELECT rowid FROM revocations ORDER BY rowid DESC LIMIT 100)"); err != nil {
					return err
				}
			} else if !r.HeldBy(actor) {
				return errors.New("another process holds this reservation. Contact the holder, wait for expiry or request user approval via revoke_reservation")
			}
		}
		result = Result{"reservation_id": r.ID}
		switch a.Kind {
		case "reserve", "renew":
			r.Expires, err = expiry(t.now, a.TTL)
			if err != nil {
				return err
			}
			r.Revision = uuid.NewString()
			result["reserved"] = true
			result["reservation"] = r
		case "release", "revoke":
			result["released"] = true
		default:
			return errors.New("unknown reservation action")
		}
		if err = t.change(r, a.Kind == "release" || a.Kind == "revoke"); err != nil {
			return err
		}
		revisions := map[string]string{}
		for _, k := range r.Targets {
			revisions[k] = t.Revision(k)
		}
		result["revisions"] = revisions
		_, err = t.Exec("INSERT INTO receipts VALUES(?,?,?)", a.Request, digest, string(document.Encode(result)))
		return err
	})
	if err != nil {
		if errors.Is(err, errUnavailable) {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("%w. Refresh reservations before retrying", err)
	}
	return result, review, nil
}
