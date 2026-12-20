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
		"/catalog/job/view/kanban":                            114,
		"/catalog/job/view/kanban/folders/team":               111,
		"/catalog/job/category/open/view/kanban/folders/team": 110,
		"/catalog/job/status/fixed/view/kanban":               1,
		"/catalog/job/planned/today/view/kanban":              112,
		"/all/planned/today/view/kanban":                      112,
		"/catalog/job/search/Work/view/kanban":                112,
	} {
		if got := strings.Count(get(uri), `class="plan-card"`); got != count {
			t.Fatalf("%s: %d vs %d", uri, got, count)
		}
	}
	page := get("/catalog/job/view/kanban")
	for _, s := range []string{"No status", "custom", "<span>waiting</span><b>0", `href="/catalog/job/planned/today/view/kanban"`} {
		if !strings.Contains(page, s) {
			t.Fatal(s)
		}
	}
	page = get("/all/planned/today")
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
