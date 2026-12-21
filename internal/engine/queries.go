package engine

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/planning"
)

func relativePath(from, to string) (string, error) {
	rel, err := filepath.Rel(filepath.Dir(from), to)
	u := url.URL{Path: filepath.ToSlash(rel)}
	return u.String(), err
}

type SearchArgs struct {
	// Internal web projections span the full result set, including subfolders.
	WholeScope     bool   `json:"-"`
	TrackedOnly    bool   `json:"-"`
	Sort           string `json:"sort,omitempty" jsonschema:"priority orders tasks and batches by numeric priority, 1 first, unset last"`
	PlannedDate    string `json:"planned_date,omitempty" jsonschema:"Exact planned work day on a task or batch (YYYY-MM-DD). Independent of batch targets."`
	StatusCategory string `json:"status_category,omitempty" jsonschema:"open or closed, across mapped workflows. Independent of exact status and index state."`
	Query          string `json:"query,omitempty"`
	Type           string `json:"type,omitempty"`
	Status         string `json:"status,omitempty"`
	Container      string `json:"container,omitempty"`
	State          string `json:"state,omitempty"`
	Limit          int    `json:"limit,omitempty"`
	Offset         int    `json:"offset,omitempty"`
}

func pageSize(n int) int {
	if n < 1 {
		return 20
	}
	return min(n, 100)
}

func (e *Engine) Search(a SearchArgs) (map[string]any, error) {
	if a.Sort != "" && a.Sort != "priority" {
		return nil, errors.New("sort must be priority or omitted")
	}
	rows, err := e.searchPage(a, a.Sort)
	if err != nil {
		return nil, err
	}
	return map[string]any{"results": rows}, nil
}

// Sequence is a configured numbering series and its normalized decimal suffix.
// The zero value represents an unnumbered record.
type Sequence struct{ prefix, digits string }

func (e *Engine) Sequence(d document.Doc) Sequence {
	n := e.Config.Types[d.Type].ID
	if n == nil {
		return Sequence{}
	}
	digits, ok := strings.CutPrefix(d.ID, n.Prefix+"-")
	if !ok || digits == "" {
		return Sequence{}
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return Sequence{}
		}
	}
	return Sequence{n.Prefix, cmp.Or(strings.TrimLeft(digits, "0"), "0")}
}

// Compare groups independent series by prefix, with missing numbers last.
// Comparing decimal strings avoids a fixed width or machine integer limit.
func (x Sequence) Compare(y Sequence, descending bool) int {
	if x.digits == "" || y.digits == "" {
		return cmp.Compare(len(y.digits), len(x.digits))
	}
	if x.prefix != y.prefix {
		return strings.Compare(x.prefix, y.prefix)
	}
	if descending {
		x, y = y, x
	}
	return cmp.Or(cmp.Compare(len(x.digits), len(y.digits)), strings.Compare(x.digits, y.digits))
}

func (e *Engine) searchPage(a SearchArgs, order string) ([]map[string]any, error) {
	return e.SearchIn(a, order, "", nil)
}

// Counts include all matching descendants before category filtering and pagination.
type CategoryCounts struct{ Open, Closed, Tracked, All int }

func (c CategoryCounts) Mixed() bool { return c.Tracked > 0 && c.Tracked < c.All }

func (e *Engine) SearchIn(a SearchArgs, order, folder string, counts *CategoryCounts) ([]map[string]any, error) {
	if a.PlannedDate != "" {
		if _, err := time.Parse(time.DateOnly, a.PlannedDate); err != nil {
			return nil, errors.New("planned_date must be a calendar date in YYYY-MM-DD format")
		}
	}
	if a.StatusCategory != "" && !catalog.ValidStatusCategory(a.StatusCategory) {
		return nil, errors.New("status_category must be open or closed")
	}
	dirs := map[string]int{}
	q := strings.TrimSpace(a.Query)
	byPriority := order == "priority"
	byID := q == "" && (order == "id-desc" || order == "id-asc")
	sql := "SELECT path, '' FROM files ORDER BY path"
	var params []any
	if q != "" {
		sql = `SELECT path, snippet(search,2,'[',']','…',18) FROM search WHERE search MATCH ? ORDER BY CASE WHEN title=? OR title LIKE ? THEN 0 ELSE 1 END, bm25(search,0,5,1),path`
		params = []any{`"` + strings.ReplaceAll(q, `"`, `""`) + `"`, q, q + "%"}
	}
	rows, err := e.db.Query(sql, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type hit struct {
		path, excerpt string
		key           Sequence
		priority      int64
	}
	var hits []hit
	limit := pageSize(a.Limit)
	if a.WholeScope {
		limit = len(e.Observed)
	}
	for rows.Next() {
		var p, excerpt string
		if err := rows.Scan(&p, &excerpt); err != nil {
			return nil, err
		}
		d := e.Document(p)
		if d.Path == "" || a.Type != "" && d.Type != a.Type || a.Container != "" && d.Container != a.Container || a.Status != "" && d.Status != a.Status || a.State != "" && e.State(p) != a.State {
			continue
		}
		if a.PlannedDate != "" && planning.PlannedDate(d) != a.PlannedDate {
			continue
		}
		var rel string
		if folder != "" {
			var ok bool
			rel, ok = strings.CutPrefix(p, folder+"/")
			if !ok {
				continue
			}
		}
		category := e.Config.StatusCategory(d)
		if counts != nil {
			counts.All++
			if d.Status != "" {
				counts.Tracked++
			}
			switch category {
			case "open":
				counts.Open++
			case "closed":
				counts.Closed++
			}
		}
		if (a.TrackedOnly && d.Status == "") || (a.StatusCategory != "" && a.StatusCategory != category) {
			continue
		}
		if name, _, nested := strings.Cut(rel, "/"); nested && !a.WholeScope {
			dirs[name]++
			continue
		}
		if byID || byPriority || folder != "" {
			h := hit{path: p, excerpt: excerpt}
			if byID {
				h.key = e.Sequence(d)
			}
			if byPriority {
				h.priority = e.Config.Priority(d)
			}
			hits = append(hits, h)
			continue
		}
		if a.Offset > 0 {
			a.Offset--
			continue
		}
		if len(hits) < limit {
			hits = append(hits, hit{path: p, excerpt: excerpt})
		}
		if counts == nil && len(hits) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if byPriority {
		// Preserve path order or full-text relevance for ties.
		slices.SortStableFunc(hits, func(x, y hit) int {
			if x.priority == 0 || y.priority == 0 {
				return cmp.Compare(y.priority, x.priority)
			}
			return cmp.Compare(x.priority, y.priority)
		})
	} else if byID {
		// The input is in path order. Keep that order for ties and invalid IDs.
		slices.SortStableFunc(hits, func(x, y hit) int {
			return x.key.Compare(y.key, order == "id-desc")
		})
	}
	results := make([]map[string]any, 0, len(hits))
	if folder != "" || byID || byPriority {
		for _, dir := range slices.Sorted(maps.Keys(dirs)) {
			if a.Offset > 0 {
				a.Offset--
				continue
			}
			results = append(results, map[string]any{"folder": dir, "count": dirs[dir]})
			if len(results) == limit {
				return results, nil
			}
		}
		hits = hits[min(max(0, a.Offset), len(hits)):]
		hits = hits[:min(limit-len(results), len(hits))]
	}
	for _, h := range hits {
		d := e.Document(h.path)
		row := map[string]any{"path": h.path, "title": d.Title, "id": d.ID, "type": d.Type, "container": d.Container, "attachment_to": d.AttachmentTo, "status": d.Status, "status_category": e.Config.StatusCategory(d), "state": e.State(h.path), "excerpt": h.excerpt}
		if rank := e.Config.Priority(d); rank != 0 {
			row["priority"] = rank
		}
		if date := planning.PlannedDate(d); date != "" {
			row["planned_date"] = date
		}
		if accepted := e.Accepted[h.path]; accepted.ID != "" && e.Config.Types[accepted.Type].Task {
			v, err := planning.ParseEffort(accepted, e.rangesEnabled())
			if err != nil {
				return nil, err
			}
			row["task_effort"] = v
		}
		results = append(results, row)
	}
	return results, nil
}

type ReadArgs struct {
	Path    string `json:"path" jsonschema:"Relative file path or record ID"`
	Section string `json:"section,omitempty"`
	Start   int    `json:"start,omitempty"`
	Lines   int    `json:"lines,omitempty"`
}

func (e *Engine) Resolve(p string) (document.Doc, error) {
	if d := e.Document(p); d.Path != "" {
		return d, nil
	}
	if p != "" {
		p = e.CurrentID(p)
		for _, d := range e.Accepted {
			if d.ID == p {
				if e.State(d.Path) == "missing" {
					return document.Doc{}, errors.New("accepted record missing from disk")
				}
				return e.Document(d.Path), nil
			}
		}
	}
	return document.Doc{}, fmt.Errorf("unknown file or ID %q", p)
}

func (e *Engine) Read(a ReadArgs) (map[string]any, error) {
	d, err := e.Resolve(a.Path)
	if err != nil {
		return nil, err
	}
	body, err := e.Body(d.Path)
	if err != nil {
		return nil, err
	}
	if !d.Markdown() && !document.HasSource(d, body) {
		return map[string]any{"metadata": d, "status": d.Status, "status_category": e.Config.StatusCategory(d)}, nil
	}
	lines := strings.Split(body, "\n")
	start, end := max(a.Start, 1), len(lines)
	if a.Section != "" {
		level := 0
		for _, h := range d.Headings {
			if level == 0 && (strings.EqualFold(h.Name, a.Section) || document.Slug(h.Name) == a.Section) {
				level = h.Level
				start = max(start, h.Line)
				continue
			}
			if level != 0 && h.Level <= level {
				end = h.Line - 1
				break
			}
		}
		if level == 0 {
			return nil, errors.New("unknown section")
		}
	}
	if start > end {
		return nil, errors.New("start beyond section")
	}
	if a.Lines <= 0 {
		a.Lines = 100
	}
	end = min(end, start+min(a.Lines, 300)-1)
	result := map[string]any{"status": d.Status, "status_category": e.Config.StatusCategory(d), "path": d.Path, "state": e.State(d.Path), "headings": d.Headings, "start": start, "end": end, "text": strings.Join(lines[start-1:end], "\n"), "accepted_version": e.Accepted[d.Path].Version}
	if !d.Markdown() {
		result["metadata"] = d
	}
	if rank := e.Config.Priority(d); rank != 0 {
		result["priority"] = rank
	}
	e.batchRelations(result, d.Path)
	if err := e.addWorkload(result, d.Path); err != nil {
		return nil, err
	}
	return result, nil
}

type PathArgs struct {
	Path string `json:"path" jsonschema:"Relative path or record ID"`
}

func (e *Engine) Related(a PathArgs) (map[string]any, error) {
	d, err := e.Resolve(a.Path)
	if err != nil {
		return nil, err
	}
	inbound := []map[string]any{}
	for _, p := range slices.Sorted(maps.Keys(e.Observed)) {
		doc := e.Observed[p]
		for _, l := range doc.Links {
			if !l.External && l.Target == d.Path {
				inbound = append(inbound, map[string]any{"path": p, "line": l.Line})
			}
		}
		if d.ID != "" && e.Document(p).AttachmentTo == d.ID {
			inbound = append(inbound, map[string]any{"path": p, "relation": "attachment_to"})
		}
		if owner := e.Accepted[p]; d.ID != "" && e.Config.Types[owner.Type].Task {
			targets, _ := owner.Fields["implemented_by"].([]any)
			if slices.Contains(targets, any(d.ID)) {
				inbound = append(inbound, map[string]any{"path": p, "relation": "implemented_by"})
			}
		}
		if d.ID != "" && doc.Fields["transferred_to"] == d.ID {
			inbound = append(inbound, map[string]any{"path": p, "relation": "transferred_to"})
		}
	}
	m := map[string]any{"outgoing": d.Links, "fields": d.Fields, "backlinks": inbound}
	if rank := e.Config.Priority(d); rank != 0 {
		m["priority"] = rank
	}
	if err := e.addWorkload(m, d.Path); err != nil {
		return nil, err
	}
	e.batchRelations(m, d.Path)
	if parents, ok := m["member_of"].([]planning.BatchMember); ok {
		for _, parent := range parents {
			inbound = append(inbound, map[string]any{"path": parent.Path, "relation": "batch_member"})
		}
		m["backlinks"] = inbound
	}
	if d.AttachmentTo != "" {
		m["attachment_to"] = d.AttachmentTo
	}
	if d.ID != "" {
		r, err := e.Search(SearchArgs{Query: d.ID})
		if err != nil {
			return nil, err
		}
		m["mentions"] = r["results"]
	}
	return m, nil
}

// Follow vacated IDs in event order. A reused ID belongs to its current
// owner, including when the previous owner moved within the same event.
func (e *Engine) CurrentID(id string) string {
	for _, ev := range e.Events {
		if c := ev.CatalogChange; c != nil {
			if dest, ok := c.Mapping[id]; ok {
				reused := false
				for _, next := range c.Mapping {
					if next == id {
						reused = true
						break
					}
				}
				if !reused {
					id = dest
				}
			}
		}
		if r := ev.Reservation; r != nil && r.Corrects != "" && r.Corrects == id {
			for _, d := range e.Accepted {
				if d.ID == id {
					return id
				}
			}
			id = r.ID
		}
	}
	return id
}

func (e *Engine) History(a PathArgs) (map[string]any, error) {
	if a.Path == "" {
		return nil, errors.New("path or ID required")
	}
	// A path at a particular event identifies the record even when another
	// record acquires its public ID. Follow exactly one predecessor per event.
	p := a.Path
	if _, ok := e.Accepted[p]; !ok {
		p = e.CurrentID(p)
		for _, d := range e.Accepted {
			if d.ID == p {
				p = d.Path
				break
			}
		}
	}
	events := []map[string]any{}
	for _, ev := range slices.Backward(e.Events) {
		var after, before document.Doc
		for _, d := range ev.After {
			if d.Path == p || d.ID == p {
				after = d
				break
			}
		}
		if after.Path != "" {
			p = after.Path
			if prev, ok := ev.Moves[p]; ok {
				p = prev
			}
		}
		for _, d := range ev.Before {
			if d.Path == p || d.ID == p {
				before = d
				break
			}
		}
		if after.Path == "" && before.Path == "" {
			continue
		}
		item := map[string]any{"request_id": ev.Request, "time": ev.Time, "reason": ev.Reason, "before": ev.Before, "after": ev.After}
		if ev.CatalogChange != nil {
			item["before"], item["after"] = []document.Doc{}, []document.Doc{}
			if before.Path != "" {
				item["before"] = []document.Doc{before}
			}
			if after.Path != "" {
				item["after"] = []document.Doc{after}
			}
		}
		events = append(events, item)
		if before.Path == "" {
			break
		}
		p = before.Path
	}
	return map[string]any{"events": events}, nil
}
