package engine

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/planning"
	"projmo/internal/storage"
)

type ReserveArgs struct {
	Subfolder string `json:"subfolder,omitempty"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Request   string `json:"request_id"`
	Corrects  string `json:"corrects,omitempty" jsonschema:"Accepted ID whose local allocation jumped ahead by mistake"`
}

func (e *Engine) Reserve(a ReserveArgs) (map[string]any, error) {
	digest := document.Hash(document.Encode(a))
	if m, err := e.Retry(a.Request, digest); m != nil || err != nil {
		return m, err
	}
	def, ok := e.Config.Types[a.Type]
	if !ok || def.ID == nil {
		return nil, errors.New("unknown or unnumbered type, consult guide")
	}
	var original document.Doc
	if a.Corrects != "" {
		local, retired := false, false
		for _, ev := range e.Events {
			if r := ev.Reservation; r != nil {
				if r.Type == a.Type && r.ID == a.Corrects {
					local = true
				}
				if r.Corrects == a.Corrects {
					retired = true
				}
			}
		}
		for _, d := range e.Accepted {
			if d.ID == a.Corrects && d.Type == a.Type {
				original = d
				break
			}
		}
		if !local || original.Path == "" || e.State(original.Path) != "accepted" || retired {
			return nil, errors.New("correction requires an unchanged, locally allocated record without a prior correction")
		}
	}
	id, err := e.nextNumber(*def.ID, a.Corrects)
	if err != nil {
		return nil, err
	}
	r := storage.Reservation{Type: a.Type, ID: id, Token: uuid.NewString(), Corrects: a.Corrects}
	receipt, err := e.placement(catalog.GuideArgs{Type: a.Type, Title: a.Title, Subfolder: a.Subfolder}, def, r.ID)
	if err != nil {
		return nil, err
	}
	if a.Corrects != "" {
		receipt["corrects"] = a.Corrects
		receipt["path"] = original.Path
		receipt["base_version"] = original.Version
		delete(receipt, "template")
	}
	receipt["id"] = r.ID
	receipt["reservation"] = r.Token
	return receipt, e.AppendEvent(storage.Event{Request: a.Request, Digest: digest, Reservation: &r, Receipt: receipt})
}

type Change struct {
	Type         string            `json:"type,omitempty" jsonschema:"Explicit catalog type for a root assignment"`
	AttachmentTo string            `json:"attachment_to,omitempty" jsonschema:"ID of primary record for supporting evidence, no new number"`
	Metadata     map[string]string `json:"metadata,omitempty" jsonschema:"Durable fields for a file without front matter"`
	Path         string            `json:"path"`
	OldPath      string            `json:"old_path,omitempty"`
	Delete       bool              `json:"delete,omitempty"`
	Container    string            `json:"container,omitempty"`
	Base         string            `json:"base_version,omitempty"`
	Reservation  string            `json:"reservation,omitempty"`
}

type ReportArgs struct {
	Request string        `json:"request_id"`
	Reason  string        `json:"reason"`
	Changes []Change      `json:"changes,omitempty"`
	Import  string        `json:"import_id,omitempty"`
	Task    string        `json:"task_id,omitempty"`
	Result  *ImportResult `json:"result,omitempty"`
}

func (e *Engine) classify(d *document.Doc, c Change, old document.Doc, adopt bool) error {
	if d.Problem != "" {
		return errors.New(d.Problem)
	}
	if err := e.placeFile(d, c, old); err != nil {
		return err
	}
	def, typed := e.Config.Types[d.Type]
	if !typed || d.AttachmentTo != "" {
		return nil
	}
	if _, ok := d.Fields["planned_date"]; ok && planning.PlannedDate(*d) == "" {
		return errors.New("planned_date must be a calendar date in YYYY-MM-DD format")
	}
	for _, field := range def.Required {
		if field == "type" && d.Type != "" && def.Root != "" && def.ID == nil {
			continue
		}
		if v := d.Fields[field]; v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			return fmt.Errorf("missing %s", field)
		}
	}
	if !def.Statuses.Allows(d.Status) {
		return fmt.Errorf("invalid status, expected %v", def.Statuses.Labels())
	}
	if def.ID == nil {
		if d.ID != "" {
			return errors.New("unnumbered type")
		}
		return nil
	}
	if !regexp.MustCompile("^" + regexp.QuoteMeta(def.ID.Prefix) + "-[0-9]+$").MatchString(d.ID) {
		return fmt.Errorf("expected %s-<number>", def.ID.Prefix)
	}
	if old.ID == d.ID {
		return nil
	}
	if old.ID != "" && (old.Type != d.Type || c.Base == "" || adopt) {
		return errors.New("ID correction requires the same type, a base version and a correction reservation")
	}
	key := numberKey(d.ID)
	for _, ev := range e.Events {
		for _, past := range ev.After {
			if numberKey(past.ID) == key {
				return errors.New("previously used ID")
			}
		}
		if r := ev.Reservation; r != nil && numberKey(r.ID) == key {
			if r.ID == d.ID && c.Reservation == r.Token && d.Type == r.Type && r.Corrects == old.ID {
				adopt = true
				continue
			}
			return errors.New("reservation token mismatch")
		}
	}
	if adopt {
		return nil
	}
	return errors.New("reserve the ID first or adopt the existing file through import_pmo")
}

func (e *Engine) Report(a ReportArgs) (map[string]any, error) {
	digest := document.Hash(document.Encode(a))
	if m, err := e.Retry(a.Request, digest); err != nil || m != nil {
		if err == nil {
			err = e.publish()
		}
		if err == nil && a.Import != "" {
			return e.nextImport(m)
		}
		return m, err
	}
	if strings.TrimSpace(a.Reason) == "" {
		return nil, errors.New("give a reason")
	}
	if a.Import != "" {
		if err := e.checkTask(a); err != nil {
			return nil, err
		}
		if a.Result != nil {
			return e.importDecision(a, digest)
		}
	}
	if !e.Managed || len(a.Changes) == 0 {
		return nil, errors.New("managed project and changes required")
	}
	var refresh []string
	for _, c := range a.Changes {
		refresh = append(refresh, c.Path)
	}
	if err := e.Scan(false, refresh...); err != nil {
		return nil, err
	}
	ev := storage.Event{Import: a.Import, Request: a.Request, Digest: digest, Reason: a.Reason}
	next := maps.Clone(e.Accepted)
	seen := map[string]bool{}
	versions := map[string]string{}
	for _, c := range a.Changes {
		oldPath := c.Path
		if c.OldPath != "" {
			oldPath = c.OldPath
		}
		if !document.Source(c.Path) || !document.Source(oldPath) || seen[c.Path] || seen[oldPath] {
			return nil, errors.New("invalid or repeated change path")
		}
		seen[c.Path] = true
		seen[oldPath] = true
		old, known := e.Accepted[oldPath]
		if c.Base != "" && c.Base != old.Version {
			return nil, fmt.Errorf("%s: stale base version", oldPath)
		}
		if oldPath != c.Path {
			if ev.Moves == nil {
				ev.Moves = map[string]string{}
			}
			ev.Moves[c.Path] = oldPath
		}
		if c.Delete || oldPath != c.Path {
			if _, ok := e.Observed[oldPath]; ok {
				return nil, fmt.Errorf("%s still exists", oldPath)
			}
			if !known && (a.Import == "" || c.Delete) {
				return nil, fmt.Errorf("unknown old path %s", oldPath)
			}
			if _, exists := next[c.Path]; oldPath != c.Path && exists {
				return nil, errors.New("destination already registered")
			}
		}
		if known {
			ev.Before = append(ev.Before, old)
			delete(next, oldPath)
		}
		if c.Delete {
			continue
		}
		d, ok := e.Observed[c.Path]
		if !ok {
			return nil, fmt.Errorf("file not found: %s", c.Path)
		}
		if err := e.classify(&d, c, old, a.Import != ""); err != nil {
			return nil, fmt.Errorf("%s: %w", c.Path, err)
		}
		if d.ID != "" {
			key := numberKey(d.ID)
			for p, other := range e.Observed {
				if p != d.Path && numberKey(other.ID) == key {
					return nil, fmt.Errorf("%s is also claimed by %s", d.ID, p)
				}
			}
		}
		if old.ID != "" && d.ID == "" {
			return nil, errors.New("cannot change an accepted ID")
		}
		for _, l := range d.Links {
			if l.External && !l.Hint {
				return nil, fmt.Errorf("%s:%d: internalize or remove external link %s", c.Path, l.Line, l.Target)
			}
		}
		n, _ := strconv.Atoi(strings.TrimPrefix(old.Version, "v"))
		d.Version = fmt.Sprintf("v%d", n+1)
		key := d.ID
		if key == "" {
			key = d.Path
		}
		versions[key] = d.Version
		ev.After = append(ev.After, d)
		next[d.Path] = d
	}
	if err := e.Config.ValidateRelationships(next, e.rangesEnabled()); err != nil {
		return nil, err
	}
	outputs, err := e.registers(next)
	if err != nil {
		return nil, err
	}
	for _, p := range slices.Sorted(maps.Keys(outputs)) {
		d := document.Parse(p, []byte(outputs[p]))
		prev, known := next[p]
		if known && prev.Hash == d.Hash {
			continue
		}
		if seen[p] {
			for i, v := range ev.After {
				if v.Path == p {
					d.Type = v.Type
					d.Version = v.Version
					ev.After[i] = d
				}
			}
			continue
		}
		if known {
			if e.State(p) != "accepted" {
				return nil, fmt.Errorf("reconcile edits to register %s first", p)
			}
			ev.Before = append(ev.Before, prev)
		}
		if !known && e.Observed[p].Path != "" {
			continue
		}
		n, _ := strconv.Atoi(strings.TrimPrefix(prev.Version, "v"))
		d.Type = "register"
		d.Version = fmt.Sprintf("v%d", n+1)
		ev.After = append(ev.After, d)
	}
	ev.Receipt = map[string]any{"accepted": true, "updated": slices.Sorted(maps.Keys(outputs)), "change_id": len(e.Events) + 1, "versions": versions}
	if err := e.AppendEvent(ev); err != nil {
		return nil, err
	}
	if err := e.publishEvent(ev, outputs); err != nil {
		return nil, err
	}
	if a.Import != "" {
		return e.nextImport(ev.Receipt)
	}
	return ev.Receipt, nil
}

func (e *Engine) publish() error {
	if _, err := e.indexes(true); err != nil {
		return err
	}
	outputs, err := e.registers(e.Accepted)
	if err != nil {
		return err
	}
	return e.writeRegisters(outputs)
}

func (e *Engine) publishEvent(ev storage.Event, outputs map[string]string) error {
	if e.Portable {
		return e.writeRegisters(outputs)
	}
	keep := map[string]bool{}
	for _, d := range ev.After {
		if err := e.MetadataPath(d.IndexPath()); err != nil {
			return err
		}
		keep[d.IndexPath()] = true
		if err := e.Write(d.IndexPath(), append(document.Encode(d), '\n')); err != nil {
			return err
		}
	}
	for _, d := range ev.Before {
		if !keep[d.IndexPath()] {
			if err := e.RemoveIndex(d.IndexPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return e.writeRegisters(outputs)
}

func (e *Engine) writeRegisters(outputs map[string]string) error {
	if len(outputs) == 0 {
		return nil
	}
	for p, body := range outputs {
		if err := e.Write(p, []byte(body)); err != nil {
			return err
		}
	}
	return e.Scan(false)
}

func (e *Engine) registers(records map[string]document.Doc) (map[string]string, error) {
	return e.renderRegisters(e.Config, records, nil)
}

func (e *Engine) renderRegisters(cfg catalog.Config, records map[string]document.Doc, revised map[string]string) (map[string]string, error) {
	outputs := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(cfg.Types)) {
		r := cfg.Types[k].Register
		if r == nil {
			continue
		}
		body, ok := outputs[r.Path]
		if !ok {
			body, ok = revised[r.Path]
		}
		begin, end := "<!-- projmo:begin "+r.Section+" -->", "<!-- projmo:end "+r.Section+" -->"
		if !ok {
			b, err := e.Root.ReadFile(r.Path)
			if errors.Is(err, fs.ErrNotExist) {
				body = begin + "\n" + end + "\n"
			} else if err != nil {
				return nil, err
			} else {
				body = string(b)
			}
		}
		left, rest, _ := strings.Cut(body, begin)
		_, right, found := strings.Cut(rest, end)
		if !found || strings.Count(body, begin) != 1 || strings.Count(body, end) != 1 {
			return nil, fmt.Errorf("provide one managed %s section in %s", r.Section, r.Path)
		}
		var rows bytes.Buffer
		rows.WriteString("\n| Record | Status | Transferred to |\n| --- | --- | --- |\n")
		for _, p := range slices.Sorted(maps.Keys(records)) {
			d := records[p]
			if d.Type != k || d.AttachmentTo != "" {
				continue
			}
			link, err := relativePath(r.Path, p)
			if err != nil {
				return nil, err
			}
			transfer, _ := d.Fields["transferred_to"].(string)
			title := d.Title
			if title == "" {
				title = p
			}
			fmt.Fprintf(&rows, "| [%s](%s) | %s | %s |\n", strings.ReplaceAll(title, "|", "\\|"), link, d.Status, transfer)
		}
		outputs[r.Path] = left + begin + rows.String() + end + right
	}
	return outputs, nil
}
