package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"projmo/internal/catalog"
	"projmo/internal/document"
)

// Directories suggested to agents must be safe to create or use. Lstat each
// prefix so a symlink is never part of a suggestion, even inside the PMO.
func (e *Engine) SafeDirectory(dir string) error {
	if dir == "." {
		return nil
	}
	if !document.Source(dir) {
		return fmt.Errorf("invalid directory %q", dir)
	}
	p := ""
	for _, part := range strings.Split(dir, "/") {
		p = path.Join(p, part)
		st, err := e.Root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return fmt.Errorf("unsafe directory %q", p)
		}
	}
	return nil
}

func (e *Engine) placement(a catalog.GuideArgs, d catalog.Definition, id string) (map[string]any, error) {
	if a.Subfolder != "" && (!document.Source(a.Subfolder) || !d.Nested()) {
		return nil, errors.New("subfolder requires a safe relative directory and a recursive root")
	}
	m := catalog.Template(a, d, id)
	p := m["path"].(string)
	if err := e.safeFile(p); err != nil {
		return nil, err
	}
	return m, nil
}

func (e *Engine) safeFile(p string) error {
	if !document.Source(p) {
		return errors.New("invalid file path")
	}
	if err := e.SafeDirectory(path.Dir(p)); err != nil {
		return err
	}
	if st, err := e.Root.Lstat(p); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("unsafe destination %q", p)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// File membership lives in accepted history, independently of file bytes.
// Explicit changes override inference, but never override a conflicting header.
func (e *Engine) placeFile(d *document.Doc, c Change, old document.Doc) error {
	if d.Type == "" {
		if _, ok := d.Fields["type"]; ok {
			return errors.New("type must be a nonempty string")
		}
		if _, ok := d.Fields["id"]; ok {
			return errors.New("id without type")
		}
	}
	if c.Type != "" {
		if d.Type != "" && d.Type != c.Type {
			return errors.New("reported type conflicts with front matter")
		}
		d.Type = c.Type
	}
	if d.Type != "" && c.Container != "" {
		return errors.New("cannot combine type and container")
	}
	d.Container = c.Container
	if c.AttachmentTo != "" {
		d.AttachmentTo = c.AttachmentTo
	} else if (c.Type == "" || c.Type == old.Type) && (c.Container == "" || c.Container == old.Container) {
		d.AttachmentTo = old.AttachmentTo
	}
	if d.Type == "" && d.Container == "" {
		switch {
		case old.Container != "":
			d.Container = old.Container
		case old.Type == "register":
			d.Type = "register"
			return nil
		case old.Type == "artifact" && !d.Markdown():
			d.Type = "artifact"
		case old.Type != "" && old.Type != "artifact":
			d.Type = old.Type
		default:
			if e.Config.IsRegister(d.Path) {
				d.Type = "register"
				return nil
			}
			typ, container, err := e.Config.Infer(d.Path)
			if err != nil {
				return err
			}
			d.Type, d.Container = typ, container
		}
	}
	if c.Metadata != nil && (d.Markdown() && len(d.Fields) > 0) {
		return errors.New("edit existing front matter directly")
	}
	if len(d.Fields) == 0 {
		fields := old.Metadata
		if c.Metadata != nil {
			fields = c.Metadata
		}
		if len(fields) > 0 {
			d.Metadata = fields
			d.Fields = map[string]any{}
			for k, v := range fields {
				if k == "type" || k == "id" || k == "attachment_to" {
					return fmt.Errorf("reserved metadata field %s", k)
				}
				d.Fields[k] = v
			}
			d.Status = fields["status"]
			if title := fields["title"]; title != "" {
				d.Title = title
			}
		}
	}
	if d.AttachmentTo != "" && (d.ID != "" || c.Reservation != "") {
		return errors.New("an attachment cannot own a number")
	}
	if d.Container != "" {
		def, ok := e.Config.Fallbacks[d.Container]
		if !ok || !def.Accepts(d.Path) {
			return fmt.Errorf("path outside fallback %q, choose an explicit destination", d.Container)
		}
		return nil
	}
	if d.Type == "" {
		if !d.Markdown() {
			d.Type = "artifact"
			return nil
		}
		if path.Base(d.Path) == "README.md" && d.AttachmentTo == "" {
			d.Type = "register"
			return nil
		}
		return errors.New("missing type, choose a catalog type or fallback destination")
	}
	if d.Type == "artifact" && c.Type == "" && !d.Markdown() {
		return nil
	}
	def, ok := e.Config.Types[d.Type]
	if !ok {
		return fmt.Errorf("unknown type %s", d.Type)
	}
	if !def.Accepts(d.Path) {
		return fmt.Errorf("expected destination %s", def.Placement())
	}
	if def.Root == "" && d.Fields["type"] != d.Type {
		return errors.New("legacy type requires type in front matter")
	}
	if d.AttachmentTo != "" {
		return nil
	}
	if def.ID != nil && !d.Markdown() {
		return errors.New("numbered records need primary Markdown, use attachment_to for evidence")
	}
	return nil
}
