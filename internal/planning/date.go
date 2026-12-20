package planning

import (
	"strings"
	"time"

	"projmo/internal/document"
)

// A day of work is a calendar date, independent of any delivery deadline.
// Bare YAML dates are decoded as midnight UTC by the front matter parser.
func PlannedDate(d document.Doc) string {
	value, _ := d.Fields["planned_date"].(string)
	value = strings.TrimSuffix(value, "T00:00:00Z")
	if value == "" {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, value); err != nil {
		return ""
	}
	return value
}
