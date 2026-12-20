package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"projmo/internal/document"
	"projmo/internal/planning"
)

type Number struct {
	Prefix string `json:"prefix"`
	Digits int    `json:"digits"`
}

type Register struct {
	Path    string `json:"path"`
	Section string `json:"section"`
}

type Definition struct {
	Task      bool        `json:"task,omitempty" yaml:"task,omitempty" jsonschema:"Enable project effort fields and implemented_by on a numbered task type."`
	Batch     bool        `json:"batch,omitempty" yaml:"batch,omitempty" jsonschema:"Numbered batch with an ordered members list of record IDs including other batches."`
	Label     string      `json:"label,omitempty" yaml:"label,omitempty"`
	Path      string      `json:"path,omitempty" yaml:"path,omitempty" jsonschema:"Legacy single-directory Markdown path with {slug}. Use root for new entries."`
	Root      string      `json:"root,omitempty" yaml:"root,omitempty" jsonschema:"Relative catalog directory. Includes subfolders by default."`
	Template  string      `json:"template,omitempty" yaml:"template,omitempty" jsonschema:"Optional filename suggestion containing {slug} for new records"`
	Recursive *bool       `json:"recursive,omitempty" yaml:"recursive,omitempty"`
	ID        *Number     `json:"id,omitempty" yaml:"id,omitempty"`
	Required  []string    `json:"required,omitempty" yaml:"required,omitempty"`
	Statuses  StatusRules `json:"statuses,omitzero" yaml:"statuses,omitempty"`
	Register  *Register   `json:"register,omitempty" yaml:"register,omitempty"`
	Default   bool        `json:"default,omitempty" yaml:"default,omitempty"`
}

type Config struct {
	Effort    *planning.EffortRules `json:"effort,omitempty" yaml:"effort,omitempty"`
	Types     map[string]Definition `json:"types"`
	Fallbacks map[string]Definition `json:"fallbacks"`
	Artifacts map[string]string     `json:"artifacts,omitempty" yaml:"artifacts,omitempty"`
}

func (c Config) Schema() int {
	if c.Effort != nil {
		return 5
	}
	schema := 1
	for _, defs := range []map[string]Definition{c.Types, c.Fallbacks} {
		for _, d := range defs {
			if d.Task {
				return 5
			}
			if d.Batch {
				schema = 4
			}
			if d.Statuses.Groups != nil {
				schema = max(schema, 3)
			}
			if d.Root != "" {
				schema = max(schema, 2)
			}
		}
	}
	return schema
}

func Initial() Config {
	return Config{Types: map[string]Definition{}, Fallbacks: map[string]Definition{"inbox": {Root: "inbox/", Default: true}}}
}

var keyPattern = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_-]*$")

var prefixPattern = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_-]{0,31}$")

func (c Config) Validate() error {
	if err := c.EffortRules().Validate(); err != nil {
		return err
	}
	defaults := 0
	prefixes := map[string]string{}
	paths := map[string]string{}
	sections := map[string]bool{}
	for i, defs := range []map[string]Definition{c.Types, c.Fallbacks} {
		for k, d := range defs {
			if !keyPattern.MatchString(k) || k == "fallback" || k == "artifact" || k == "register" {
				return fmt.Errorf("invalid or reserved key %q", k)
			}
			if _, exists := c.Types[k]; i == 1 && exists {
				return fmt.Errorf("duplicate key %s", k)
			}
			if err := d.validatePlacement(); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			if prev := paths[d.Path]; d.Path != "" && prev != "" {
				return fmt.Errorf("duplicate destination for %s and %s", prev, k)
			}
			paths[d.Path] = k
			if err := d.Statuses.Validate(); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			if d.Task && (d.Batch || i != 0 || d.ID == nil) {
				return fmt.Errorf("%s: a task needs a numbered non-batch type", k)
			}
			if d.Batch && (i != 0 || d.ID == nil) {
				return fmt.Errorf("%s: a batch needs a numbered record type", k)
			}
			if i == 1 && (d.ID != nil || len(d.Required) > 0 || !d.Statuses.IsZero() || d.Register != nil) {
				return fmt.Errorf("fallback %s cannot require a type schema", k)
			}
			if d.Default {
				if i == 0 {
					return errors.New("only a fallback can be default")
				}
				defaults++
			}
			if d.ID != nil {
				p := strings.ToUpper(d.ID.Prefix)
				if !prefixPattern.MatchString(d.ID.Prefix) || d.ID.Digits < 1 || d.ID.Digits > 16 {
					return fmt.Errorf("invalid prefix or digits (1-16) for %s", k)
				}
				if prev := prefixes[p]; prev != "" {
					return fmt.Errorf("prefix %s conflicts between %s and %s", p, prev, k)
				}
				prefixes[p] = k
			} else if slices.Contains(d.Required, "id") {
				return fmt.Errorf("%s requires an id rule", k)
			}
			if r := d.Register; r != nil {
				if !document.Source(r.Path) || !strings.HasSuffix(r.Path, ".md") || !keyPattern.MatchString(r.Section) || sections[r.Path+"#"+r.Section] {
					return fmt.Errorf("invalid or duplicate register for %s", k)
				}
				sections[r.Path+"#"+r.Section] = true
			}
		}
	}
	if defaults > 1 {
		return errors.New("multiple default fallback containers")
	}
	if p := c.Artifacts["path"]; p != "" && !document.Source(p) {
		return errors.New("invalid artifact path")
	}
	return nil
}
