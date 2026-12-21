package web

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/testutil"
)

func TestMixedWorkflowColumns(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	for _, spec := range []struct {
		key          string
		open, closed []string
	}{
		{"delivery", []string{"draft", "planned", "active"}, []string{"completed", "cancelled"}},
		{"risk", []string{"open", "deferred"}, []string{"closed"}},
		{"job", []string{"draft", "open", "deferred"}, []string{"done"}},
	} {
		cfg.Types[spec.key] = catalog.Definition{
			Root: spec.key + "/", Batch: spec.key == "delivery",
			ID:       &catalog.Number{Prefix: strings.ToUpper(spec.key), Digits: 2},
			Statuses: catalog.StatusRules{Groups: map[string][]string{"open": spec.open, "closed": spec.closed}},
		}
	}
	testutil.Require(t, e.SaveConfig(cfg))
	for _, spec := range []struct {
		key, label string
		count      int
	}{
		{"delivery", "active", 1}, {"risk", "deferred", 1}, {"job", "deferred", 1},
		{"job", "draft", 2}, {"risk", "closed", 13}, {"delivery", "completed", 8}, {"job", "done", 19},
	} {
		for i := range spec.count {
			path := fmt.Sprintf("%s/%s%d.md", spec.key, spec.label, i)
			testutil.Put(t, root, path, "---\ntype: "+spec.key+"\nstatus: "+spec.label+"\nplanned_date: 2027-04-01\n---\n# Sample")
		}
	}
	reader := New(e)
	h := reader.Handler("localhost")
	check := func(uri, want string) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://localhost"+uri, nil)
		r.Header.Set("X-ProjMO-Day", "2027-04-01")
		h.ServeHTTP(w, r)
		body := w.Body.String()
		var got []string
		for _, lane := range strings.Split(body, `<h3 id="lane-`)[1:] {
			_, heading, _ := strings.Cut(lane, "<span>")
			name, count, _ := strings.Cut(heading, "</span><b>")
			n, _, _ := strings.Cut(count, "</b>")
			got = append(got, name+":"+n)
		}
		if w.Code != 200 || strings.Join(got, " ") != want {
			t.Fatalf("%s HTTP %d: %v, want %s", uri, w.Code, got, want)
		}
	}
	check("/all/view/status", "draft:2 active:1 deferred:2 closed:13 done:19 completed:8")
	testutil.Put(t, root, "risk/new.md", "---\ntype: risk\nstatus: open\n---\n# Newly filed")
	e.Invalidate() // The file watcher may still be processing the write.
	for _, uri := range []string{"/all/view/status", "/all/sort/path/view/status", "/all/sort/id-asc/view/status"} {
		check(uri, "draft:2 open:1 active:1 deferred:2 closed:13 done:19 completed:8")
	}
	check("/all/planned/today/view/status", "draft:2 active:1 deferred:2 closed:13 done:19 completed:8")
	check("/all/search/Sample/view/status", "draft:2 active:1 deferred:2 closed:13 done:19 completed:8")
	check("/all/category/open/view/status", "draft:2 open:1 active:1 deferred:2")
	reader.kanbanOrder = []string{"open", "draft", "done", "closed"}
	check("/all/view/status", "open:1 draft:2 active:1 deferred:2 done:19 closed:13 completed:8")
	check("/catalog/job/view/status", "draft:2 open:0 deferred:1 done:19")
}

func TestMixedWorkflowConflicts(t *testing.T) {
	e := testutil.Engine(t, testutil.Fixture(t))
	e.Config = catalog.Initial()
	for _, key := range []string{"a", "b"} {
		steps := []string{"triage", "assess"}
		if key == "b" {
			slices.Reverse(steps)
		}
		e.Config.Types[key] = catalog.Definition{Statuses: catalog.StatusRules{Groups: map[string][]string{
			"open": append(steps, "ship"), "closed": {"retired", "approved"},
		}}}
	}
	e.Config.Types["c"] = catalog.Definition{Statuses: catalog.StatusRules{Groups: map[string][]string{
		"open": {"approved", "triage"}, "closed": {"retired"},
	}}}
	e.Config.Types["legacy"] = catalog.Definition{Statuses: catalog.StatusRules{Flat: []string{"verify", "archive"}}}
	reader := New(e)
	var cards []webItem
	for _, label := range []string{"", "retired", "verify", "archive", "assess", "ship", "triage", "extra", "approved"} {
		cards = append(cards, webItem{statusBadge: statusBadge{Status: label}})
	}
	cards = append(cards, webItem{statusBadge: statusBadge{Status: "approved", Category: "closed"}})
	for i := range 4 {
		page := webPage{Items: cards, Plans: planningPage{View: "status"}}
		page.Batch = i >= 2
		if page.Batch {
			page.Type = "a"
		}
		reader.kanban(&page)
		var labels []string
		for _, col := range page.Plans.Columns {
			labels = append(labels, col.Label)
			if col.Label == "approved" && (len(col.Cards) != 2 || col.Cards[0].Category == col.Cards[1].Category) {
				t.Fatalf("bad shared column: %+v", col)
			}
		}
		if got := strings.Join(labels, " "); got != "approved triage assess ship verify archive extra retired No status" {
			t.Fatalf("unexpected conflict order: %s", got)
		}
		slices.Reverse(cards)
	}
}

func TestKanbanOrderFlagValidation(t *testing.T) {
	reader := New(testutil.Engine(t, testutil.Fixture(t)))
	for _, arg := range []string{"", "stage,,other", "stage, stage", "unknown"} {
		if err := reader.Serve([]string{"--kanban-order", arg, "--port", "0"}); err == nil || !strings.Contains(err.Error(), "kanban-order") {
			t.Errorf("expected invalid order %q, got %v", arg, err)
		}
	}
}
