package catalog

import (
	"fmt"
	"time"

	"projmo/internal/document"
)

func (c Config) HasBatches() bool {
	for _, def := range c.Types {
		if def.Batch {
			return true
		}
	}
	return false
}

// Validate the complete prospective inventory. A report may create a child
// and its parent in either order, or move a task between batches.
func (c Config) validateBatches(docs map[string]document.Doc, ids map[string]string) error {
	if !c.HasBatches() {
		return nil
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(document.Doc) error
	visit = func(d document.Doc) error {
		if !c.Types[d.Type].Batch || d.ID == "" || done[d.ID] {
			return nil
		}
		if visiting[d.ID] {
			return fmt.Errorf("batch membership cycle through %s", d.ID)
		}
		visiting[d.ID] = true
		for _, key := range []string{"target_date", "completed_on"} {
			if v, ok := d.Fields[key]; ok {
				s, _ := v.(string)
				if _, err := time.Parse(time.DateOnly, s); err != nil {
					return fmt.Errorf("%s: %s must be a quoted YYYY-MM-DD date", d.Path, key)
				}
			}
		}
		value, present := d.Fields["members"]
		members, list := value.([]any)
		if present && !list {
			return fmt.Errorf("%s: members must be a list of record IDs", d.Path)
		}
		seen := map[string]bool{}
		for _, v := range members {
			id, _ := v.(string)
			path, exists := ids[id]
			if !exists {
				return fmt.Errorf("%s: unknown batch member %v, supply a current record ID", d.Path, v)
			}
			if seen[id] {
				return fmt.Errorf("%s: duplicate batch member %s", d.Path, id)
			}
			seen[id] = true
			if err := visit(docs[path]); err != nil {
				return err
			}
		}
		delete(visiting, d.ID)
		done[d.ID] = true
		return nil
	}
	for _, d := range docs {
		if err := visit(d); err != nil {
			return err
		}
	}
	return nil
}
