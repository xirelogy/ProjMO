package engine

import (
	"fmt"
	"maps"
	"slices"

	"projmo/internal/catalog"
	"projmo/internal/reservation"
)

// ReservationTarget uses accepted identity even when the working file has
// unreported front matter edits. Unnumbered files are scoped to their path.
func (e *Engine) ReservationTarget(path string) string {
	if id := e.Accepted[path].ID; id != "" {
		return id
	}
	return path
}

// Normalize paths and IDs before comparing revisions. A stale or missing
// revision must never be replaced with a fresh one on the caller's behalf.
func (e *Engine) DirectTargets(names []string, revisions map[string]string) ([]string, map[string]string, error) {
	targets := make([]string, 0, len(names))
	tokens := map[string]string{}
	for _, name := range names {
		doc, err := e.Resolve(name)
		if err != nil {
			return nil, nil, err
		}
		k := e.ReservationTarget(doc.Path)
		if _, ok := tokens[k]; ok {
			return nil, nil, fmt.Errorf("duplicate target %s", k)
		}
		tokens[k] = revisions[k]
		if tokens[k] == "" {
			tokens[k] = revisions[name]
		}
		targets = append(targets, k)
	}
	return targets, tokens, nil
}

// Before an edit, retain the old identity so reports of deletions and
// moves can warn about existing reservations even after publication.
func (e *Engine) ReportTargets(a ReportArgs) []string {
	var targets []string
	for _, c := range a.Changes {
		for _, p := range []string{c.OldPath, c.Path} {
			if p != "" {
				targets = append(targets, e.ReservationTarget(p))
			}
		}
	}
	return targets
}

// Annotate attaches advisory state only to outgoing responses. In particular,
// a report's saved receipt must never acquire local reservation metadata.
func (e *Engine) Annotate(result map[string]any, actor reservation.Identity, args any, reportTargets []string) map[string]any {
	if !e.Managed || result == nil {
		return result
	}
	out := maps.Clone(result)
	snap, err := reservation.Inspect(e.Root)
	if err != nil {
		out["reservations_unavailable"] = reservation.Unavailable
		return out
	}
	attach := func(m map[string]any, path string) {
		target := e.ReservationTarget(path)
		m["reservation_target"] = target
		m["reservation_revision"] = snap.Revision(target)
		m["reservations"] = snap.For(target)
	}
	switch a := args.(type) {
	case ReadArgs:
		if d, err := e.Resolve(a.Path); err == nil {
			attach(out, d.Path)
		}
	case PathArgs:
		if d, err := e.Resolve(a.Path); err == nil {
			attach(out, d.Path)
		}
	case catalog.GuideArgs:
		if a.Path != "" {
			attach(out, a.Path)
		}
	case SearchArgs:
		rows, _ := out["results"].([]map[string]any)
		for _, row := range rows {
			if p, _ := row["path"].(string); p != "" {
				attach(row, p)
			}
		}
	case ReportArgs:
		var overlaps []reservation.Entry
		for _, r := range snap.Active {
			if !r.HeldBy(actor) && slices.ContainsFunc(r.Targets, func(k string) bool { return slices.Contains(reportTargets, k) }) {
				overlaps = append(overlaps, r)
			}
		}
		if len(overlaps) > 0 {
			out["reservation_warnings"] = overlaps
		}
	default:
		out["active_reservations"] = len(snap.Active)
		out["reservation_holder_pid"] = actor.PID
	}
	return out
}
