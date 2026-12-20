package catalog

import (
	"fmt"

	"projmo/internal/document"
)

func (c Config) ValidateRelationships(next map[string]document.Doc, ranges bool) error {
	ids := map[string]string{}
	for p, d := range next {
		if d.ID != "" {
			if prev := ids[d.ID]; prev != "" {
				return fmt.Errorf("duplicate %s at %s and %s", d.ID, p, prev)
			}
			if err := c.Types[d.Type].ValidatePriority(d); err != nil {
				return err
			}
			ids[d.ID] = p
		}
	}
	for _, d := range next {
		if d.AttachmentTo != "" {
			owner := next[ids[d.AttachmentTo]]
			if owner.Path == "" || d.ID != "" || (d.Type != "" && d.Type != "artifact" && d.Type != owner.Type) {
				return fmt.Errorf("%s needs a valid primary record for attachment_to %s", d.Path, d.AttachmentTo)
			}
		}
		t, _ := d.Fields["transferred_to"].(string)
		if d.Status == "transferred" || t != "" {
			if ids[t] == "" || t == d.ID {
				return fmt.Errorf("%s needs a valid transferred_to target", d.Path)
			}
		}
	}
	if err := c.validateEffort(next, ids, ranges); err != nil {
		return err
	}
	return c.validateBatches(next, ids)
}
