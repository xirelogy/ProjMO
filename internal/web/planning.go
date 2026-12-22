package web

import (
	"cmp"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"

	"projmo/internal/document"
	"projmo/internal/planning"
)

type planningPage struct {
	View, ListURL, KanbanURL, TodayURL string
	WorkflowURL, StatusURL             string
	ListTodayURL, KanbanTodayURL       string
	Workflow                           bool
	Columns                            []kanbanColumn
}

type kanbanColumn struct {
	NoStatus     bool
	Bucket, Tone string
	Label        string
	Cards        []webItem
}

func isBoard(view string) bool {
	return view == "kanban" || view == "status" || view == "workflow"
}

func listPlans(q url.Values) planningPage {
	target := maps.Clone(q)
	target.Del("offset")
	var plans planningPage
	if view := target.Get("view"); isBoard(view) {
		plans.View = view
	}
	// Toggling the day leaves the current layout and folder scope intact.
	toggle := maps.Clone(target)
	if toggle.Has("planned") {
		toggle.Del("planned")
	} else {
		toggle.Set("planned", "today")
	}
	plans.TodayURL = listPath(toggle)
	if plans.View != "" {
		target.Del("view")
	}
	plans.ListURL = listPath(target)
	target.Set("view", cmp.Or(plans.View, "kanban"))
	plans.KanbanURL = listPath(target)
	target.Set("view", "workflow")
	plans.WorkflowURL = listPath(target)
	target.Set("view", "status")
	plans.StatusURL = listPath(target)
	return plans
}

func (e *Reader) memberPlans(v *webPage, view string) {
	base, toggle := v.Permalink, v.Permalink+"/planned/today"
	if v.Day != "" {
		base, toggle = toggle, base
		v.Members = slices.DeleteFunc(v.Members, func(m planning.BatchMember) bool {
			return m.Repeated || m.PlannedDate != v.Day
		})
	}
	for _, row := range v.Members {
		if row.Batch || row.Repeated {
			continue
		}
		v.TaskCount++
		switch row.Category {
		case "open":
			v.OpenTasks++
		case "closed":
			v.ClosedTasks++
		default:
			v.UnclassifiedTasks++
		}
	}
	// A batch serves both presentations. Keep the link targets usable
	// without scripting and preserve the requested board grouping.
	suffix := "/view/" + cmp.Or(view, "kanban")
	v.Plans = planningPage{
		View: view, ListURL: base, KanbanURL: base + suffix,
		ListTodayURL: toggle, KanbanTodayURL: toggle + suffix,
		WorkflowURL: base + "/view/workflow", StatusURL: base + "/view/status",
	}
	v.Permalink, v.Plans.TodayURL = base, toggle
	if isBoard(view) {
		v.Permalink, v.Plans.TodayURL = v.Plans.KanbanURL, v.Plans.KanbanTodayURL
	}
	for _, m := range v.Members {
		if !m.Repeated && (!m.Batch || v.Day != "") {
			e.addPlanningItem(v, e.Accepted[m.Path], m.State)
		}
	}
	// Sort only the board projection. Keep the authored membership intact.
	slices.SortFunc(v.Items, func(a, b webItem) int {
		x := e.Sequence(e.Accepted[a.Path])
		y := e.Sequence(e.Accepted[b.Path])
		return cmp.Or(x.Compare(y, true), strings.Compare(a.Path, b.Path))
	})
	e.kanban(v)
}

func (e *Reader) addPlanningItem(v *webPage, d document.Doc, state string) {
	title := d.Title
	if title == "" {
		title = path.Base(d.Path)
	}
	if d.ID != "" {
		title = strings.TrimPrefix(title, d.ID+" — ")
	}
	badge := e.kanbanMap.Badge(d.Type, d.Status, e.Config.StatusCategory(d))
	v.Items = append(v.Items, webItem{Priority: e.Config.Priority(d), ID: d.ID, Title: title, Path: d.Path, URL: e.documentURL(d.Path, ""),
		TypeLabel: v.Types[d.Type], State: state,
		statusBadge: badge})
}

// Preserve each record's exact label, including custom and unclassified stages.
// For mixed workflows order open stages before closed ones.
func (e *Reader) kanban(v *webPage) {
	v.Plans.Workflow = v.Plans.View != "status"
	if v.Plans.Workflow {
		v.Plans.Columns = workflowColumns(v.Items)
		return
	}
	groups := map[string][]webItem{}
	for _, item := range v.Items {
		groups[item.Status] = append(groups[item.Status], item)
	}
	add := func(label string, empty bool) {
		cards, ok := groups[label]
		if !ok && !empty {
			return
		}
		delete(groups, label)
		noStatus := label == ""
		if noStatus {
			label = "No status"
		}
		v.Plans.Columns = append(v.Plans.Columns, kanbanColumn{Label: label, NoStatus: noStatus, Cards: cards})
	}
	if v.Type != "" && !v.Batch {
		seen := map[string]bool{}
		for _, label := range e.Config.Types[v.Type].Statuses.Labels() {
			if label != "" && !seen[label] {
				seen[label] = true
				add(label, v.Status == "" && v.Category != "open" && v.Category != "closed")
			}
		}
		// Keep unexpected labels after the configured single-type columns.
		for _, label := range slices.Sorted(maps.Keys(groups)) {
			if label != "" {
				add(label, false)
			}
		}
	} else {
		for _, label := range mixedColumnOrder(e.Config, e.kanbanOrder, groups) {
			add(label, false)
		}
	}
	add("", false)
}
