package catalog

import (
	"fmt"
	"math"

	"projmo/internal/document"
)

// Zero is internal shorthand for an absent rank. Other record types can
// continue to use the same field name for their own metadata.
func (def Definition) supportsPriority() bool { return def.Task || def.Batch }

func (def Definition) priority(d document.Doc) int64 {
	if !def.supportsPriority() || d.ID == "" {
		return 0
	}
	n, ok := d.Fields["priority"].(float64)
	if !ok || n < 1 || n > 1<<53-1 || n != math.Trunc(n) {
		return 0
	}
	return int64(n)
}

func (def Definition) ValidatePriority(d document.Doc) error {
	if _, ok := d.Fields["priority"]; ok && def.supportsPriority() && d.ID != "" && def.priority(d) == 0 {
		return fmt.Errorf("%s: priority must be a positive integer, 1 is highest", d.Path)
	}
	return nil
}

func (c Config) Priority(d document.Doc) int64 { return c.Types[d.Type].priority(d) }

func (c Config) CanSortPriority(typ, container string) bool {
	if container != "" {
		return false
	}
	if typ != "" {
		return c.Types[typ].supportsPriority()
	}
	for _, def := range c.Types {
		if def.supportsPriority() {
			return true
		}
	}
	return false
}
