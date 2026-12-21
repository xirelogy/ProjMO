package web

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/engine"
	"projmo/internal/testutil"
)

func TestPlanningViews(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["job"] = catalog.Definition{Root: "jobs/", Statuses: catalog.StatusRules{Groups: map[string][]string{"open": {"review", "waiting"}, "closed": {"fixed"}}}}
	testutil.Require(t, e.SaveConfig(cfg))
	for i := range 112 {
		dir := "team"
		if i == 0 {
			dir = "another"
		}
		s := "review"
		if i == 1 {
			s = "fixed"
		}
		testutil.Put(t, root, fmt.Sprintf("jobs/%s/%03d.md", dir, i), fmt.Sprintf("---\ntype: job\nstatus: %s\nplanned_date: 2028-02-29\n---\n# Work %d", s, i))
	}
	testutil.Put(t, root, "jobs/new.md", "---\ntype: job\nstatus: custom\n---\n# Unmapped")
	testutil.Put(t, root, "jobs/draft.md", "---\ntype: job\n---\n# No label")
	request := func(uri, day string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://localhost"+uri, nil)
		r.Header.Set("X-ProjMO-Day", day)
		New(e).Handler("localhost").ServeHTTP(w, r)
		return w
	}
	get := func(uri string) string {
		t.Helper()
		w := request(uri, "2028-02-29")
		if w.Code != 200 {
			t.Fatalf("%s returned %d %s", uri, w.Code, w.Header().Get("Location"))
		}
		return w.Body.String()
	}
	for uri, count := range map[string]int{
		"/catalog/job/view/kanban":                                    113,
		"/catalog/job/category/all/view/kanban":                       114,
		"/catalog/job/category/tracked/view/kanban":                   113,
		"/catalog/job/category/tracked/search/No%20label/view/kanban": 1,
		"/catalog/job/view/kanban/folders/team":                       111,
		"/catalog/job/category/open/view/kanban/folders/team":         110,
		"/catalog/job/status/fixed/view/kanban":                       1,
		"/catalog/job/planned/today/view/kanban":                      112,
		"/all/planned/today/view/kanban":                              112,
		"/catalog/job/search/Work/view/kanban":                        112,
	} {
		body := get(uri)
		if !strings.Contains(body, `class="board workflow"`) {
			t.Errorf("%s did not default to Workflow", uri)
		}
		if got := strings.Count(body, `class="plan-card"`); got != count {
			t.Fatalf("%s: %d vs %d", uri, got, count)
		}
	}
	page := get("/catalog/job/view/kanban")
	if strings.Contains(page, ">No status<") || strings.Contains(page, ">No label<") {
		t.Fatal("implicit Kanban must filter untracked cards")
	}
	for _, s := range []string{"Tracked <b>113", "All <b>114", "custom", `data-bucket="unmapped"`, `href="/catalog/job/planned/today/view/kanban"`} {
		if !strings.Contains(page, s) {
			t.Fatal(s)
		}
	}
	if !strings.Contains(get("/catalog/job/view/status"), "<span>waiting</span><b>0") {
		t.Fatal("By status lost an empty configured column")
	}
	page = get("/catalog/job/category/all/view/kanban")
	if !strings.Contains(page, ">No status<") || !strings.Contains(page, `href="/catalog/job/category/all"`) {
		t.Fatal("explicit All must survive a view change")
	}
	page = get("/catalog/job/category/tracked/view/flat")
	if !strings.Contains(page, "/category/tracked/view/flat/page/2") || strings.Contains(page, ">No label<") {
		t.Fatal("tracked filter must precede pagination")
	}
	page = get("/all/planned/today")
	if strings.Contains(page, "Tracked <b>") {
		t.Fatal("uniform view should hide Tracked")
	}
	if strings.Count(page, `class="row item"`) != 25 || strings.Contains(page, `class="plan-card"`) {
		t.Fatal("expected the regular first page of List")
	}
	for _, s := range []string{`href="/all/planned/today/page/2"`, `href="/all/planned/today/view/kanban"`, `href="/all/category/open/planned/today"`, "Open <b>111", "Closed <b>1", "All <b>112"} {
		if !strings.Contains(page, s) {
			t.Fatal(s)
		}
	}
	page = get("/all/planned/today/page/5")
	if strings.Count(page, `class="row item"`) != 12 || !strings.Contains(page, `href="/all/planned/today/page/4"`) || !strings.Contains(page, `class="today-filter" href="/all"`) {
		t.Fatal("pagination or date toggle")
	}
	page = get("/catalog/job/category/closed/planned/today/folders/team")
	if strings.Count(page, `class="row item"`) != 1 || !strings.Contains(page, `href="/catalog/job/category/closed/planned/today/view/kanban/folders/team"`) {
		t.Fatal("filtered folder")
	}
	if w := request("/all/view/today", ""); w.Code != 302 || w.Header().Get("Location") != "/all/planned/today" {
		t.Fatal("legacy daily link", w.Code, w.Header())
	}
	if request("/all/planned/tomorrow", "").Code != 404 || request("/all/planned/today", "2027-02-29").Code != 404 {
		t.Fatal("invalid calendar filter")
	}
	if _, err := e.Search(engine.SearchArgs{PlannedDate: "2027-02-29"}); err == nil {
		t.Fatal("invalid date")
	}
	rows := testutil.Call(t, e, e.Search, engine.SearchArgs{PlannedDate: "2028-02-29", StatusCategory: "closed"})["results"].([]map[string]any)
	if len(rows) != 1 || rows[0]["planned_date"] != "2028-02-29" {
		t.Fatal(rows)
	}
}

func TestTrackedWithoutStatusGroups(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["memo"] = catalog.Definition{Root: "memos/"}
	testutil.Require(t, e.SaveConfig(cfg))
	for i, status := range []string{"status: unmapped", "status: ''", ""} {
		testutil.Put(t, root, fmt.Sprintf("memos/%d.md", i), "---\ntype: memo\n"+status+"\n---\n# Memo")
	}
	h := New(e).Handler("localhost")
	for _, tc := range []struct {
		path  string
		count int
	}{
		{"/catalog/memo/view/kanban", 1},
		{"/catalog/memo/category/all/view/kanban", 3},
		{"/catalog/memo/category/tracked", 1},
		{"/catalog/memo", 3},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+tc.path, nil))
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Tracked <b>1") || strings.Contains(body, "Open <b>") || strings.Count(body, `class="row item"`)+strings.Count(body, `class="plan-card"`) != tc.count {
			t.Errorf("unexpected mixed collection at %s", tc.path)
		}
	}
	if _, err := e.Search(engine.SearchArgs{StatusCategory: "tracked"}); err == nil {
		t.Error("reader filter leaked to agent search")
	}
}

func TestMixedBoardOrder(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	for _, key := range []string{"act", "risk"} {
		cfg.Types[key] = catalog.Definition{Root: key + "/", ID: &catalog.Number{Prefix: strings.ToUpper(key), Digits: 2}}
	}
	testutil.Require(t, e.SaveConfig(cfg))
	for path, id := range map[string]string{"act/a": "ACT-9", "act/b": "ACT-100", "risk/b": "RISK-20", "risk/a": "RISK-19", "act/c": "BAD-01", "act/d": "ACT-1x"} {
		kind, _, _ := strings.Cut(path, "/")
		testutil.Put(t, root, path+".md", "---\ntype: "+kind+"\nid: "+id+"\nstatus: review\nplanned_date: 2027-03-10\n---\n# "+path)
	}
	h := New(e).Handler("localhost")
	for _, tc := range []struct {
		route string
		ids   []string
	}{
		{"/all/view/kanban", []string{"ACT-100", "ACT-9", "RISK-20", "RISK-19", "BAD-01", "ACT-1x"}},
		{"/all/planned/today/view/kanban", []string{"ACT-100", "ACT-9", "RISK-20", "RISK-19", "BAD-01", "ACT-1x"}},
		{"/all/sort/path/view/kanban", []string{"ACT-9", "ACT-100", "BAD-01", "ACT-1x", "RISK-19", "RISK-20"}},
		{"/all/sort/id-asc/view/kanban", []string{"ACT-9", "ACT-100", "RISK-19", "RISK-20", "BAD-01", "ACT-1x"}},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "http://localhost"+tc.route, nil)
		req.Header.Set("X-ProjMO-Day", "2027-03-10")
		h.ServeHTTP(w, req)
		body := w.Body.String()
		for _, id := range tc.ids {
			var found bool
			_, body, found = strings.Cut(body, "<b>"+id+"</b>")
			if !found {
				t.Fatalf("%s: missing or out of order %s, status %d", tc.route, id, w.Code)
			}
		}
	}
}
