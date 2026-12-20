package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/planning"
	"projmo/internal/storage"
)

const SessionPath = ".projmo/imports/current.json"

type ImportArgs struct {
	Action string `json:"action" jsonschema:"preview, start or resume"`
}

type ImportResult struct {
	LegacyIDs []string          `json:"legacy_ids,omitempty" jsonschema:"Owner-confirmed historical IDs without primary records. Include with the catalog for review."`
	Review    string            `json:"review_id,omitempty" jsonschema:"Return only after owner approval of the proposed catalog"`
	Reasons   map[string]string `json:"reasons,omitempty" jsonschema:"Why each proposed key needs distinct lifecycle, numbering or metadata"`
	Catalog   *catalog.Config   `json:"catalog,omitempty" jsonschema:"Target project rules for the initial task"`
	Exclude   bool              `json:"exclude,omitempty" jsonschema:"Explicit exclusion from this import, with reason"`
}

type Session struct {
	Originals  map[string]string `json:"originals"`
	ID         string            `json:"import_id"`
	Exclusions map[string]string `json:"exclusions"`
}

func (e *Engine) Session() (Session, error) {
	s := Session{}
	b, err := e.Root.ReadFile(SessionPath)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	if s.ID == "" || s.Exclusions == nil {
		return s, errors.New("invalid import session")
	}
	return s, err
}

// The session can predate project.yaml. Keep a single filename readable
// across adoption, with one line per inventory entry for Git.
func (e *Engine) saveSession(s Session) error { return e.writeImport(SessionPath, s) }

func (e *Engine) writeImport(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return e.Write(p, append(b, '\n'))
}

func (e *Engine) ImportPMO(a ImportArgs) (map[string]any, error) {
	if a.Action == "preview" {
		r := e.Status()
		r["catalog"] = e.Config
		counts := map[string]int{}
		var sample []Finding
		for _, f := range e.Findings() {
			counts[f.Kind]++
			if len(sample) < 20 {
				sample = append(sample, f)
			}
		}
		r["counts"] = counts
		r["sample"] = sample
		r["next"] = "Call import_pmo with action start to begin or resume."
		return r, nil
	}
	if a.Action != "start" && a.Action != "resume" {
		return nil, errors.New("expected preview, start or resume")
	}
	_, err := e.Session()
	if errors.Is(err, fs.ErrNotExist) && a.Action == "start" {
		originals := map[string]string{}
		for p, d := range e.Observed {
			originals[p] = d.Hash
		}
		err = e.saveSession(Session{ID: uuid.NewString(), Exclusions: map[string]string{}, Originals: originals})
	}
	if err != nil {
		return nil, err
	}
	return e.nextImport(nil)
}

type Task struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Path         string    `json:"path,omitempty"`
	Inspect      []string  `json:"inspect,omitempty"`
	Findings     []Finding `json:"findings,omitempty"`
	Instructions string    `json:"instructions"`
}

func (e *Engine) task(s Session) (Task, int) {
	if !e.Managed {
		var inspect []string
		for _, p := range slices.Sorted(maps.Keys(e.Observed)) {
			if strings.EqualFold(path.Base(p), "README.md") && len(inspect) < 8 {
				inspect = append(inspect, p)
			}
		}
		if len(inspect) == 0 {
			for _, p := range slices.Sorted(maps.Keys(e.Observed)) {
				if e.Observed[p].Markdown() && len(inspect) < 6 {
					inspect = append(inspect, p)
				}
			}
		}
		return Task{ID: "catalog", Kind: "establish_catalog", Inspect: inspect, Instructions: "Read representative documents. Identify project needs, terminology and prefixes. Propose result.legacy_ids only for verified historical numbers without primary records. Ignore incidental mentions and link fragments. Group related evidence in recursive fallbacks. Propose separate types only for distinct lifecycles, numbering or required fields. Report result.catalog with types and fallbacks using root plus result.reasons by key. Show the returned review to the owner before confirming. Do not edit source files yet."}, len(e.Observed)
	}
	list := e.Findings()
	byPath := map[string][]Finding{}
	for _, f := range list {
		if (f.Kind == "review_path" || f.Kind == "review_identity") && e.State(f.Path) == "accepted" {
			continue
		}
		if _, ok := s.Exclusions[f.Path]; !ok {
			byPath[f.Path] = append(byPath[f.Path], f)
		}
	}
	// Interrupted moves can remove an unaccepted source before it reaches the event log.
	outstanding := maps.Clone(s.Originals)
	for _, ev := range e.Events {
		if ev.Import != s.ID {
			continue
		}
		for _, p := range ev.Moves {
			delete(outstanding, p)
		}
		for _, d := range ev.After {
			delete(outstanding, d.Path)
		}
	}
	for p := range outstanding {
		if _, excluded := s.Exclusions[p]; !excluded && e.Observed[p].Path == "" && e.Accepted[p].Path == "" {
			byPath[p] = []Finding{{Path: p, Kind: "missing", Detail: "unreported import source", Line: 0}}
		}
	}
	keys := slices.Sorted(maps.Keys(byPath))
	if len(keys) == 0 {
		return Task{}, 0
	}
	p := keys[0]
	// Prefer existing tracked records and Markdown to loose attachments.
	for _, k := range keys {
		if byPath[k][0].Kind == "missing" {
			p = k
			break
		}
		if e.Observed[k].Markdown() {
			p = k
			break
		}
	}
	id := "file-" + document.Hash([]byte(s.ID + p + e.Observed[p].Hash))[:16]
	task := Task{ID: id, Kind: "file", Path: p, Findings: byPath[p], Instructions: "Classify this file using guide. Preserve existing IDs. Keep valid paths and original bytes. Report metadata for files without front matter, attachment_to for evidence, and preserve required front matter for primary records. If moving, repair links and report changes including old_path for moves. Include related files in the same batch. For unclassified material use a fallback. Report result.exclude only for an explicit exclusion with a reason."}
	for _, f := range task.Findings {
		switch f.Kind {
		case "external", "review_path":
			task.Kind = "review_artifacts"
			task.Instructions = "Review the listed references in their ORIGINAL location. For authorized external evidence copy useful items under the PMO, summarize bulky reproducible outputs and remove unnecessary links. Never delete external originals. Record decisions in reason. File the document under the catalog and report all changed paths. Review path hints may be commands rather than dependencies."
		case "duplicate_id", "review_identity":
			task.Kind = "resolve_identity"
			task.Instructions = "Inspect both documents and their inbound links. Distinguish supporting evidence from a second primary claim. Preserve the original number and defer ambiguous ownership for a decision."
		case "missing":
			task.Kind = "recover"
			task.Instructions = "Check for a move, then report old_path and path together, restore the file or confirm an intentional deletion."
		}
	}
	return task, len(keys)
}

func (e *Engine) nextImport(receipt map[string]any) (map[string]any, error) {
	s, err := e.Session()
	if err != nil {
		return nil, err
	}
	t, left := e.task(s)
	m := map[string]any{"import_id": s.ID, "remaining": left, "excluded": s.Exclusions, "catalog": e.Config}
	if receipt != nil {
		maps.Copy(m, receipt)
	}
	if t.ID == "" {
		if err := e.Scan(true); err != nil {
			return nil, err
		}
		if revised, _ := e.task(s); revised.ID != "" {
			return e.nextImport(receipt)
		}
		if err = e.writeImport(".projmo/imports/task.json", Task{}); err != nil {
			return nil, err
		}
		m["state"] = "complete"
		if len(e.Warnings) > 0 {
			m["state"] = "needs_input"
			m["warnings"] = e.Warnings
		}
	} else {
		m["state"] = "in_progress"
		m["next_task"] = t
		// Persist the issued task so a move can be reported after its old path disappears.
		if err = e.writeImport(".projmo/imports/task.json", t); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (e *Engine) issued() (Task, error) {
	var t Task
	b, err := e.Root.ReadFile(".projmo/imports/task.json")
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	return t, err
}

func (e *Engine) checkTask(a ReportArgs) error {
	s, err := e.Session()
	if err != nil {
		return err
	}
	t, err := e.issued()
	if err != nil {
		return err
	}
	if a.Import != s.ID || a.Task != t.ID || t.ID == "" {
		return errors.New("stale import or task ID, call import_pmo resume")
	}
	if a.Result != nil {
		if len(a.Changes) > 0 {
			return errors.New("report decisions and file changes separately")
		}
		if t.Kind == "establish_catalog" && a.Result.Catalog != nil && !a.Result.Exclude && !e.Managed {
			return nil
		}
		if t.Path != "" && a.Result.Exclude && a.Result.Catalog == nil && len(a.Result.LegacyIDs) == 0 {
			return nil
		}
		return errors.New("unexpected result for import task")
	}
	for _, c := range a.Changes {
		if c.Path == t.Path || c.OldPath == t.Path && t.Path != "" {
			return nil
		}
	}
	return fmt.Errorf("include the issued path %s in changes", t.Path)
}

func (e *Engine) importDecision(a ReportArgs, digest string) (map[string]any, error) {
	t, err := e.issued()
	if err != nil {
		return nil, err
	}
	if a.Result.Catalog != nil {
		review, err := e.reviewCatalog(a)
		if err != nil {
			return nil, err
		}
		if a.Result.Review == "" {
			return review, nil
		}
		if review["review_id"] != a.Result.Review {
			return nil, errors.New("stale catalog review, propose again and obtain owner approval")
		}
		if !e.Managed {
			e.Portable = true
		}
		if err = e.SaveConfig(*a.Result.Catalog); err != nil {
			return nil, err
		}
	} else {
		s, err := e.Session()
		if err != nil {
			return nil, err
		}
		s.Exclusions[t.Path] = a.Reason
		if err = e.saveSession(s); err != nil {
			return nil, err
		}
	}
	receipt := map[string]any{"accepted": true, "task_id": a.Task}
	var claims []string
	if a.Result.Catalog != nil {
		receipt["review_id"] = a.Result.Review
		if len(a.Result.Reasons) > 0 {
			receipt["reasons"] = a.Result.Reasons
		}
		if len(a.Result.LegacyIDs) > 0 {
			claims = slices.Sorted(slices.Values(a.Result.LegacyIDs))
			receipt["claims_reviewed"] = true
		}
	}
	if err = e.AppendEvent(storage.Event{Claims: claims, Request: a.Request, Digest: digest, Reason: a.Reason, Receipt: receipt}); err != nil {
		return nil, err
	}
	return e.nextImport(receipt)
}

type CatalogSample struct {
	Kind     string   `json:"kind"`
	Reason   string   `json:"reason"`
	Count    int      `json:"count"`
	Examples []string `json:"examples"`
}

// Bind approval to a fresh inventory and the exact proposal. Counts describe
// placement candidates only. No record is accepted by the review.
func (e *Engine) reviewCatalog(a ReportArgs) (map[string]any, error) {
	cfg := *a.Result.Catalog
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := e.Scan(true); err != nil {
		return nil, err
	}
	samples := map[string]*CatalogSample{}
	for i, defs := range []map[string]catalog.Definition{cfg.Types, cfg.Fallbacks} {
		for k, d := range defs {
			if err := e.SafeDirectory(d.Directory()); err != nil {
				return nil, err
			}
			s := &CatalogSample{Kind: "type", Reason: strings.TrimSpace(a.Result.Reasons[k]), Examples: []string{}}
			if i == 1 {
				s.Kind = "fallback"
			}
			if s.Reason == "" {
				switch {
				case i == 1:
					s.Reason = "Group related material without numbering or a shared schema"
				case d.ID != nil:
					s.Reason = "Track primary records with the " + d.ID.Prefix + " sequence"
				default:
					s.Reason = "Shared record fields and lifecycle. Consider a fallback if no distinct rules are needed"
				}
			}
			samples[k] = s
		}
	}
	exceptions := []Finding{}
	hashes := map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(e.Observed)) {
		d := e.Observed[p]
		hashes[p] = d.Hash
		key := d.Type
		detail := ""
		if key != "" {
			if !cfg.Types[key].Accepts(p) {
				detail = "unknown type or outside its destination"
			}
		} else if !cfg.IsRegister(p) {
			typ, container, err := cfg.Infer(p)
			key = typ + container
			if err != nil {
				detail = err.Error()
			} else if key == "" {
				detail = "choose a destination or review as a register or artifact"
			}
		}
		if s := samples[key]; s != nil && detail == "" {
			s.Count++
			if len(s.Examples) < 3 {
				s.Examples = append(s.Examples, p)
			}
			if def, typed := cfg.Types[key]; typed {
				if def.ID != nil && d.ID == "" {
					detail = "verify primary identity or specify attachment_to"
				}
				for _, k := range def.Required {
					if k == "type" && def.Root != "" && def.ID == nil {
						continue
					}
					if d.Fields[k] == nil {
						detail = "review required fields including " + k
						break
					}
				}
				if err := def.ValidatePriority(d); err != nil {
					detail = err.Error()
				}
				if def.Task && d.ID != "" {
					if _, err := planning.ParseEffort(d, e.rangesEnabled()); err != nil {
						detail = err.Error()
					}
				}
				if !def.Statuses.Allows(d.Status) {
					detail = "review status or attachment owner"
				}
			}
		}
		if detail != "" {
			exceptions = append(exceptions, Finding{Path: p, Kind: "placement", Detail: detail, Line: 0})
		}
	}
	for _, f := range e.Findings() {
		if f.Kind != "unregistered" {
			exceptions = append(exceptions, f)
		}
	}
	sources, err := e.legacySources(cfg, a.Result.LegacyIDs)
	if err != nil {
		return nil, err
	}
	token := document.Hash(document.Encode([]any{a.Import, cfg, a.Result.Reasons, a.Result.LegacyIDs, hashes, e.Warnings}))
	task := Task{ID: a.Task, Kind: "review_catalog", Instructions: "Show counts, examples, reasons, exceptions and any legacy_ids with sources to the owner. Include only confirmed historical numbers missing primary records. Revise and resubmit if needed. Only after approval report the same catalog, legacy_ids and reasons with result.review_id, a new request_id and the decision in reason."}
	return map[string]any{"state": "review_catalog", "accepted": false, "import_id": a.Import, "review_id": token, "next_task": task, "catalog": cfg, "entries": samples, "legacy_ids": sources, "exceptions": exceptions, "warnings": e.Warnings}, nil
}
