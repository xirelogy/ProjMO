package engine_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/storage"
	"projmo/internal/testutil"
	"projmo/internal/web"
)

func TestRecursiveImport(t *testing.T) {
	root := testutil.Fixture(t)
	png, err := base64.StdEncoding.DecodeString(testutil.PreviewPNG)
	testutil.Require(t, err)
	files := map[string]string{
		"runs/a/note.md":    "# Summary\n[Other](../b/note.md)",
		"runs/b/note.md":    "# Results\n![Graph](chart.png)",
		"runs/b/chart.png":  string(png),
		"runs/a/input.json": "{\n  invalid: quartz\n}",
		"runs/a/test.log":   "quartz\n",
		"runs/b/page.html":  "<p>quartz</p>",
		"runs/b/LICENSE":    "quartz",
		"runs/b/paper.pdf":  "%PDF-quartz",
	}
	for p, b := range files {
		testutil.Put(t, root, p, b)
	}
	e := testutil.Engine(t, root)
	s := testutil.Call(t, e, e.ImportPMO, engine.ImportArgs{Action: "start"})
	cfg := catalog.Config{Types: map[string]catalog.Definition{}, Fallbacks: map[string]catalog.Definition{"evidence": {Root: "runs/", Template: "{slug}"}}}
	a := engine.ReportArgs{Request: "review", Import: s["import_id"].(string), Task: "catalog", Reason: "group runs", Result: &engine.ImportResult{Catalog: &cfg, Reasons: map[string]string{"evidence": "One verification snapshot"}}}
	r := testutil.Call(t, e, e.Report, a)
	sample := r["entries"].(map[string]*engine.CatalogSample)["evidence"]
	if r["state"] != "review_catalog" || sample.Count != len(files) || len(sample.Examples) != 3 || sample.Reason != "One verification snapshot" || len(r["exceptions"].([]engine.Finding)) != 0 || e.Managed || len(e.Events) != 0 {
		t.Fatal(r)
	}
	if _, err := e.Root.Stat(catalog.ConfigFile); !os.IsNotExist(err) {
		t.Fatal("premature catalog")
	}
	a.Result.Review = r["review_id"].(string)
	a.Request = "approve"
	testutil.Put(t, root, "runs/b/LICENSE", "modified")
	if _, err := e.Report(a); err == nil || e.Managed {
		t.Fatal("accepted stale review")
	}
	testutil.Put(t, root, "runs/b/LICENSE", files["runs/b/LICENSE"])
	task := testutil.Call(t, e, e.Report, a)["next_task"].(engine.Task)
	changes := []engine.Change{}
	for p := range files {
		c := engine.Change{Path: p}
		if p == "runs/a/test.log" {
			c.Metadata = map[string]string{"title": "Execution", "status": "pass"}
		}
		changes = append(changes, c)
	}
	result := testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "adopt", Reason: "preserve original names", Import: a.Import, Task: task.ID, Changes: changes})
	if result["state"] != "complete" || len(e.Config.Types) != 0 || len(e.Events) != 2 {
		t.Fatal(result)
	}
	for p, b := range files {
		if string(testutil.Get(t, root, p)) != b || e.Accepted[p].Container != "evidence" {
			t.Fatal(p)
		}
	}
	search := engine.SearchArgs{Query: "quartz", Container: "evidence"}
	if len(testutil.Call(t, e, e.Search, search)["results"].([]map[string]any)) != 4 {
		t.Fatal("unexpected full text results")
	}
	p := "runs/a/test.log"
	testutil.Put(t, root, p, "edited quartz")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "edit", Reason: "rerun", Changes: []engine.Change{{Path: p, Base: "v1"}}})
	dest := "runs/b/test.log"
	testutil.Require(t, e.Root.Rename(p, dest))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "move", Reason: "correct run", Changes: []engine.Change{{Path: dest, OldPath: p, Base: "v2"}}})
	d := e.Accepted[dest]
	if d.Status != "pass" || d.Title != "Execution" || d.Version != "v3" || len(testutil.Call(t, e, e.History, engine.PathArgs{Path: dest})["events"].([]map[string]any)) != 3 {
		t.Fatal(d)
	}
	before := document.Encode(testutil.Call(t, e, e.Search, search))
	history := document.Encode(e.Events)
	if !e.Portable || e.Memory {
		t.Fatal("new import should use local storage")
	}
	testutil.Require(t, e.Root.Rename(storage.LiveDir, ".offline"))
	rebuilt := testutil.Engine(t, root)
	if !bytes.Equal(before, document.Encode(testutil.Call(t, rebuilt, rebuilt.Search, search))) || !bytes.Equal(history, document.Encode(rebuilt.Events)) || rebuilt.Memory {
		t.Fatal("cold start changed search or history")
	}
	if _, err := rebuilt.Root.Stat(storage.IndexRoot); !os.IsNotExist(err) {
		t.Fatal("generated legacy indexes")
	}
}

func TestRootPlacement(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["log"] = catalog.Definition{Root: "inbox/runs/", Template: "{slug}.log", Required: []string{"type", "status"}, Statuses: catalog.StatusRules{Flat: []string{"pass"}}}
	cfg.Fallbacks["plain"] = catalog.Definition{Root: "inbox/runs"}
	testutil.Require(t, e.SaveConfig(cfg))
	p := "inbox/runs/a/test.log"
	testutil.Put(t, root, p, "original")
	if _, err := e.Guide(catalog.GuideArgs{Path: p}); err == nil {
		t.Fatal("ambiguous")
	}
	a := engine.ReportArgs{Request: "log", Reason: "accept", Changes: []engine.Change{{Path: p}}}
	if _, err := e.Report(a); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
	a.Changes[0].Type = "log"
	if _, err := e.Report(a); err == nil {
		t.Fatal("missing status")
	}
	a.Changes[0].Metadata = map[string]string{"status": "pass"}
	testutil.Call(t, e, e.Report, a)
	testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "add", Kind: "fallback", Key: "deep", Definition: &catalog.Definition{Root: "inbox/runs/b"}})
	dest := "inbox/runs/b/anything"
	testutil.Put(t, root, dest, "second")
	testutil.Require(t, e.Root.Remove(p))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "move", Reason: "test", Changes: []engine.Change{{OldPath: p, Path: dest, Base: "v1"}}})
	if e.Accepted[dest].Type != "log" || testutil.Call(t, e, e.Guide, catalog.GuideArgs{Path: dest})["record"].(document.Doc).Status != "pass" {
		t.Fatal(e.Accepted)
	}
	if v := testutil.Call(t, e, e.Guide, catalog.GuideArgs{Path: dest + "2"}); v["container"] != "deep" {
		t.Fatal(v)
	}
	if v := testutil.Call(t, e, e.Guide, catalog.GuideArgs{Type: "log", Title: "Test two", Subfolder: "a/b"}); v["path"] != "inbox/runs/a/b/test-two.log" || v["template"] != "" {
		t.Fatal(v)
	}
	testutil.Require(t, os.Symlink(t.TempDir(), filepath.Join(root, "inbox/runs/link")))
	for _, s := range []string{"/abs", "../escape", "a/../../b", "link", "a/.hidden", "a//b", "a\\b"} {
		if _, err := e.Guide(catalog.GuideArgs{Type: "log", Subfolder: s}); err == nil {
			t.Fatal(s)
		}
	}
	if _, err := e.Guide(catalog.GuideArgs{Path: "inbox/runs/link"}); err == nil {
		t.Fatal("link")
	}
	no := false
	flat := catalog.Definition{Root: "notes", Recursive: &no}
	if !flat.Accepts("notes/foo") || flat.Accepts("notes/a/foo") {
		t.Fatal(flat)
	}
	legacy := catalog.Definition{Path: "notes/{slug}.md"}
	if legacy.Accepts("notes/a/foo.md") || legacy.Accepts("notes/foo") || !legacy.Accepts("notes/foo.md") {
		t.Fatal(legacy)
	}
}

func TestConsolidateSnapshot(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["task"] = catalog.Definition{Path: "work/{slug}.md", ID: &catalog.Number{Prefix: "JOB", Digits: 2}}
	keys := []string{"alpha", "beta", "gamma", "delta"}
	for _, k := range keys {
		cfg.Fallbacks[k] = catalog.Definition{Path: "snapshot/" + k + "/{slug}.md"}
	}
	testutil.Require(t, e.SaveConfig(cfg))
	id := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "task", Title: "Launch", Request: "first"})
	testutil.Put(t, root, "work/launch.md", id["template"].(string))
	changes := []engine.Change{{Path: "work/launch.md", Reservation: id["reservation"].(string)}}
	for _, k := range keys {
		for i := range 11 {
			p := fmt.Sprintf("snapshot/%s/report-%d.md", k, i)
			testutil.Put(t, root, p, "# Snapshot\n[Related](../beta/report-1.md)")
			changes = append(changes, engine.Change{Path: p, Container: k})
		}
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "file", Reason: "capture", Changes: changes})
	testutil.Put(t, root, "work/launch.md", id["template"].(string)+"draft")
	testutil.Put(t, root, "snapshot/extra.log", "unreported")
	snapshot := func() string {
		m := map[string]any{}
		testutil.Require(t, fs.WalkDir(e.Root.FS(), ".", func(p string, f fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if f.IsDir() {
				return nil
			}
			info, err := f.Info()
			if err != nil {
				return err
			}
			m[p] = []any{document.Hash(testutil.Get(t, root, p)), info.ModTime().UnixNano()}
			return nil
		}))
		return string(document.Encode(m))
	}
	a, err := cli.CatalogFlags([]string{"consolidate", "fallback", "evidence", "--sources", strings.Join(keys, ","), "--root-dir", "snapshot/"})
	testutil.Require(t, err)
	before := snapshot()
	plan, err := runCatalog(e, a)
	testutil.Require(t, err)
	if snapshot() != before || len(plan["affected"].([]string)) != 44 || len(plan["moves"].(map[string]string)) != 0 {
		t.Fatal("preview changed files or scope")
	}
	p := "snapshot/alpha/report-0.md"
	original := testutil.Get(t, root, p)
	testutil.Put(t, root, p, "dirty")
	conflict, err := runCatalog(e, a)
	testutil.Require(t, err)
	if len(conflict["conflicts"].([]engine.Finding)) != 1 {
		t.Fatal(conflict)
	}
	stale := a
	stale.Plan, stale.Request, stale.Reason = plan["plan_id"].(string), "stale", "bad"
	if _, err := runCatalog(e, stale); err == nil {
		t.Fatal("accepted conflict")
	}
	testutil.Put(t, root, p, string(original))
	stamp, err := e.Root.Stat(p)
	testutil.Require(t, err)
	applyCatalog(t, e, a)
	info, err := e.Root.Stat(p)
	testutil.Require(t, err)
	if !info.ModTime().Equal(stamp.ModTime()) || e.Accepted[p].Version != "v2" || len(e.Config.Fallbacks) != 2 || len(testutil.Call(t, e, e.Search, engine.SearchArgs{Container: "evidence", Limit: 100})["results"].([]map[string]any)) != 44 {
		t.Fatal("consolidation lost inventory")
	}
	if e.State("work/launch.md") != "changed" || e.Accepted["work/launch.md"].Version != "v1" || e.State("snapshot/extra.log") != "unregistered" {
		t.Fatal("unrelated change")
	}
	if len(testutil.Call(t, e, e.History, engine.PathArgs{Path: p})["events"].([]map[string]any)) != 2 || len(testutil.Call(t, e, e.Related, engine.PathArgs{Path: "snapshot/beta/report-1.md"})["backlinks"].([]map[string]any)) != 44 {
		t.Fatal("history or references")
	}
	if next := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "task", Title: "Next", Request: "next"}); next["id"] != "JOB-02" {
		t.Fatal(next)
	}
	w := httptest.NewRecorder()
	web.New(e).Handler("localhost").ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/containers/alpha", nil))
	if w.Header().Get("Location") != "/containers/evidence" {
		t.Fatal(w.Code)
	}
	if len(testutil.Call(t, e, e.Check, false)["index_findings"].([]engine.Finding)) != 0 {
		t.Fatal("index drift")
	}
}

func TestFolderPagesAndFileRoutes(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	testutil.Require(t, e.SaveConfig(catalog.Initial()))
	changes := []engine.Change{}
	for i := range 27 {
		p := fmt.Sprintf("inbox/page/two/%02d.txt", i)
		testutil.Put(t, root, p, "<img src=x>needle")
		changes = append(changes, engine.Change{Path: p, Metadata: map[string]string{"status": "open"}})
	}
	for p, body := range map[string]string{"inbox/page/other.txt": "needle", "inbox/report.html": "<meta http-equiv=refresh><script>alert(1)</script><p onclick=x>safe</p><img src=/all>", "inbox/bad.png": "<script>x</script>", "inbox/unknown.bin": "\x00data", "inbox/large.log": strings.Repeat("x", document.MaxSourceBytes+1), "inbox/invalid.txt": "\xff"} {
		testutil.Put(t, root, p, body)
		changes = append(changes, engine.Change{Path: p})
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "accept", Reason: "snapshot", Changes: changes})
	h := web.New(e).Handler("localhost")
	getPage := func(route string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+route, nil))
		if w.Code != status {
			t.Fatalf("%s got %d (%s)", route, w.Code, w.Header().Get("Location"))
		}
		return w
	}
	prefix := "/containers/inbox/status/open/search/needle"
	first := prefix + "/folders/page/two"
	second := prefix + "/page/2/folders/page/two"
	if b := getPage(first, 200).Body.String(); strings.Count(b, "class=\"row item\"") != 25 || !strings.Contains(b, second) || !strings.Contains(b, "&lt;img src=x&gt;") {
		t.Fatal("folder results")
	}
	if strings.Count(getPage(second, 200).Body.String(), "class=\"row item\"") != 2 || getPage("/refresh"+second, 302).Header().Get("Location") != second {
		t.Fatal("folder pagination")
	}
	if b := getPage("/containers/inbox/folders/page", 200).Body.String(); !strings.Contains(b, "27 files") || !strings.Contains(b, "other.txt") {
		t.Fatal("child counts")
	}
	w := getPage("/rendered/inbox/report.html", 200)
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || !strings.Contains(w.Body.String(), "<p>safe</p>") || strings.Contains(w.Body.String(), "script") || strings.Contains(w.Body.String(), "onclick") {
		t.Fatal(w.Body.String())
	}
	for _, p := range []string{"large.log", "invalid.txt", "unknown.bin"} {
		if !strings.Contains(getPage("/files/inbox/"+p, 200).Body.String(), "No inline preview") {
			t.Fatal(p)
		}
	}
	if w := getPage("/downloads/inbox/unknown.bin", 200); w.Body.String() != "\x00data" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal(w.Header())
	}
	testutil.Require(t, os.Symlink(t.TempDir(), filepath.Join(root, "inbox/escape")))
	for _, p := range []string{"/images/inbox/bad.png", "/rendered/inbox/other.txt", "/downloads/.projmo/project.yaml", "/downloads/inbox/escape/private", "/containers/inbox/folders/../page", "/downloads/inbox/../report.html", "/all/view/flat"} {
		getPage(p, 404)
	}
}

func TestRootMigrationWithAttachments(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["ticket"] = catalog.Definition{Root: "work/active", ID: &catalog.Number{Prefix: "T", Digits: 2}, Statuses: catalog.StatusRules{Flat: []string{"new"}}, Register: &catalog.Register{Path: "work/active/README.md", Section: "tickets"}}
	cfg.Types["case"] = catalog.Definition{Root: "work", ID: &catalog.Number{Prefix: "C", Digits: 2}, Statuses: catalog.StatusRules{Flat: []string{"new"}}}
	testutil.Require(t, e.SaveConfig(cfg))
	r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "ticket", Request: "reserve", Title: "Fix", Subfolder: "west"})
	p := r["path"].(string)
	testutil.Put(t, root, p, r["template"].(string))
	log := "work/active/west/report.log"
	testutil.Put(t, root, log, "unchanged")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "record", Reason: "test", Changes: []engine.Change{{Path: p, Reservation: r["reservation"].(string)}, {Path: log, AttachmentTo: "T-01", Metadata: map[string]string{"title": "Proof"}}}})
	if strings.Contains(string(testutil.Get(t, root, "work/active/README.md")), "Proof") {
		t.Fatal("attachment in register")
	}
	applyCatalog(t, e, engine.CatalogArgs{Action: "migrate", Kind: "type", Key: "ticket", Target: "case", Mapping: map[string]string{"T-01": "C-01"}})
	d := e.Accepted[log]
	if d.Type != "case" || d.AttachmentTo != "C-01" || d.Version != "v2" || d.Title != "Proof" || e.Accepted[p].ID != "C-01" || e.State(log) != "accepted" {
		t.Fatal(d)
	}
	applyCatalog(t, e, engine.CatalogArgs{Action: "rename", Kind: "type", Key: "case", Target: "incident"})
	if d := e.Accepted[log]; d.Type != "incident" || d.AttachmentTo != "C-01" || d.Version != "v3" {
		t.Fatal(d)
	}
}
