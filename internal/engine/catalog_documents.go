package engine

import (
	"fmt"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"projmo/internal/document"
)

// Preserve formatting outside the scalar, including comments and line endings.
// More complex YAML can be supplied explicitly in documents.
var catalogTypeLine = regexp.MustCompile(`(?m)^(type[ \t]*:[ \t]*)(['"]?)([A-Za-z][A-Za-z0-9_-]*)(['"]?)([ \t]*(?:#.*)?\r?)$`)

var catalogReference = regexp.MustCompile("(?m)(\\]\\(<?|^\\[[^\\]\\n]+\\]:[ \\t]*<?|(?:src|href)=[\"']|`)([^\\s)>\"'`]+)")

func rewriteCatalogMarkdown(body string, from, to string, paths, ids map[string]string, typ string) (string, error) {
	if typ != "" {
		fm := document.FrontMatter.FindStringIndex(body)
		loc := catalogTypeLine.FindStringSubmatchIndex(body)
		if fm == nil || loc == nil || loc[0] >= fm[1] {
			return "", fmt.Errorf("supply explicit Markdown for type change in %s", from)
		}
		body = body[:loc[6]] + typ + body[loc[7]:]
	}
	// Apply the ID substitution once, so a reused ID is never mapped twice.
	replaceIDs := func(part string) string {
		return document.ClaimPattern.ReplaceAllStringFunc(part, func(s string) string {
			if next, ok := ids[s]; ok {
				return next
			}
			return s
		})
	}
	// Keep IDs embedded in attachment names and link URLs intact. Move link
	// targets by their original resolved path, independently of the label.
	var out strings.Builder
	start := 0
	for _, loc := range catalogReference.FindAllStringSubmatchIndex(body, -1) {
		ref := body[loc[4]:loc[5]]
		inline := body[loc[2]:loc[3]] == "`"
		u, err := url.Parse(ref)
		if err != nil || u.Scheme != "" || u.Host != "" || path.IsAbs(u.Path) {
			out.WriteString(replaceIDs(body[start:loc[4]]))
			out.WriteString(ref)
			start = loc[5]
			continue
		}
		dest := path.Join(path.Dir(from), u.Path)
		next, moved := paths[dest]
		if !moved {
			next = dest
		}
		rewritten := ref
		if inline && paths[u.Path] != "" {
			rewritten = paths[u.Path]
		} else if inline && !strings.HasPrefix(ref, "../") {
			continue
		} else if u.Path != "" && document.Source(dest) && (moved || path.Dir(from) != path.Dir(to)) {
			rel, err := relativePath(to, next)
			if err != nil {
				return "", err
			}
			_, suffix, _ := strings.Cut(ref, u.EscapedPath())
			rewritten = rel + suffix
		}
		out.WriteString(replaceIDs(body[start:loc[4]]))
		out.WriteString(rewritten)
		start = loc[5]
	}
	out.WriteString(replaceIDs(body[start:]))
	return out.String(), nil
}

func (e *Engine) prepareCatalogFiles(a CatalogArgs, plan *catalogPlan, paths map[string]string) error {
	next := map[string]document.Doc{}
	originals := map[string]document.Doc{}
	// No project files are written while constructing the prospective inventory.
	validator := Engine{Config: plan.Config}
	for _, p := range slices.Sorted(maps.Keys(e.Accepted)) {
		old := e.Accepted[p]
		dest := p
		if moved, ok := paths[p]; ok {
			dest = moved
		}
		if _, exists := next[dest]; exists {
			return fmt.Errorf("duplicate path %s", dest)
		}
		originals[dest] = old
		owner := old.AttachmentTo
		if v := a.Mapping[owner]; v != "" {
			owner = v
		}
		typ, container, id := old.Type, old.Container, old.ID
		if typ == a.Key {
			typ = a.Target
		}
		if container == a.Key {
			container = a.Target
		}
		if v, ok := a.Mapping[id]; ok {
			id = v
		}
		if !old.Markdown() {
			if typ == old.Type && container == old.Container && owner == old.AttachmentTo {
				next[p] = old
				continue
			}
			current := e.Observed[p]
			change := Change{Path: p, Type: typ, Container: container, AttachmentTo: owner}
			if typ == "artifact" {
				change.Type = ""
			}
			if err := validator.classify(&current, change, old, false); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			next[p] = current
			continue
		}
		b, err := e.Root.ReadFile(p)
		if err != nil {
			return err
		}
		if document.Hash(b) != old.Hash {
			return fmt.Errorf("concurrent edit at %s", p)
		}
		body, supplied := a.Documents[p]
		if !supplied {
			body = string(b)
			var newType string
			if typ != old.Type && old.Fields["type"] != nil {
				newType = typ
			}
			if newType != "" || len(paths) > 0 || len(a.Mapping) > 0 {
				body, err = rewriteCatalogMarkdown(body, p, dest, paths, a.Mapping, newType)
				if err != nil {
					return err
				}
			}
		}
		if body == string(b) && dest == p && typ == old.Type && container == old.Container && id == old.ID && owner == old.AttachmentTo {
			next[p] = old
			continue
		}
		d := document.Parse(dest, []byte(body))
		if old.Type == "register" && d.Type == "" && d.ID == "" && d.Problem == "" {
			d.Type = "register"
		} else if err := validator.classify(&d, Change{Path: dest, Type: typ, Container: container, AttachmentTo: owner}, document.Doc{ID: id, Metadata: old.Metadata}, false); err != nil {
			return fmt.Errorf("%s: %w", dest, err)
		}
		if d.Type != typ || d.ID != id || d.Status != old.Status || d.Container != container {
			return fmt.Errorf("unexpected identity, status or container in %s", dest)
		}
		next[dest] = d
		if body != string(b) || dest != p {
			plan.Writes[dest] = body
		}
	}
	if err := plan.Config.ValidateRelationships(next, e.rangesEnabled()); err != nil {
		return err
	}
	// Retire a source register with an empty managed section, preserving prose.
	cfg := plan.Config
	if a.Kind == "type" && a.Action != "rename" && e.Config.Types[a.Key].Register != nil {
		cfg.Types = maps.Clone(cfg.Types)
		cfg.Types[a.Key] = e.Config.Types[a.Key]
	}
	outputs, err := e.renderRegisters(cfg, next, plan.Writes)
	if err != nil {
		return err
	}
	for p, body := range outputs {
		prev, ok := next[p]
		if ok && prev.Type != "register" {
			return fmt.Errorf("expected accepted register at %s", p)
		}
		if !ok && (a.Action != "migrate" || a.Kind != "type" || cfg.Types[a.Target].Register == nil || cfg.Types[a.Target].Register.Path != p) {
			continue
		}
		if document.Hash([]byte(body)) == prev.Hash {
			continue
		}
		d := document.Parse(p, []byte(body))
		d.Type = "register"
		next[p], plan.Writes[p] = d, body
	}
	indices := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(next)) {
		d := next[p]
		if indices[d.IndexPath()] {
			return fmt.Errorf("duplicate index %s", d.IndexPath())
		}
		indices[d.IndexPath()] = true
		for _, l := range d.Links {
			if l.Hint {
				continue
			}
			target, exists := next[l.Target]
			if l.External || !exists || l.Fragment != "" && target.Markdown() && !target.MatchesSection(l.Fragment) {
				return fmt.Errorf("%s:%d: unresolved reference %s, review documents before migration", p, l.Line, l.Target)
			}
		}
		// Only unchanged entries retain their prior version during preparation.
		if d.Version != "" {
			continue
		}
		old := originals[p]
		if old.Path != "" {
			if old.Path != p {
				plan.Event.Moves[p] = old.Path
			}
			plan.Event.Before = append(plan.Event.Before, old)
		}
		n, _ := strconv.Atoi(strings.TrimPrefix(old.Version, "v"))
		d.Version = fmt.Sprintf("v%d", n+1)
		plan.Event.After = append(plan.Event.After, d)
	}
	return nil
}
