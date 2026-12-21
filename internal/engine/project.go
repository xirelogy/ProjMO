package engine

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/planning"
	"projmo/internal/storage"
)

func (e *Engine) rangesEnabled() bool { return e.schema >= catalog.RangeSchema }

func (e *Engine) loadConfig() error {
	file, err := catalog.Load(e.Root)
	if err != nil {
		return err
	}
	portable := file.Schema >= catalog.PortableSchema
	if e.Portable != portable {
		e.Log = storage.Log{}
	}
	e.Portable = portable
	e.schema = file.Schema
	e.Managed = file.Schema != 0
	e.Config = file.Config
	return nil
}

func (e *Engine) SaveConfig(c catalog.Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if e.Portable {
		if err := e.ensureIgnore(); err != nil {
			return err
		}
	}
	b, err := catalog.Encode(c, e.Portable, e.rangesEnabled())
	if err != nil {
		return err
	}
	if err = e.Write(catalog.ConfigFile, b); err != nil {
		return err
	}
	e.Managed = true
	e.schema = catalog.StorageSchema(c, e.Portable, e.rangesEnabled())
	e.Config = c
	return nil
}

type CatalogArgs struct {
	Effort     *planning.EffortRules `json:"effort,omitempty"`
	Action     string                `json:"action" jsonschema:"list, show, effort, add, update, rename, delete, migrate or consolidate"`
	Sources    []string              `json:"sources,omitempty"`
	Kind       string                `json:"kind,omitempty" jsonschema:"type or fallback"`
	Key        string                `json:"key,omitempty"`
	Definition *catalog.Definition   `json:"definition,omitempty"`
	Target     string                `json:"target,omitempty" jsonschema:"New key for rename or existing destination for migrate"`
	Mapping    map[string]string     `json:"mapping,omitempty" jsonschema:"Simultaneous old to new record IDs for migrate"`
	Documents  map[string]string     `json:"documents,omitempty" jsonschema:"Optional final Markdown keyed by original path for reviewed edits during migration"`
	Plan       string                `json:"plan_id,omitempty" jsonschema:"Omit to preview. Supply the reviewed plan ID to apply."`
	Request    string                `json:"request_id,omitempty"`
	Reason     string                `json:"reason,omitempty"`
}

func (a CatalogArgs) Migration() bool {
	return a.Action == "consolidate" || a.Action == "rename" || a.Action == "delete" || a.Action == "migrate"
}

func (e *Engine) Catalog(a CatalogArgs) (map[string]any, error) {
	if a.Action == "effort" {
		if !e.Managed || a.Effort == nil || a.Definition != nil || a.Kind != "" || a.Key != "" || a.Plan != "" || a.Mapping != nil || a.Sources != nil || a.Target != "" || a.Documents != nil {
			return nil, errors.New("use effort with project effort rules on a managed PMO")
		}
		cfg := e.Config
		cfg.Effort = a.Effort
		if err := e.SaveConfig(cfg); err != nil {
			return nil, err
		}
		return map[string]any{"catalog": cfg}, nil
	}
	if a.Effort != nil {
		return nil, errors.New("project effort rules require action effort")
	}
	if a.Sources != nil && a.Action != "consolidate" {
		return nil, errors.New("sources require consolidate")
	}
	if a.Migration() {
		return e.changeCatalog(a)
	}
	if a.Plan != "" || a.Target != "" || a.Mapping != nil || a.Documents != nil {
		return nil, errors.New("migration arguments require rename, delete or migrate")
	}
	c := e.Config
	c.Types = maps.Clone(c.Types)
	c.Fallbacks = maps.Clone(c.Fallbacks)
	if c.Types == nil {
		c.Types = map[string]catalog.Definition{}
	}
	if c.Fallbacks == nil {
		c.Fallbacks = map[string]catalog.Definition{}
	}
	if a.Action == "list" || a.Action == "" {
		return map[string]any{"managed": e.Managed, "catalog": c}, nil
	}
	defs := c.Types
	if a.Kind == "fallback" {
		defs = c.Fallbacks
	} else if a.Kind != "type" {
		return nil, errors.New("kind must be type or fallback")
	}
	old, exists := defs[a.Key]
	if a.Action == "show" && exists {
		return map[string]any{"definition": old}, nil
	}
	if a.Action != "add" && a.Action != "update" || a.Definition == nil {
		return nil, errors.New("expected an existing key for show or a definition for add/update")
	}
	if (a.Action == "add") == exists {
		return nil, errors.New("add requires a new key, update requires an existing key")
	}
	if !e.Managed {
		if _, err := e.Root.Lstat(SessionPath); !errors.Is(err, fs.ErrNotExist) || len(e.Observed) > 0 {
			return nil, errors.New("use import_pmo and review the catalog first")
		}
	}
	d := *a.Definition
	if d.Root != "" {
		if err := e.SafeDirectory(d.Directory()); err != nil {
			return nil, err
		}
	}
	placementChanged := old.Path != d.Path || old.Root != d.Root || old.Nested() != d.Nested()
	if exists && placementChanged && d.Root != "" {
		// Widening the accepted directory does not change any existing assignment.
		placementChanged = false
		for _, doc := range e.Accepted {
			if (doc.Type == a.Key || doc.Container == a.Key) && !d.Accepts(doc.Path) {
				placementChanged = true
				break
			}
		}
		if old.Nested() && !d.Nested() || old.Directory() != d.Directory() && !d.Accepts(old.Directory()+"/reserved.md") {
			placementChanged = true
		}
	}
	if exists && (placementChanged || !bytes.Equal(document.Encode(old.ID), document.Encode(d.ID)) || !bytes.Equal(document.Encode(old.Register), document.Encode(d.Register))) {
		for _, doc := range e.Accepted {
			if doc.Type == a.Key || doc.Container == a.Key {
				return nil, fmt.Errorf("migrate affected files including %s before changing placement, register or numbering", doc.Path)
			}
		}
		for _, ev := range e.Events {
			if ev.Reservation != nil && ev.Reservation.Type == a.Key {
				return nil, errors.New("cannot change placement or numbering with existing reservations")
			}
		}
	}
	if old.Batch && !d.Batch {
		for _, doc := range e.Accepted {
			if doc.Type == a.Key && doc.Fields["members"] != nil {
				return nil, fmt.Errorf("keep batch enabled or remove members from %s first", doc.Path)
			}
		}
	}
	if old.Task && !d.Task {
		for _, doc := range e.Accepted {
			if doc.Type == a.Key && planning.HasEffortFields(doc) {
				return nil, fmt.Errorf("keep task enabled or remove effort fields from %s first", doc.Path)
			}
		}
	}
	defs[a.Key] = d
	if d.Batch && !old.Batch || d.Task != old.Task {
		if err := c.ValidateRelationships(e.Accepted, e.rangesEnabled()); err != nil {
			return nil, err
		}
	}
	if !e.Managed {
		e.Portable = true
	}
	if err := e.SaveConfig(c); err != nil {
		return nil, err
	}
	return map[string]any{"catalog": c}, nil
}

// TaskStatusAdvice is conditional because the catalog defines allowed labels,
// but only the project can say which one means work is underway.
const TaskStatusAdvice = "When task work starts, ProjMO strongly recommends setting the project's in-progress status if defined and reporting it immediately with report_changes. Use only configured labels. Reservations do not change status."

func (e *Engine) Guide(a catalog.GuideArgs) (map[string]any, error) {
	result, err := e.guideRecord(a)
	if err != nil {
		return nil, err
	}
	def, _ := result["definition"].(catalog.Definition)
	if record, ok := result["record"].(document.Doc); ok {
		def = e.Config.Types[record.Type]
	}
	if def.Task && (len(def.Statuses.Groups["open"]) > 0 || len(def.Statuses.Flat) > 0) {
		result["status_guidance"] = TaskStatusAdvice + " Report changes when work pauses, resumes or finishes. Verify acceptance and use the returned version for the next edit."
	}
	if e.Config.CanSortPriority("", "") {
		result["priority_guidance"] = "Tasks and batches may have an independent positive integer priority. 1 is highest. Omit unset ranks. Use search with sort priority to rank across catalogs."
	}
	if e.Config.Schema() == 5 {
		result["effort_rules"] = e.Config.EffortRules()
		result["effort_guidance"] = "Only task types accept effort, spent_effort and remaining_effort in whole engineering minutes, plus implemented_by as task IDs. Use convert_effort for supplied values. Omit unknowns. Call workload with basis mixed to compare planning demand without editing. Keep approximations separate from supplied forecasts."
		result["effort_ranges"] = e.rangesEnabled()
		if e.rangesEnabled() {
			result["effort_guidance"] = result["effort_guidance"].(string) + " Estimates and remaining forecasts also accept [min, max]. Spent time must be exact."
		}
	}
	return result, nil
}

func (e *Engine) guideRecord(a catalog.GuideArgs) (map[string]any, error) {
	if a.Path != "" {
		if a.Subfolder != "" {
			return nil, errors.New("use subfolder for creation or path for adoption")
		}
		if err := e.safeFile(a.Path); err != nil {
			return nil, err
		}
		if d, ok := e.Accepted[a.Path]; ok && a.Type == "" && a.Container == "" {
			return map[string]any{"status_category": e.Config.StatusCategory(d), "record": d, "catalog": e.Config, "next": "Edit and report_changes with base_version."}, nil
		}
	}
	if a.Type != "" && a.Container != "" {
		return nil, errors.New("choose either type or container")
	}
	if a.Path != "" && a.Type == "" && a.Container == "" {
		if typ := e.Observed[a.Path].Type; typ != "" && e.Config.Types[typ].Accepts(a.Path) {
			return map[string]any{"path": a.Path, "type": typ, "definition": e.Config.Types[typ]}, nil
		}
		typ, container, err := e.Config.Infer(a.Path)
		if err != nil {
			return nil, err
		}
		if typ != "" || container != "" {
			def := e.Config.Types[typ]
			if container != "" {
				def = e.Config.Fallbacks[container]
			}
			return map[string]any{"path": a.Path, "definition": def, "type": typ, "container": container, "next": "Preserve this path on adoption. For a numbered type supply the primary ID or attachment_to."}, nil
		}
	}
	if a.Type == "" && a.Container == "" && a.Title == "" && a.Subfolder == "" {
		return e.Catalog(CatalogArgs{})
	}
	d, ok := e.Config.Types[a.Type]
	if a.Type == "" {
		if a.Container == "" {
			for k, v := range e.Config.Fallbacks {
				if v.Default {
					a.Container = k
				}
			}
		}
		d, ok = e.Config.Fallbacks[a.Container]
	}
	if !ok {
		return nil, errors.New("unknown type or fallback, call catalog list")
	}
	if a.Path != "" && d.Accepts(a.Path) {
		return map[string]any{"path": a.Path, "definition": d, "type": a.Type, "container": a.Container, "next": "Preserve this filename and report the chosen assignment."}, nil
	}
	return e.placement(a, d, "")
}

// Init creates the initial catalog for an empty folder.
func (e *Engine) Init() (map[string]any, error) {
	if e.Managed {
		return nil, errors.New("already managed")
	}
	if _, err := e.Root.Lstat(SessionPath); !errors.Is(err, fs.ErrNotExist) || len(e.Observed) > 0 {
		return nil, errors.New("existing files found, use import_pmo over MCP")
	}
	e.Portable = true
	if err := e.SaveConfig(catalog.Initial()); err != nil {
		return nil, err
	}
	if err := e.refreshCache(); err != nil {
		return nil, err
	}
	if err := e.Scan(true); err != nil {
		return nil, err
	}
	return e.Status(), nil
}
