package engine_test

import (
	"errors"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/testutil"
	"projmo/internal/web"
)

func runCatalog(e *engine.Engine, a engine.CatalogArgs) (map[string]any, error) {
	return e.RunWithPlan(false, a.Plan, func() (map[string]any, error) { return e.Catalog(a) })
}

func applyCatalog(t *testing.T, e *engine.Engine, a engine.CatalogArgs) engine.CatalogArgs {
	t.Helper()
	preview, err := runCatalog(e, a)
	testutil.Require(t, err)
	a.Plan = preview["plan_id"].(string)
	a.Request = a.Action + "-" + a.Key
	a.Reason = "Review " + a.Key
	m, err := runCatalog(e, a)
	testutil.Require(t, err)
	replay, err := runCatalog(e, a)
	testutil.Require(t, err)
	if m["accepted"] != true || string(document.Encode(m)) != string(document.Encode(replay)) {
		t.Fatal(m, replay)
	}
	return a
}

func catalogFixture(t *testing.T) (*engine.Engine, string, engine.CatalogArgs) {
	t.Helper()
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["case"] = catalog.Definition{Path: "cases/{slug}.md", ID: &catalog.Number{Prefix: "CS", Digits: 2}, Statuses: catalog.StatusRules{Flat: []string{"open", "done"}}}
	cfg.Types["ticket"] = catalog.Definition{Path: "records/tickets/{slug}.md", ID: &catalog.Number{Prefix: "T", Digits: 3}, Statuses: catalog.StatusRules{Flat: []string{"draft", "open", "done"}}}
	testutil.Require(t, e.SaveConfig(cfg))
	for _, typ := range []string{"case", "ticket"} {
		r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: typ, Title: typ, Request: "reserve-" + typ})
		p := r["path"].(string)
		testutil.Put(t, root, p, r["template"].(string))
		testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "file-" + typ, Reason: typ, Changes: []engine.Change{{Path: p, Reservation: r["reservation"].(string)}}})
	}
	testutil.Put(t, root, "README.md", "# Overview\n[CS-01](cases/case.md) and [T-001](records/tickets/ticket.md)\n")
	testutil.Put(t, root, "cases/case.md", string(testutil.Get(t, root, "cases/case.md"))+"\n[Overview](../README.md#overview)\n")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "links", Reason: "links", Changes: []engine.Change{{Path: "README.md"}, {Path: "cases/case.md", Base: "v1"}}})
	return e, root, engine.CatalogArgs{Action: "migrate", Kind: "type", Key: "case", Target: "ticket", Mapping: map[string]string{"CS-01": "T-001", "T-001": "T-002"}}
}

func TestCatalogMergeAndHistory(t *testing.T) {
	e, root, a := catalogFixture(t)
	old := testutil.Get(t, root, "README.md")
	preview, err := runCatalog(e, a)
	testutil.Require(t, err)
	if preview["plan_id"] == "" || string(old) != string(testutil.Get(t, root, "README.md")) || len(e.Events) != 5 {
		t.Fatal("preview changed state")
	}
	applied := applyCatalog(t, e, a)
	if preview["plan_id"] != applied.Plan {
		t.Fatal("unstable preview")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	e = testutil.Engine(t, root)
	check := testutil.Call(t, e, e.Check, false)
	if len(check["findings"].([]engine.Finding))+len(check["index_findings"].([]engine.Finding)) != 0 {
		t.Fatal(check)
	}
	if _, ok := e.Config.Types["case"]; ok {
		t.Fatal("source catalog retained")
	}
	if _, err := e.Root.Stat("cases/case.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("old path remains")
	}
	if string(testutil.Get(t, root, "README.md")) != "# Overview\n[T-001](records/tickets/case.md) and [T-002](records/tickets/ticket.md)\n" {
		t.Fatal("cascading or incomplete rewrite")
	}
	for id, want := range map[string]string{"T-001": "case", "T-002": "ticket", "CS-01": "case"} {
		h := testutil.Call(t, e, e.History, engine.PathArgs{Path: id})["events"].([]map[string]any)
		if h[len(h)-1]["reason"] != want || h[0]["after"].([]document.Doc)[0].Path != "records/tickets/"+want+".md" {
			t.Fatal(id, h)
		}
		if want == "case" && len(h) != 3 || want == "ticket" && len(h) != 2 {
			t.Fatal("mixed histories", id, h)
		}
		d := testutil.Call(t, e, e.Read, engine.ReadArgs{Path: id})
		if d["path"] != "records/tickets/"+want+".md" {
			t.Fatal(id, d)
		}
	}
	if e.Accepted["records/tickets/case.md"].Status != "open" || e.Accepted["records/tickets/ticket.md"].Status != "draft" {
		t.Fatal("changed status")
	}
	h := web.New(e).Handler("localhost")
	for p, to := range map[string]string{"/docs/CS-01": "/docs/T-001", "/catalog/case/status/open": "/catalog/ticket/status/open", "/docs/T-001": "", "/docs/T-002": ""} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+p, nil))
		if to != "" && (w.Code != 302 || w.Header().Get("Location") != to) || to == "" && w.Code != 200 {
			t.Errorf("%s => %d %s", p, w.Code, w.Header().Get("Location"))
		}
	}
	if id := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "ticket", Title: "next", Request: "next"})["id"]; id != "T-003" {
		t.Fatal(id)
	}
}

func TestCatalogMigrationGuards(t *testing.T) {
	e, root, a := catalogFixture(t)
	for _, bad := range []map[string]string{
		nil, {"CS-01": "T-001"}, {"CS-01": "T-002", "T-001": "T-002"}, {"CS-01": "T-3"}, {"CS-01": "T-003", "CS-02": "T-004"},
	} {
		b := a
		b.Mapping = bad
		if _, err := runCatalog(e, b); err == nil {
			t.Fatal("accepted invalid mapping", bad)
		}
	}
	if _, err := runCatalog(e, engine.CatalogArgs{Action: "delete", Kind: "type", Key: "case"}); err == nil {
		t.Fatal("deleted populated type")
	}
	preview, err := runCatalog(e, a)
	testutil.Require(t, err)
	a.Request, a.Plan, a.Reason = "apply", preview["plan_id"].(string), "move"
	testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "ticket", Title: "pending", Request: "reserve-next"})
	if _, err := runCatalog(e, a); err == nil {
		t.Fatal("replayed stale plan")
	}
	a.Plan = ""
	if _, err := runCatalog(e, a); err == nil {
		t.Fatal("reused outstanding reservation")
	}
	a.Mapping["T-001"] = "T-003"
	testutil.Put(t, root, "README.md", "# Unreported edit")
	if _, err := runCatalog(e, a); err == nil {
		t.Fatal("would overwrite edit")
	}
	if _, err := e.Root.Stat(engine.PendingCatalog); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("invalid request left journal")
	}
}

func TestCatalogResume(t *testing.T) {
	e, root, a := catalogFixture(t)
	preview, err := runCatalog(e, a)
	testutil.Require(t, err)
	plan, err := e.PlanCatalog(a)
	testutil.Require(t, err)
	plan.Intent = document.Hash(document.Encode(a))
	a.Plan, a.Request, a.Reason = preview["plan_id"].(string), "move", "move"
	testutil.Require(t, e.Write(engine.PendingCatalog, document.Encode(engine.CatalogJournal{Digest: document.Hash(document.Encode(a)), Plan: document.Encode(plan)})))
	// Interrupt after writing the new path and removing the old source.
	dest := "records/tickets/case.md"
	testutil.Put(t, root, dest, plan.Writes[dest])
	testutil.Require(t, e.Root.Remove("cases/case.md"))
	other := testutil.Engine(t, root)
	if _, err := runCatalog(other, engine.CatalogArgs{Action: "list"}); err == nil {
		t.Fatal("served partial migration")
	}
	wrong := a
	wrong.Reason = "changed"
	if _, err := runCatalog(other, wrong); err == nil {
		t.Fatal("accepted changed retry")
	}
	testutil.Put(t, root, dest, "intervening edit")
	if _, err := runCatalog(other, a); err == nil {
		t.Fatal("overwrote intervening edit")
	}
	testutil.Put(t, root, dest, plan.Writes[dest])
	_, err = runCatalog(other, a)
	testutil.Require(t, err)
	// Recreate a crash just after the commit but before index publication.
	testutil.Require(t, e.Write(engine.PendingCatalog, document.Encode(engine.CatalogJournal{Digest: document.Hash(document.Encode(a)), Plan: document.Encode(plan)})))
	testutil.Require(t, e.Root.Remove(other.Accepted[dest].IndexPath()))
	again := testutil.Engine(t, root)
	_, err = runCatalog(again, a)
	testutil.Require(t, err)
	if len(again.Events) != 6 || again.State(dest) != "accepted" {
		t.Fatal("bad replay")
	}
	if _, err := again.Root.Stat(again.Accepted[dest].IndexPath()); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogRenameAndDelete(t *testing.T) {
	e, root, _ := catalogFixture(t)
	applyCatalog(t, e, engine.CatalogArgs{Action: "rename", Kind: "type", Key: "case", Target: "review"})
	if d := e.Accepted["cases/case.md"]; d.Type != "review" || d.ID != "CS-01" || !strings.Contains(string(testutil.Get(t, root, d.Path)), "type: review") {
		t.Fatal(d)
	}
	testutil.Put(t, root, "inbox/a.md", "# A")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "note", Reason: "note", Changes: []engine.Change{{Path: "inbox/a.md"}}})
	applyCatalog(t, e, engine.CatalogArgs{Action: "rename", Kind: "fallback", Key: "inbox", Target: "incoming"})
	if e.Accepted["inbox/a.md"].Container != "incoming" {
		t.Fatal("lost container")
	}
	testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "add", Kind: "fallback", Key: "temp", Definition: &catalog.Definition{Path: "temporary/{slug}.md"}})
	applyCatalog(t, e, engine.CatalogArgs{Action: "delete", Kind: "fallback", Key: "temp"})
	if _, ok := e.Config.Fallbacks["temp"]; ok {
		t.Fatal("empty catalog still present")
	}
}

func TestCatalogMergeRegisters(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["old"] = catalog.Definition{Path: "old/{slug}.md", ID: &catalog.Number{Prefix: "OLD", Digits: 2}, Register: &catalog.Register{Path: "old/README.md", Section: "old"}}
	testutil.Require(t, e.SaveConfig(cfg))
	r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "old", Title: "Entry", Request: "start"})
	testutil.Put(t, root, "old/entry.md", r["template"].(string)+"[Log](../evidence/OLD-01.txt)\n")
	testutil.Put(t, root, "evidence/OLD-01.txt", "Source evidence")
	testutil.Put(t, root, "old/README.md", "Retain this.\n<!-- projmo:begin old -->\n<!-- projmo:end old -->\n")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "save", Reason: "entry", Changes: []engine.Change{{Path: "old/entry.md", Reservation: r["reservation"].(string)}, {Path: "old/README.md"}, {Path: "evidence/OLD-01.txt"}}})
	testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "add", Kind: "type", Key: "new", Definition: &catalog.Definition{Path: "notes/new/{slug}.md", ID: &catalog.Number{Prefix: "NEW", Digits: 2}, Register: &catalog.Register{Path: "notes/new/README.md", Section: "new"}}})
	applyCatalog(t, e, engine.CatalogArgs{Action: "migrate", Kind: "type", Key: "old", Target: "new", Mapping: map[string]string{"OLD-01": "NEW-01"}})
	if s := string(testutil.Get(t, root, "old/README.md")); !strings.Contains(s, "Retain this.") || strings.Contains(s, "entry.md") {
		t.Fatal(s)
	}
	if s := string(testutil.Get(t, root, "notes/new/README.md")); !strings.Contains(s, "NEW-01") || !strings.Contains(s, "entry.md") {
		t.Fatal(s)
	}
	if s := string(testutil.Get(t, root, "notes/new/entry.md")); !strings.Contains(s, "../../evidence/OLD-01.txt") {
		t.Fatal(s)
	}
	if f := e.Findings(); len(f) > 0 {
		t.Fatal(f)
	}
}
