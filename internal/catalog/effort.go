package catalog

import (
	"fmt"

	"projmo/internal/document"
	"projmo/internal/planning"
)

func (c Config) EffortRules() planning.EffortRules {
	if c.Effort != nil {
		return *c.Effort
	}
	return planning.DefaultEffortRules()
}

func (c Config) validateEffort(docs map[string]document.Doc, ids map[string]string, ranges bool) error {
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(document.Doc) error
	visit = func(d document.Doc) error {
		if done[d.ID] {
			return nil
		}
		if visiting[d.ID] {
			return fmt.Errorf("%s: implemented_by cycle through %s", d.Path, d.ID)
		}
		v, err := planning.ParseEffort(d, ranges)
		if err != nil {
			return err
		}
		visiting[d.ID] = true
		for _, id := range v.ImplementedBy {
			target := docs[ids[id]]
			if target.ID == "" || !c.Types[target.Type].Task {
				return fmt.Errorf("%s: implemented_by needs an existing task ID, got %s", d.Path, id)
			}
			if err := visit(target); err != nil {
				return err
			}
		}
		delete(visiting, d.ID)
		done[d.ID] = true
		return nil
	}
	for _, d := range docs {
		if d.ID != "" && c.Types[d.Type].Task {
			if err := visit(d); err != nil {
				return err
			}
		}
	}
	return nil
}
