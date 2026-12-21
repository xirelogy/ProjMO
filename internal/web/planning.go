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
	Columns                            []kanbanColumn
}

type kanbanColumn struct {
	NoStatus bool
	Label    string
	Cards    []webItem
}

func listPlans(q url.Values) planningPage {
	target := maps.Clone(q)
	target.Del("offset")
	var plans planningPage
	if target.Get("view") == "kanban" {
		plans.View = "kanban"
	}
	// Toggling the day leaves the current layout and folder scope intact.
	toggle := maps.Clone(target)
	if toggle.Has("planned") {
		toggle.Del("planned")
	} else {
		toggle.Set("planned", "today")
	}
	plans.TodayURL = listPath(toggle)
	if plans.View == "kanban" {
		target.Del("view")
	}
	plans.ListURL = listPath(target)
	target.Set("view", "kanban")
	plans.KanbanURL = listPath(target)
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
	v.Permalink = base
	if view == "kanban" {
		v.Permalink += "/view/kanban"
		toggle += "/view/kanban"
	}
	v.Plans = planningPage{View: view, ListURL: base, KanbanURL: base + "/view/kanban", TodayURL: toggle}
	if view == "kanban" {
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
}

func (e *Reader) addPlanningItem(v *webPage, d document.Doc, state string) {
	title := d.Title
	if title == "" {
		title = path.Base(d.Path)
	}
	if d.ID != "" {
		title = strings.TrimPrefix(title, d.ID+" — ")
	}
	v.Items = append(v.Items, webItem{Priority: e.Config.Priority(d), ID: d.ID, Title: title, Path: d.Path, URL: e.documentURL(d.Path, ""),
		TypeLabel: v.Types[d.Type], State: state,
		statusBadge: statusBadge{Status: d.Status, Category: e.Config.StatusCategory(d)}})
}

// Preserve each record's exact label, including custom and unclassified stages.
// For mixed workflows order open stages before closed ones.
func (e *Reader) kanban(v *webPage) {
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
	}
	keys := slices.Sorted(maps.Keys(groups))
	for _, category := range []string{"open", "", "closed"} {
		for _, key := range keys {
			if cards := groups[key]; key != "" && len(cards) > 0 && cards[0].Category == category {
				add(key, false)
			}
		}
	}
	add("", false)
}
