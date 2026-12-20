package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"projmo/internal/document"
)

// A reference identifies an accepted result, never a physical line number.
// Both numbers are one-based. Entries are resolved against the transaction's
// input state, so transfers and simultaneous renames are unambiguous.
type RecordRef [2]int

type logHeader struct {
	Format   int    `json:"format"`
	Parent   string `json:"parent"`
	Versions bool   `json:"derive_versions,omitempty"`
	Event
}

type changeRow struct {
	Op    string                     `json:"op"`
	Base  int                        `json:"base,omitempty"` // index into the ordered input references
	From  string                     `json:"from,omitempty"` // imports can move a previously unregistered path
	Set   map[string]json.RawMessage `json:"set,omitempty"`
	Clear []string                   `json:"clear,omitempty"`
}

func resultVersions(docs []document.Doc) map[string]string {
	m := map[string]string{}
	for _, d := range docs {
		k := d.ID
		if k == "" {
			k = d.Path
		}
		m[k] = d.Version
	}
	return m
}

func docFields(d document.Doc) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(document.Encode(d), &m); err != nil {
		panic(err)
	}
	return m
}

// Input references preserve Before order for history. A referenced input
// with no corresponding output is a deletion.
func (e *Log) LogBytes(ev Event) ([]byte, error) {
	var buf bytes.Buffer
	line := func(v any) { buf.Write(document.Encode(v)); buf.WriteByte('\n') }
	h := logHeader{Format: 1, Parent: e.Tip, Event: ev}
	h.Before, h.After, h.Moves, h.Claims = nil, nil, nil, nil
	if v, ok := ev.Receipt["versions"]; ok && bytes.Equal(document.Encode(v), document.Encode(resultVersions(ev.After))) {
		h.Versions = true
		h.Receipt = maps.Clone(ev.Receipt)
		delete(h.Receipt, "versions")
	}
	line(h)
	for _, id := range ev.Claims {
		line([]any{"claim", id})
	}
	inputs := map[string]int{}
	for i, d := range ev.Before {
		r, ok := e.refs[d.Path]
		if !ok || !bytes.Equal(document.Encode(e.Accepted[d.Path]), document.Encode(d)) {
			return nil, fmt.Errorf("unexpected prior record %q", d.Path)
		}
		inputs[d.Path] = i + 1
		line([]any{"base", r[0], r[1]})
	}
	counts := map[string]int{}
	for _, d := range ev.After {
		p := d.Path
		if v, ok := ev.Moves[p]; ok {
			p = v
		}
		if i := inputs[p]; i > 0 && slices.Equal(ev.Before[i-1].Links, d.Links) {
			continue
		}
		for _, l := range d.Links {
			counts[l.Target]++
		}
	}
	symbols := map[string]int{}
	for _, t := range slices.Sorted(maps.Keys(counts)) {
		if (counts[t]-1)*(len(t)-4) > 16 {
			symbols[t] = len(symbols) + 1
			line([]any{"T", symbols[t], t})
		}
	}
	for _, d := range ev.After {
		prev, moved := ev.Moves[d.Path]
		if !moved {
			prev = d.Path
		}
		r := changeRow{Op: "add", Base: inputs[prev], Set: docFields(d)}
		var base document.Doc
		if r.Base != 0 {
			r.Op = "edit"
			base = ev.Before[r.Base-1]
			for k, v := range docFields(base) {
				if w, ok := r.Set[k]; !ok {
					r.Clear = append(r.Clear, k)
				} else if bytes.Equal(v, w) {
					delete(r.Set, k)
				}
			}
		}
		if moved {
			r.Op = "move"
			if r.Base == 0 {
				r.From = prev
			}
		}
		for _, k := range []string{"headings", "links", "claims"} {
			if _, ok := r.Set[k]; ok {
				delete(r.Set, k)
				if r.Base != 0 {
					r.Clear = append(r.Clear, k)
				}
			}
		}
		slices.Sort(r.Clear)
		line(r)
		if !slices.Equal(base.Headings, d.Headings) {
			for _, v := range d.Headings {
				line([]any{"H", v.Line, v.Level, v.Name})
			}
		}
		if !slices.Equal(base.Links, d.Links) {
			for _, v := range d.Links {
				var target any = v.Target
				if n, ok := symbols[v.Target]; ok {
					target = n
				}
				row := []any{"L", v.Line, target}
				if v.Fragment != "" || v.External || v.Hint {
					row = append(row, v.Fragment)
				}
				if v.External || v.Hint {
					row = append(row, v.External, v.Hint)
				}
				line(row)
			}
		}
		if !slices.Equal(base.Claims, d.Claims) {
			for _, v := range d.Claims {
				line([]any{"C", v})
			}
		}
	}
	line([]string{"end", document.Hash(buf.Bytes())})
	return buf.Bytes(), nil
}

var ErrLog = errors.New("invalid, incomplete or divergent event log")

func (e *Log) DecodeLog(data []byte) (Event, error) {
	var h logHeader
	first, rest, ok := bytes.Cut(data, []byte("\n"))
	if !ok || json.Unmarshal(first, &h) != nil || h.Format != 1 || h.Parent != e.Tip || h.Before != nil || h.After != nil || h.Claims != nil || h.Moves != nil {
		return Event{}, ErrLog
	}
	ev := h.Event
	var targets []string
	var out *document.Doc
	used := map[int]bool{}
	for len(rest) > 0 {
		offset := len(data) - len(rest)
		var b []byte
		b, rest, ok = bytes.Cut(rest, []byte("\n"))
		if !ok || len(b) == 0 {
			return Event{}, ErrLog
		}
		if b[0] == '{' {
			var row changeRow
			if json.Unmarshal(b, &row) != nil || row.Base < 0 || row.Base > len(ev.Before) || used[row.Base] {
				return Event{}, ErrLog
			}
			fields := map[string]json.RawMessage{}
			from := row.From
			if row.Base > 0 {
				used[row.Base] = true
				prev := ev.Before[row.Base-1]
				fields = docFields(prev)
				from = prev.Path
			}
			for _, key := range row.Clear {
				delete(fields, key)
			}
			maps.Copy(fields, row.Set)
			var d document.Doc
			if json.Unmarshal(document.Encode(fields), &d) != nil || !document.Source(d.Path) {
				return Event{}, ErrLog
			}
			switch row.Op {
			case "add":
				if row.Base != 0 {
					return Event{}, ErrLog
				}
			case "edit":
				if from != d.Path {
					return Event{}, ErrLog
				}
			case "move":
				if !document.Source(from) || from == d.Path {
					return Event{}, ErrLog
				}
				if ev.Moves == nil {
					ev.Moves = map[string]string{}
				}
				ev.Moves[d.Path] = from
			default:
				return Event{}, ErrLog
			}
			ev.After = append(ev.After, d)
			out = &ev.After[len(ev.After)-1]
			continue
		}
		var parts []json.RawMessage
		var tag string
		if json.Unmarshal(b, &parts) != nil || len(parts) < 2 || json.Unmarshal(parts[0], &tag) != nil {
			return Event{}, ErrLog
		}
		read := func(values ...any) bool {
			if len(parts) != len(values)+1 {
				return false
			}
			for i, v := range values {
				if json.Unmarshal(parts[i+1], v) != nil {
					return false
				}
			}
			return true
		}
		var i, j int
		var s string
		switch tag {
		case "end":
			if !read(&s) || len(rest) != 0 || s != document.Hash(data[:offset]) {
				return Event{}, ErrLog
			}
			if h.Versions {
				if ev.Receipt == nil {
					return Event{}, ErrLog
				}
				ev.Receipt["versions"] = resultVersions(ev.After)
			}
			return ev, nil
		case "base":
			if !read(&i, &j) || i < 1 || i > len(e.Events) || j < 1 || j > len(e.Events[i-1].After) {
				return Event{}, ErrLog
			}
			d := e.Events[i-1].After[j-1]
			if e.refs[d.Path] != (RecordRef{i, j}) {
				return Event{}, ErrLog
			}
			ev.Before = append(ev.Before, d)
		case "T":
			if !read(&i, &s) || i != len(targets)+1 {
				return Event{}, ErrLog
			}
			targets = append(targets, s)
		case "claim":
			if !read(&s) {
				return Event{}, ErrLog
			}
			ev.Claims = append(ev.Claims, s)
		case "C":
			if out == nil || !read(&s) {
				return Event{}, ErrLog
			}
			out.Claims = append(out.Claims, s)
		case "H":
			var v document.Heading
			if out == nil || !read(&v.Line, &v.Level, &v.Name) {
				return Event{}, ErrLog
			}
			out.Headings = append(out.Headings, v)
		case "L":
			var l document.Link
			var target json.RawMessage
			args := []any{&l.Line, &target, &l.Fragment, &l.External, &l.Hint}
			if out == nil || (len(parts) != 3 && len(parts) != 4 && len(parts) != 6) || !read(args[:len(parts)-1]...) {
				return Event{}, ErrLog
			}
			if json.Unmarshal(target, &l.Target) != nil {
				if json.Unmarshal(target, &i) != nil || i <= 0 || i > len(targets) {
					return Event{}, ErrLog
				}
				l.Target = targets[i-1]
			}
			out.Links = append(out.Links, l)
		default:
			return Event{}, ErrLog
		}
	}
	return Event{}, ErrLog
}
