package engine

import (
	"slices"
	"strings"

	"projmo/internal/document"
	"projmo/internal/planning"
)

func (e *Engine) member(d document.Doc) planning.BatchMember {
	return planning.BatchMember{Priority: e.Config.Priority(d), ID: d.ID, Path: d.Path, Title: d.Title, Type: d.Type, Batch: e.Config.Types[d.Type].Batch,
		Status: d.Status, Category: e.Config.StatusCategory(d), State: e.State(d.Path), PlannedDate: planning.PlannedDate(d)}
}

// Project accepted records at query time. Never copy a task's status into a
// parent index. Expand each batch only once even when subplans share work.
func (e *Engine) batchRelations(result map[string]any, path string) {
	root := e.Accepted[path]
	if root.ID == "" || !e.Config.HasBatches() {
		return
	}
	batch := e.Config.Types[root.Type].Batch
	var byID map[string]string
	if batch {
		byID = make(map[string]string)
	}
	var parents []planning.BatchMember
	for _, d := range e.Accepted {
		if batch && d.ID != "" {
			byID[d.ID] = d.Path
		}
		if d.ID != "" && e.Config.Types[d.Type].Batch {
			ids, _ := d.Fields["members"].([]any)
			if slices.Contains(ids, any(root.ID)) {
				parents = append(parents, e.member(d))
			}
		}
	}
	if len(parents) > 0 {
		slices.SortFunc(parents, func(a, b planning.BatchMember) int { return strings.Compare(a.ID, b.ID) })
		result["member_of"] = parents
	}
	if !batch {
		return
	}
	rows := []planning.BatchMember{}
	expanded := map[string]bool{root.ID: true}
	var walk func(document.Doc, int)
	walk = func(parent document.Doc, depth int) {
		ids, _ := parent.Fields["members"].([]any)
		for _, v := range ids {
			id, _ := v.(string)
			child, ok := e.Accepted[byID[id]]
			if !ok {
				continue
			}
			row := e.member(child)
			row.Parent, row.Depth, row.Repeated = parent.ID, depth, expanded[id]
			rows = append(rows, row)
			expanded[id] = true
			if row.Batch && !row.Repeated {
				walk(child, depth+1)
			}
		}
	}
	walk(root, 0)
	result["members"] = rows
}
