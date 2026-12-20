package engine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"projmo/internal/catalog"
)

// numberKey compares identities independently of prefix case and zero padding.
// Use the last hyphen because prefixes can themselves contain hyphens.
func numberKey(id string) string {
	i := strings.LastIndexByte(id, '-')
	if i <= 0 || i == len(id)-1 {
		return id
	}
	digits := id[i+1:]
	if strings.Trim(digits, "0123456789") != "" {
		return id
	}
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		digits = "0"
	}
	return strings.ToUpper(id[:i]) + "-" + digits
}

const maxSequence = 999999999999999999

// The counter comes from accepted history. Pre-fix imports stored every
// Markdown mention as a claim without provenance. Keep those individual
// numbers occupied, but never use them to infer a sequence boundary.
func (e *Engine) nextNumber(def catalog.Number, corrects string) (string, error) {
	prefix := strings.ToUpper(def.Prefix) + "-"
	occupied := map[string]bool{}
	retired := map[string]bool{}
	if corrects != "" {
		retired[numberKey(corrects)] = true
	}
	for _, ev := range e.Events {
		if r := ev.Reservation; r != nil && r.Corrects != "" {
			retired[numberKey(r.Corrects)] = true
		}
	}
	var last int64
	advance := func(id string) {
		k := numberKey(id)
		if !strings.HasPrefix(k, prefix) || retired[k] {
			return
		}
		suffix := k[len(prefix):]
		if suffix == "" || strings.Trim(suffix, "0123456789") != "" {
			return
		}
		n, err := strconv.ParseInt(suffix, 10, 64)
		if err != nil {
			last = maxSequence
			return
		}
		last = max(last, n)
	}
	for _, ev := range e.Events {
		if ev.Reservation != nil {
			advance(ev.Reservation.ID)
		}
		for _, d := range ev.After {
			advance(d.ID)
		}
		for _, id := range ev.Claims {
			if ev.Receipt["claims_reviewed"] == true {
				advance(id)
			}
			occupied[numberKey(id)] = true
		}
	}
	for last < maxSequence {
		last++
		id := fmt.Sprintf("%s-%0*d", def.Prefix, def.Digits, last)
		k := numberKey(id)
		if retired[k] || occupied[k] {
			continue
		}
		if corrects != "" {
			previous, err := strconv.ParseInt(strings.TrimPrefix(numberKey(corrects), prefix), 10, 64)
			if err != nil || last >= previous {
				return "", errors.New("no lower sequence number available for correction")
			}
		}
		// A pending edit is evidence of a potential collision, never authority
		// to advance the sequence. Require reconciliation before issuing this ID.
		for path, d := range e.Observed {
			if numberKey(d.ID) == k {
				return "", fmt.Errorf("%s is declared in %s. Reconcile or adopt the record before reserving", id, path)
			}
		}
		return id, nil
	}
	return "", errors.New("sequence exhausted")
}

// legacySources binds owner-confirmed register-only IDs to evidence shown
// during catalog review. Raw Markdown matches never set the counter.
func (e *Engine) legacySources(cfg catalog.Config, ids []string) (map[string]string, error) {
	sources := map[string]string{}
	if len(ids) == 0 {
		return sources, nil
	}
	prefixes := map[string]bool{}
	for _, d := range cfg.Types {
		if d.ID != nil {
			prefixes[d.ID.Prefix] = true
		}
	}
	selected := map[string]string{}
	for _, id := range ids {
		i := strings.LastIndexByte(id, '-')
		if i <= 0 || !prefixes[id[:i]] || strings.Trim(id[i+1:], "0123456789") != "" {
			return nil, fmt.Errorf("invalid historical ID %q", id)
		}
		n, err := strconv.ParseInt(id[i+1:], 10, 64)
		if err != nil || n < 1 || n > maxSequence {
			return nil, fmt.Errorf("invalid historical ID %q", id)
		}
		k := numberKey(id)
		if selected[k] != "" {
			return nil, fmt.Errorf("duplicate historical ID %q", id)
		}
		selected[k] = id
		sources[id] = ""
	}
	for p, d := range e.Observed {
		if id := selected[numberKey(d.ID)]; id != "" {
			return nil, fmt.Errorf("%s already has a primary record, adopt it instead", id)
		}
		for _, id := range d.Claims {
			if prev, ok := sources[id]; ok && (prev == "" || p < prev) {
				sources[id] = p
			}
		}
	}
	for _, id := range ids {
		if sources[id] == "" {
			return nil, fmt.Errorf("no source for historical ID %s", id)
		}
	}
	return sources, nil
}
