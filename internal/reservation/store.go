// Package reservation coordinates advisory work on one local PMO. It has
// no dependency on accepted events, query caches or transport sessions.
package reservation

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"projmo/internal/document"
	"projmo/internal/storage"
)

const Unavailable = "Reservations unavailable. Check private .projmo/.live storage and the final /.live/ ignore rule, then refresh reservations before retrying."

var errUnavailable = errors.New(Unavailable)

// Identity is supplied by the server. Only the PID is published.
type Identity struct {
	PID      int
	instance string
}

func NewIdentity() Identity { return Identity{os.Getpid(), uuid.NewString()} }

type Entry struct {
	ID       string    `json:"reservation_id"`
	Revision string    `json:"revision"`
	PID      int       `json:"holder_pid"`
	Targets  []string  `json:"targets"`
	Purpose  string    `json:"purpose"`
	Reason   string    `json:"reason"`
	Created  time.Time `json:"created_at"`
	Expires  time.Time `json:"expires_at"`
	owner    string
}

func (r Entry) HeldBy(id Identity) bool { return id.instance != "" && r.owner == id.instance }

type Snapshot struct {
	Active     []Entry
	generation string
	revisions  map[string]string
}

func (s Snapshot) Revision(target string) string {
	return document.Hash(document.Encode([]string{s.generation, target, s.revisions[target]}))
}

func (s Snapshot) For(target string) []Entry {
	rows := []Entry{}
	for _, r := range s.Active {
		if slices.Contains(r.Targets, target) {
			rows = append(rows, r)
		}
	}
	return rows
}

type transaction struct {
	*sql.Tx
	Snapshot
	now time.Time
}

// Reopen by name on every operation. A long-running server must never keep
// serving a removed .live database after a workspace restore.
func transact(root *os.Root, clock func() time.Time, fn func(*transaction) error) error {
	path, err := storage.ReservationDatabase(root)
	if err != nil {
		return errUnavailable
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate&_pragma=busy_timeout(3000)&_pragma=trusted_schema(OFF)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return errUnavailable
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return errUnavailable
	}
	defer tx.Rollback()
	t := &transaction{Tx: tx, now: clock().UTC()}
	if err = t.load(); err != nil {
		return fmt.Errorf("%w %w", errUnavailable, err)
	}
	if err = fn(t); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("%w %w", errUnavailable, err)
	}
	return nil
}

func (t *transaction) load() error {
	_, err := t.Exec(`
 CREATE TABLE IF NOT EXISTS generation (singleton INTEGER PRIMARY KEY CHECK(singleton=1), id TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS revisions (target TEXT PRIMARY KEY, nonce TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS active (id TEXT PRIMARY KEY, owner TEXT NOT NULL, entry TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS receipts (request TEXT PRIMARY KEY, digest TEXT NOT NULL, result TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS revocations (entry TEXT NOT NULL, requester INTEGER NOT NULL, justification TEXT NOT NULL, revoked_at TEXT NOT NULL);
 `)
	if err != nil {
		return err
	}
	err = t.QueryRow("SELECT id FROM generation WHERE singleton=1").Scan(&t.generation)
	if errors.Is(err, sql.ErrNoRows) {
		t.generation = uuid.NewString()
		_, err = t.Exec("INSERT INTO generation VALUES (1,?)", t.generation)
	}
	if err != nil {
		return err
	}
	t.Active = []Entry{}
	t.revisions = map[string]string{}
	rows, err := t.Query("SELECT target,nonce FROM revisions")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var target, nonce string
		if err = rows.Scan(&target, &nonce); err != nil {
			return err
		}
		t.revisions[target] = nonce
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = t.Query("SELECT owner,entry FROM active ORDER BY rowid")
	if err != nil {
		return err
	}
	defer rows.Close()
	var expired []Entry
	for rows.Next() {
		var r Entry
		var data []byte
		if err = rows.Scan(&r.owner, &data); err != nil {
			return err
		}
		if err = json.Unmarshal(data, &r); err != nil {
			return err
		}
		if !r.Expires.After(t.now) {
			expired = append(expired, r)
		} else {
			t.Active = append(t.Active, r)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, r := range expired {
		if err = t.change(r, true); err != nil {
			return err
		}
	}
	return nil
}

// Change each affected target's nonce even when its last holder leaves.
// This prevents a create/release cycle from restoring an old empty revision.
func (t *transaction) change(r Entry, remove bool) error {
	var err error
	if remove {
		_, err = t.Exec("DELETE FROM active WHERE id=?", r.ID)
	} else {
		_, err = t.Exec("INSERT OR REPLACE INTO active VALUES (?,?,?)", r.ID, r.owner, string(document.Encode(r)))
	}
	if err != nil {
		return err
	}
	for _, target := range r.Targets {
		token := uuid.NewString()
		if _, err = t.Exec("INSERT OR REPLACE INTO revisions VALUES (?,?)", target, token); err != nil {
			return err
		}
		t.revisions[target] = token
	}
	return nil
}

func Inspect(root *os.Root) (Snapshot, error) {
	var s Snapshot
	err := transact(root, time.Now, func(t *transaction) error { s = t.Snapshot; return nil })
	return s, err
}
