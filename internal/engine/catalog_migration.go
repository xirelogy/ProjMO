package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/storage"
)

const PendingCatalog = ".projmo/pending-catalog.json"

// Only this temporary journal contains Markdown. The permanent event retains
// the usual metadata, paths and hashes, plus the catalog transition.
type catalogPlan struct {
	Conflicts  []Finding `json:",omitempty"`
	Intent     string
	Count      int
	ConfigHash string
	Config     catalog.Config
	Event      storage.Event
	Writes     map[string]string
}

type CatalogJournal struct {
	Digest string
	Plan   json.RawMessage
}

func (e *Engine) changeCatalog(a CatalogArgs) (map[string]any, error) {
	if !e.Managed || a.Definition != nil && a.Action != "consolidate" || a.Key == "" || (a.Kind != "type" && a.Kind != "fallback") {
		return nil, errors.New("expected a managed catalog, kind and existing key")
	}
	digest := document.Hash(document.Encode(a))
	intent := a
	intent.Plan, intent.Reason, intent.Request = "", "", ""
	fingerprint := document.Hash(document.Encode(intent))
	if a.Plan != "" {
		if strings.TrimSpace(a.Reason) == "" || strings.TrimSpace(a.Request) == "" {
			return nil, errors.New("apply requires a reason and request_id")
		}
		if data, err := e.Root.ReadFile(PendingCatalog); err == nil {
			var j CatalogJournal
			var plan catalogPlan
			if json.Unmarshal(data, &j) != nil || j.Digest != digest || document.Hash(j.Plan) != a.Plan || json.Unmarshal(j.Plan, &plan) != nil || plan.Intent != fingerprint {
				return nil, errors.New("pending migration requires the original apply arguments")
			}
			return e.finishCatalog(&plan, a, digest)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if m, err := e.Retry(a.Request, digest); m != nil || err != nil {
			return m, err
		}
	}
	if err := e.Scan(true); err != nil {
		return nil, err
	}
	plan, err := e.PlanCatalog(a)
	if err != nil {
		return nil, err
	}
	plan.Intent = fingerprint
	raw := document.Encode(plan)
	token := document.Hash(raw)
	if a.Plan == "" {
		return map[string]any{"affected": plan.affected(), "conflicts": append([]Finding{}, plan.Conflicts...), "plan_id": token, "catalog": plan.Config, "change": plan.Event.CatalogChange, "moves": plan.Event.Moves, "documents": plan.Writes}, nil
	}
	if len(plan.Conflicts) > 0 {
		return nil, fmt.Errorf("resolve conflicts before applying: %s", plan.Conflicts[0].Path)
	}
	if token != a.Plan {
		return nil, errors.New("catalog plan is stale or arguments changed, preview again")
	}
	if err := e.Write(PendingCatalog, document.Encode(CatalogJournal{digest, raw})); err != nil {
		return nil, err
	}
	return e.finishCatalog(plan, a, digest)
}

func (e *Engine) PlanCatalog(a CatalogArgs) (*catalogPlan, error) {
	if a.Action == "consolidate" {
		return e.consolidation(a)
	}
	if len(e.Warnings) > 0 {
		return nil, fmt.Errorf("resolve scan warning before migration: %s", e.Warnings[0])
	}
	for p := range e.Accepted {
		if e.State(p) != "accepted" {
			return nil, fmt.Errorf("reconcile %s before migration", p)
		}
	}
	for p := range e.Observed {
		if _, ok := e.Accepted[p]; !ok {
			return nil, fmt.Errorf("file %s is unregistered, reconcile before migration", p)
		}
	}
	for p := range a.Documents {
		if !e.Accepted[p].Markdown() {
			return nil, fmt.Errorf("expected existing Markdown path %s", p)
		}
	}
	cfg := e.Config
	cfg.Types = maps.Clone(cfg.Types)
	cfg.Fallbacks = maps.Clone(cfg.Fallbacks)
	defs := cfg.Types
	if a.Kind == "fallback" {
		defs = cfg.Fallbacks
	}
	old, ok := defs[a.Key]
	if !ok {
		return nil, fmt.Errorf("unknown %s %q", a.Kind, a.Key)
	}
	target, exists := defs[a.Target]
	switch a.Action {
	case "delete":
		if a.Target != "" || len(a.Mapping)+len(a.Documents) > 0 {
			return nil, errors.New("delete only accepts an empty catalog entry")
		}
	case "rename":
		if exists || a.Target == "" || len(a.Mapping)+len(a.Documents) > 0 {
			return nil, errors.New("rename requires a new key and keeps existing paths and IDs")
		}
		defs[a.Target] = old
	case "migrate":
		if old.Task != target.Task {
			return nil, errors.New("task and non-task catalogs cannot be merged")
		}
		if old.Batch != target.Batch {
			return nil, errors.New("batch and non-batch catalogs cannot be merged")
		}
		if !exists || a.Target == a.Key || (old.ID == nil) != (target.ID == nil) {
			return nil, errors.New("migrate requires a different existing destination with compatible numbering")
		}
	}
	delete(defs, a.Key)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	change := &storage.CatalogChange{Action: a.Action, Kind: a.Kind, Key: a.Key, Target: a.Target, Mapping: a.Mapping, Previous: old}
	raw, err := e.Root.ReadFile(catalog.ConfigFile)
	if err != nil {
		return nil, err
	}
	plan := &catalogPlan{Count: len(e.Events), ConfigHash: document.Hash(raw), Config: cfg, Writes: map[string]string{}, Event: storage.Event{CatalogChange: change, Moves: map[string]string{}}}
	paths, err := e.catalogDestinations(a, old, target)
	if err != nil {
		return nil, err
	}
	if a.Action == "delete" {
		return plan, nil
	}
	if err := e.prepareCatalogFiles(a, plan, paths); err != nil {
		return nil, err
	}
	return plan, nil
}

func (e *Engine) catalogDestinations(a CatalogArgs, old, target catalog.Definition) (map[string]string, error) {
	paths := map[string]string{}
	owners := map[string]document.Doc{}
	occupied := map[string]bool{}
	used := map[string]bool{}
	for _, ev := range e.Events {
		for _, d := range ev.After {
			if d.ID != "" {
				used[d.ID] = true
				occupied[numberKey(d.ID)] = true
			}
		}
		for _, id := range ev.Claims {
			occupied[numberKey(id)] = true
		}
	}
	for _, ev := range e.Events {
		if r := ev.Reservation; r != nil {
			occupied[numberKey(r.ID)] = true
			if !used[r.ID] && a.Kind == "type" && r.Type == a.Key {
				return nil, fmt.Errorf("outstanding reservation %s prevents retiring %s", r.ID, a.Key)
			}
		}
	}
	for p, d := range e.Accepted {
		if d.ID != "" {
			owners[d.ID] = d
		}
		if d.Type != a.Key && d.Container != a.Key {
			continue
		}
		if a.Action == "delete" {
			return nil, fmt.Errorf("cannot delete populated %s, including %s", a.Key, p)
		}
		if a.Action != "migrate" {
			continue
		}
		if d.ID != "" && a.Mapping[d.ID] == "" {
			return nil, fmt.Errorf("missing mapping for %s", d.ID)
		}
		if target.Root != "" && target.Accepts(p) {
			continue
		}
		if old.Root != "" || target.Root != "" {
			return nil, fmt.Errorf("move %s to a compatible root explicitly before migration", p)
		}
		before, after, _ := strings.Cut(old.Path, "{slug}")
		slug := strings.TrimSuffix(strings.TrimPrefix(p, before), after)
		dest := strings.Replace(target.Path, "{slug}", slug, 1)
		if !catalog.Matches(old.Path, p) || !document.Source(dest) || !catalog.Matches(target.Path, dest) {
			return nil, fmt.Errorf("invalid destination for %s", p)
		}
		if p != dest {
			if _, err := e.Root.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("destination occupied or inaccessible: %s", dest)
			}
		}
		paths[p] = dest
	}
	for id, next := range a.Mapping {
		d, ok := owners[id]
		if !ok || target.ID == nil || a.Kind != "type" || (d.Type != a.Key && d.Type != a.Target) {
			return nil, fmt.Errorf("invalid mapping source %q", id)
		}
		n, err := strconv.ParseInt(strings.TrimPrefix(next, target.ID.Prefix+"-"), 10, 64)
		if err != nil || n < 1 || n > maxSequence || fmt.Sprintf("%s-%0*d", target.ID.Prefix, target.ID.Digits, n) != next {
			return nil, fmt.Errorf("invalid destination ID %q", next)
		}
		if occupied[numberKey(next)] && a.Mapping[next] == "" {
			return nil, fmt.Errorf("ID %s is already occupied", next)
		}
	}
	return paths, nil
}

// A retry may see either side of each file replacement. Never overwrite a
// third version, including a file added at a destination after interruption.
func (e *Engine) finishCatalog(plan *catalogPlan, a CatalogArgs, digest string) (map[string]any, error) {
	ev := plan.Event
	receipt, err := e.Retry(a.Request, digest)
	if err != nil {
		return nil, err
	}
	if len(e.Events) != plan.Count && !(receipt != nil && len(e.Events) == plan.Count+1) {
		return nil, errors.New("event log changed during migration")
	}
	raw, err := e.Root.ReadFile(catalog.ConfigFile)
	if err != nil {
		return nil, err
	}
	final, err := catalog.Encode(plan.Config, e.Portable, e.rangesEnabled())
	if err != nil {
		return nil, err
	}
	if document.Hash(raw) != plan.ConfigHash && string(raw) != string(final) {
		return nil, errors.New("catalog edited during migration")
	}
	before := map[string]string{}
	for _, d := range ev.Before {
		before[d.Path] = d.Hash
		if a.Action == "consolidate" {
			if err := e.safeFile(d.Path); err != nil {
				return nil, err
			}
			current, _, err := e.readObserved(d.Path)
			if err != nil || current.Hash != d.Hash {
				return nil, fmt.Errorf("source changed during consolidation: %s", d.Path)
			}
		}
	}
	for _, p := range slices.Sorted(maps.Keys(plan.Writes)) {
		body := plan.Writes[p]
		b, err := e.Root.ReadFile(p)
		if err == nil && string(b) == body {
			continue
		}
		newPath := errors.Is(err, fs.ErrNotExist) && before[p] == ""
		unchanged := err == nil && document.Hash(b) == before[p]
		if !newPath && !unchanged {
			return nil, fmt.Errorf("unexpected content at %s during migration", p)
		}
		if err := e.Write(p, []byte(body)); err != nil {
			return nil, err
		}
	}
	for _, p := range ev.Moves {
		b, err := e.Root.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || document.Hash(b) != before[p] {
			return nil, fmt.Errorf("source changed during migration: %s", p)
		}
		if err := e.Root.Remove(p); err != nil {
			return nil, err
		}
		if dir := path.Dir(p); dir != "." {
			// A shared or nonempty directory is retained.
			_ = e.Root.Remove(dir)
		}
	}
	if err := e.SaveConfig(plan.Config); err != nil {
		return nil, err
	}
	if receipt == nil {
		ev.Request, ev.Digest, ev.Reason = a.Request, digest, a.Reason
		ev.Receipt = map[string]any{"accepted": true, "change_id": plan.Count + 1, "plan_id": a.Plan, "updated": plan.affected()}
		if err := e.AppendEvent(ev); err != nil {
			return nil, err
		}
		receipt = ev.Receipt
	}
	if err := e.publishEvent(ev, nil); err != nil {
		return nil, err
	}
	if err := e.Scan(true); err != nil {
		return nil, err
	}
	if err := e.Root.Remove(PendingCatalog); err != nil {
		return nil, err
	}
	return receipt, nil
}

func (p *catalogPlan) affected() []string {
	paths := []string{}
	for _, d := range p.Event.After {
		paths = append(paths, d.Path)
	}
	return paths
}

// A consolidation changes membership only. Unrelated records (including dirty
// registers) never enter its write set or need their source rewritten.
func (e *Engine) consolidation(a CatalogArgs) (*catalogPlan, error) {
	if a.Kind != "fallback" || len(a.Sources) == 0 || a.Target != "" || a.Mapping != nil || a.Documents != nil {
		return nil, errors.New("consolidate requires fallback destination key and source keys")
	}
	cfg := e.Config
	cfg.Fallbacks = maps.Clone(cfg.Fallbacks)
	dest, exists := cfg.Fallbacks[a.Key]
	if exists == (a.Definition != nil) {
		return nil, errors.New("supply a root definition only for a new destination")
	}
	if !exists {
		dest = *a.Definition
	}
	if !dest.Nested() {
		return nil, errors.New("destination must be a recursive fallback")
	}
	if err := e.SafeDirectory(dest.Directory()); err != nil {
		return nil, err
	}
	change := &storage.CatalogChange{Action: a.Action, Kind: a.Kind, Key: a.Key, Target: a.Key, Sources: map[string]catalog.Definition{}}
	for _, key := range a.Sources {
		old, ok := cfg.Fallbacks[key]
		if !ok || key == a.Key {
			return nil, fmt.Errorf("invalid or repeated source %q", key)
		}
		change.Sources[key] = old
		dest.Default = dest.Default || old.Default
		delete(cfg.Fallbacks, key)
	}
	cfg.Fallbacks[a.Key] = dest
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	raw, err := e.Root.ReadFile(catalog.ConfigFile)
	if err != nil {
		return nil, err
	}
	plan := &catalogPlan{Count: len(e.Events), ConfigHash: document.Hash(raw), Config: cfg, Writes: map[string]string{}, Event: storage.Event{CatalogChange: change, Moves: map[string]string{}}}
	for _, p := range slices.Sorted(maps.Keys(e.Accepted)) {
		d := e.Accepted[p]
		if _, ok := change.Sources[d.Container]; !ok {
			continue
		}
		if !dest.Accepts(p) {
			plan.Conflicts = append(plan.Conflicts, Finding{Path: p, Kind: "outside_root", Detail: dest.Root, Line: 0})
		}
		if state := e.State(p); state != "accepted" {
			plan.Conflicts = append(plan.Conflicts, Finding{Path: p, Kind: state, Detail: "reconcile before consolidation", Line: 0})
		}
		plan.Event.Before = append(plan.Event.Before, d)
		d.Container = a.Key
		n, _ := strconv.Atoi(strings.TrimPrefix(d.Version, "v"))
		d.Version = fmt.Sprintf("v%d", n+1)
		plan.Event.After = append(plan.Event.After, d)
	}
	return plan, nil
}
