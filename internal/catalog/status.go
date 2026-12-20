package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"projmo/internal/document"
)

// StatusRules preserves the original ordered list or an explicit grouping.
// A label is meaningful only within its type. Never infer a category by name.
type StatusRules struct {
	Flat   []string
	Groups map[string][]string
}

func (s StatusRules) IsZero() bool { return s.Groups == nil && len(s.Flat) == 0 }

func (s StatusRules) value() any {
	if s.Groups != nil {
		return s.Groups
	}
	return s.Flat
}

func (s StatusRules) MarshalJSON() ([]byte, error) { return json.Marshal(s.value()) }

func (s StatusRules) MarshalYAML() (any, error) { return s.value(), nil }

func (s *StatusRules) UnmarshalJSON(raw []byte) error {
	*s = StatusRules{}
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return json.Unmarshal(raw, &s.Groups)
	}
	return json.Unmarshal(raw, &s.Flat)
}

func (s *StatusRules) UnmarshalYAML(n *yaml.Node) error {
	*s = StatusRules{}
	if n.Kind == yaml.MappingNode {
		return n.Decode(&s.Groups)
	}
	return n.Decode(&s.Flat)
}

func ValidStatusCategory(category string) bool {
	return category == "open" || category == "closed"
}

func (s StatusRules) Validate() error {
	if s.Groups == nil {
		return nil
	}
	if len(s.Flat) > 0 {
		return errors.New("choose flat or grouped statuses")
	}
	seen := map[string]bool{}
	for category, values := range s.Groups {
		if !ValidStatusCategory(category) {
			return fmt.Errorf("unknown status category %q, use open or closed", category)
		}
		if values == nil {
			return fmt.Errorf("expected a list of %s statuses", category)
		}
		for _, v := range values {
			if strings.TrimSpace(v) == "" {
				return errors.New("empty status label")
			}
			if seen[v] {
				return fmt.Errorf("status %q must occur exactly once", v)
			}
			seen[v] = true
		}
	}
	if len(seen) == 0 {
		return errors.New("grouped statuses need at least one label")
	}
	return nil
}

func (s StatusRules) Labels() []string {
	if s.Groups == nil {
		return s.Flat
	}
	return slices.Concat(s.Groups["open"], s.Groups["closed"])
}

func (s StatusRules) category(label string) string {
	if slices.Contains(s.Groups["open"], label) {
		return "open"
	}
	if slices.Contains(s.Groups["closed"], label) {
		return "closed"
	}
	return ""
}

func (s StatusRules) Allows(label string) bool {
	if s.Groups != nil {
		return s.category(label) != ""
	}
	return len(s.Flat) == 0 || slices.Contains(s.Flat, label)
}

func (c Config) StatusCategory(d document.Doc) string {
	return c.Types[d.Type].Statuses.category(d.Status)
}
