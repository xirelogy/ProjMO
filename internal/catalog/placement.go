package catalog

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"projmo/internal/document"
)

func Matches(pattern, p string) bool {
	before, after, ok := strings.Cut(pattern, "{slug}")
	if !ok || !strings.HasPrefix(p, before) || !strings.HasSuffix(p, after) || len(p) <= len(before)+len(after) {
		return false
	}
	return !strings.Contains(p[len(before):len(p)-len(after)], "/")
}

func (d Definition) Directory() string {
	if d.Root != "" {
		return strings.TrimSuffix(d.Root, "/")
	}
	return path.Dir(d.Path)
}

func (d Definition) Nested() bool {
	return d.Root != "" && (d.Recursive == nil || *d.Recursive)
}

func (d Definition) Accepts(p string) bool {
	if !document.Source(p) {
		return false
	}
	if d.Root == "" {
		return Matches(d.Path, p)
	}
	rest, ok := strings.CutPrefix(p, d.Directory()+"/")
	return ok && (d.Nested() || !strings.Contains(rest, "/"))
}

func (d Definition) Placement() string {
	if d.Root != "" {
		return d.Directory() + "/"
	}
	return d.Path
}

func (d Definition) validatePlacement() error {
	if d.Root == "" {
		if d.Template != "" || d.Recursive != nil || !document.Source(d.Path) || !strings.HasSuffix(d.Path, ".md") || !validTemplate(d.Path) {
			return errors.New("use a relative root or a legacy path like notes/{slug}.md")
		}
		return nil
	}
	if d.Path != "" || !document.Source(d.Directory()) || strings.ContainsAny(d.Root, "{}") {
		return errors.New("root must be a relative directory without a legacy path")
	}
	if t := d.Template; t != "" {
		if !document.Source(t) || strings.Contains(t, "/") || !validTemplate(t) {
			return errors.New("template must be a single filename containing {slug}")
		}
		if d.ID != nil && !strings.EqualFold(path.Ext(t), ".md") {
			return errors.New("numbered primary records require Markdown")
		}
	}
	return nil
}

func validTemplate(t string) bool {
	return strings.Count(t, "{slug}") == 1 && !strings.ContainsAny(strings.Replace(t, "{slug}", "", 1), "{}")
}

// Only infer membership for new files. A legacy type requires explicit front
// matter. A more specific root wins, but equal candidates need a decision.
func (c Config) Infer(p string) (typ, container string, err error) {
	best := -1
	var keys []string
	for _, defs := range []map[string]Definition{c.Types, c.Fallbacks} {
		for k, d := range defs {
			if _, typed := c.Types[k]; typed && d.Root == "" {
				continue
			}
			if !d.Accepts(p) {
				continue
			}
			score := len(d.Directory())
			if score > best {
				best = score
				keys = nil
			}
			if score == best {
				keys = append(keys, k)
			}
		}
	}
	if len(keys) > 1 {
		slices.Sort(keys)
		return "", "", fmt.Errorf("ambiguous placement in %s, specify type or container", strings.Join(keys, ", "))
	}
	if len(keys) == 0 {
		return "", "", nil
	}
	if _, ok := c.Types[keys[0]]; ok {
		return keys[0], "", nil
	}
	return "", keys[0], nil
}

func (c Config) IsRegister(p string) bool {
	for _, def := range c.Types {
		if def.Register != nil && def.Register.Path == p {
			return true
		}
	}
	return false
}
