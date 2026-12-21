package engine_test

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/engine"
	"projmo/internal/testutil"
	"projmo/internal/web"
)

func TestStatusCategories(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, testutil.Engine(t, root).SaveConfig(catalog.Initial())) // exercise legacy schema evolution and index repair
	testutil.Require(t, cli.Run([]string{"catalog", "add", "type", "task", "--root", root, "--root-dir", "tasks/", "--open-statuses", "draft,in-progress,deferred", "--closed-statuses", "resolved,cancelled"}))
	e := testutil.Engine(t, root)
	cfg := testutil.Call(t, e, e.Catalog, engine.CatalogArgs{})["catalog"].(catalog.Config)
	if cfg.Schema() != 3 || !bytes.HasPrefix(testutil.Get(t, root, catalog.ConfigFile), []byte("schema_version: 3\n")) {
		t.Fatal(cfg)
	}
	g := testutil.Call(t, e, e.Guide, catalog.GuideArgs{Type: "task", Title: "Delivery"})
	if !strings.Contains(g["template"].(string), "status: draft") {
		t.Fatal(g)
	}
	cfg.Types["risk"] = catalog.Definition{Root: "risks/", Statuses: catalog.StatusRules{Groups: map[string][]string{"open": {"investigating"}, "closed": {"deferred"}}}}
	cfg.Types["legacy"] = catalog.Definition{Path: "legacy/{slug}.md", Statuses: catalog.StatusRules{Flat: []string{"open", "closed"}}}
	testutil.Require(t, e.SaveConfig(cfg))
	const p = "tasks/team/wait.md"
	const body = "---\ntype: task\nstatus: deferred\n---\n# Alpha\n"
	testutil.Put(t, root, p, body)
	testutil.Put(t, root, "tasks/team/finish.md", strings.Replace(body, "deferred", "resolved", 1))
	testutil.Put(t, root, "legacy/old.md", "---\ntype: legacy\nstatus: open\n---\n# Alpha")
	testutil.Put(t, root, "risks/one.txt", "Alpha")
	testutil.Put(t, root, "risks/two.txt", "Alpha")
	testutil.Put(t, root, "inbox/other.txt", "Alpha")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "capture", Reason: "workflow", Changes: []engine.Change{
		{Path: p}, {Path: "tasks/team/finish.md"}, {Path: "legacy/old.md"},
		{Path: "risks/one.txt", Metadata: map[string]string{"status": "investigating"}},
		{Path: "risks/two.txt", Metadata: map[string]string{"status": "deferred"}},
		{Path: "inbox/other.txt", Metadata: map[string]string{"status": "deferred"}},
	}})
	testutil.Put(t, root, "tasks/unknown.md", strings.Replace(body, "deferred", "unknown", 1))
	if _, err := e.Report(engine.ReportArgs{Request: "bad", Reason: "invalid", Changes: []engine.Change{{Path: "tasks/unknown.md"}}}); err == nil {
		t.Fatal("invalid status accepted")
	}
	results := func(a engine.SearchArgs, n int) []map[string]any {
		t.Helper()
		rows := testutil.Call(t, e, e.Search, a)["results"].([]map[string]any)
		if len(rows) != n {
			t.Fatalf("%+v: %v", a, rows)
		}
		return rows
	}
	results(engine.SearchArgs{StatusCategory: "open"}, 2)
	results(engine.SearchArgs{StatusCategory: "closed"}, 2)
	results(engine.SearchArgs{Status: "deferred"}, 3)
	results(engine.SearchArgs{StatusCategory: "open", Status: "deferred", Type: "task", State: "accepted", Query: "Alpha"}, 1)
	results(engine.SearchArgs{StatusCategory: "closed", Status: "deferred", Type: "task"}, 0)
	for _, a := range []engine.SearchArgs{{Type: "legacy"}, {State: "unregistered"}, {Container: "inbox"}} {
		if results(a, 1)[0]["status_category"] != "" {
			t.Fatal("inferred unconfigured category")
		}
	}
	if _, err := e.Search(engine.SearchArgs{StatusCategory: "accepted"}); err == nil {
		t.Fatal("invalid category accepted")
	}
	index := e.Accepted[p].IndexPath()
	before, err := e.Root.Stat(index)
	testutil.Require(t, err)
	old := testutil.Get(t, root, index)
	d := cfg.Types["task"]
	d.Statuses = catalog.StatusRules{Groups: map[string][]string{"open": {"draft", "in-progress"}, "closed": {"resolved", "cancelled", "deferred"}}}
	testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "update", Kind: "type", Key: "task", Definition: &d})
	if results(engine.SearchArgs{Type: "task", Status: "deferred"}, 1)[0]["status_category"] != "closed" {
		t.Fatal("stale category")
	}
	results(engine.SearchArgs{StatusCategory: "open"}, 1)
	results(engine.SearchArgs{StatusCategory: "closed"}, 3)
	if testutil.Call(t, e, e.Read, engine.ReadArgs{Path: p})["status_category"] != "closed" || testutil.Call(t, e, e.Guide, catalog.GuideArgs{Path: p})["status_category"] != "closed" {
		t.Fatal("stale read")
	}
	after, err := e.Root.Stat(index)
	testutil.Require(t, err)
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || !bytes.Equal(old, testutil.Get(t, root, index)) || string(testutil.Get(t, root, p)) != body || len(e.Events) != 1 {
		t.Fatal("reclassification rewrote inventory")
	}
	testutil.Put(t, root, p, strings.Replace(body, "deferred", "draft", 1))
	testutil.Call(t, e, e.Check, false)
	results(engine.SearchArgs{State: "changed", StatusCategory: "open"}, 1)
}

func TestInvalidStatusGroups(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	testutil.Require(t, e.SaveConfig(catalog.Initial()))
	original := testutil.Get(t, root, catalog.ConfigFile)
	for _, groups := range []map[string][]string{
		{}, {"open": nil, "closed": {"done"}}, {"other": {"paused"}}, {"open": {"draft", "draft"}}, {"open": {"draft"}, "closed": {"draft"}}, {"closed": {"  "}},
	} {
		d := catalog.Definition{Root: "work", Statuses: catalog.StatusRules{Groups: groups}}
		if _, err := e.Run(false, func() (map[string]any, error) {
			return e.Catalog(engine.CatalogArgs{Action: "add", Kind: "type", Key: "item", Definition: &d})
		}); err == nil {
			t.Fatal(groups)
		}
	}
	if !bytes.Equal(original, testutil.Get(t, root, catalog.ConfigFile)) {
		t.Fatal("invalid config saved")
	}
	for _, flags := range [][]string{{"--statuses", "draft", "--open-statuses", "draft"}, {"--open-statuses", "draft", "--closed-statuses", "draft"}, {"--closed-statuses", "done,"}} {
		if _, err := cli.CatalogFlags(append([]string{"add", "type", "item", "--root-dir", "work"}, flags...)); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestCategoryNavigation(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["job"] = catalog.Definition{Root: "jobs/", ID: &catalog.Number{Prefix: "JOB", Digits: 2}, Statuses: catalog.StatusRules{Groups: map[string][]string{"open": {"deferred", "pending"}, "closed": {"done"}}}}
	testutil.Require(t, e.SaveConfig(cfg))
	for i := 1; i <= 29; i++ {
		status := "deferred"
		if i == 28 {
			status = "done"
		}
		if i == 29 {
			status = "pending"
		}
		testutil.Put(t, root, fmt.Sprintf("jobs/a/task-%d.md", i), fmt.Sprintf("---\ntype: job\nid: JOB-%02d\nstatus: %s\n---\n# Needle %d\n", i, status, i))
	}
	testutil.Put(t, root, "jobs/b/report.md", "---\ntype: job\nstatus: pending\n---\n# Different")
	testutil.Put(t, root, "inbox/file.md", "# Ungrouped")
	h := web.New(e).Handler("localhost")
	getPage := func(route, from string, code int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost"+route, nil)
		if from != "" {
			req.Header.Set("Referer", "http://localhost"+from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s got %d expected %d: %s", route, w.Code, code, w.Header().Get("Location"))
		}
		if code == 302 {
			return w.Header().Get("Location")
		}
		return w.Body.String()
	}
	check := func(body string, want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Fatalf("missing %s", s)
			}
		}
	}
	check(getPage("/", "", 200), "29 open", "30 files")
	check(getPage("/all", "", 200), "Open <b>29", "Closed <b>1", "All <b>31")
	check(getPage("/all/category/closed", "", 200), "Needle 28")
	const list = "/catalog/job/category/open/sort/id-asc"
	const second = list + "/page/2"
	first := getPage(list, "", 200)
	check(first, "Open <b>29", "Closed <b>1", "All <b>30", second, "data-category=\"open\"", "data-status=\"deferred\">deferred</span>")
	if strings.Count(first, "class=\"row item\"") != 25 || strings.Index(first, "Needle 1<") > strings.Index(first, "Needle 2<") {
		t.Fatal("pagination or sort")
	}
	check(getPage(second, "", 200), "Open <b>29", "Needle 29", list)
	if getPage("/refresh"+second, "", 302) != second {
		t.Fatal("refresh lost page")
	}
	check(getPage("/files/jobs/a/task-29.md", second, 200), second, "<dt data-ui>Status</dt><dd><span class=\"status\"", "data-status=\"pending\">pending</span>", "<dt data-ui>Category</dt><dd data-ui>open")
	check(getPage("/catalog/job/category/open/view/folders", "", 200), "28 files", "/catalog/job/category/open/folders/a")
	check(getPage("/catalog/job/category/open/folders/a", "", 200), "Open <b>28", "Closed <b>1", "All <b>29")
	filtered := "/catalog/job/category/open/status/deferred/search/Needle/folders/a"
	if got := getPage("/catalog/job/category/open/folders/a?status=deferred&q=Needle", "", 302); got != filtered {
		t.Fatal(got)
	}
	check(getPage(filtered, "", 200), "Open <b>27", "Closed <b>0", "All <b>27", "/catalog/job/category/open/folders/a", "/catalog/job/folders/a")
	getPage("/all/category/accepted", "", 404)
	getPage("/containers/inbox/category/open", "", 404)
	if strings.Contains(getPage("/containers/inbox", "", 200), "aria-label=\"Status category\"") {
		t.Fatal("ungrouped categories")
	}
}
