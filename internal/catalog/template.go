package catalog

import (
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type GuideArgs struct {
	Subfolder string `json:"subfolder,omitempty" jsonschema:"Relative subdirectory beneath a recursive catalog root"`
	Type      string `json:"type,omitempty"`
	Title     string `json:"title,omitempty"`
	Container string `json:"container,omitempty"`
	Intent    string `json:"intent,omitempty"`
	Path      string `json:"path,omitempty"`
}

var slugChars = regexp.MustCompile(`[^\pL\pN]+`)

func Template(a GuideArgs, d Definition, id string) map[string]any {
	slug := strings.Trim(slugChars.ReplaceAllString(strings.ToLower(a.Title), "-"), "-")
	if slug == "" {
		slug = "{slug}"
	}
	pattern := d.Path
	if d.Root != "" {
		name := d.Template
		if name == "" {
			name = "{slug}.md"
		}
		pattern = path.Join(d.Directory(), a.Subfolder, name)
	}
	p := strings.ReplaceAll(pattern, "{slug}", slug)
	title := a.Title
	fm := map[string]any{}
	if a.Type != "" {
		fm["type"] = a.Type
	}
	for _, field := range d.Required {
		if field != "type" {
			fm[field] = ""
		}
	}
	if d.ID != nil {
		if id == "" {
			id = "{reserve_id}"
		}
		fm["id"] = id
		title = id + " — " + title
	}
	if labels := d.Statuses.Labels(); len(labels) > 0 {
		fm["status"] = labels[0]
	}
	if d.Task {
		fm["implemented_by"] = []string{}
	}
	if d.Batch {
		fm["members"] = []string{}
	}
	body := "# " + title + "\n"
	if len(fm) > 0 {
		b, _ := yaml.Marshal(fm)
		body = "---\n" + string(b) + "---\n" + body
	}
	if !strings.EqualFold(path.Ext(p), ".md") {
		body = ""
	}
	return map[string]any{"path": p, "definition": d, "template": body, "container": a.Container, "needs_reservation": d.ID != nil && id == "{reserve_id}"}
}
