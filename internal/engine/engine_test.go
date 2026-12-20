package engine_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/engine"
	"projmo/internal/testutil"
)

func TestFallbackReclassificationAndRecovery(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, testutil.Engine(t, root).SaveConfig(catalog.Initial())) // exercise legacy schema evolution and index repair
	testutil.Require(t, cli.Run([]string{"catalog", "add", "type", "risk", "--path", "risks/{slug}.md", "--prefix", "RSK", "--root", root}))
	e := testutil.Engine(t, root)
	title := "Delays"
	target := testutil.Call(t, e, e.Guide, catalog.GuideArgs{Title: title})
	p := target["path"].(string)
	if p != "inbox/delays.md" {
		t.Fatal(p)
	}
	testutil.Put(t, root, p, "# Delays\n")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "1", Reason: "capture", Changes: []engine.Change{{Path: p}}})
	old := e.Accepted[p].IndexPath()
	r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "risk", Title: title, Request: "r"})
	if r["id"] != "RSK-001" {
		t.Fatal(r)
	}
	q := r["path"].(string)
	testutil.Put(t, root, q, r["template"].(string)+"## Review — planned\nSupplier delays\n")
	testutil.Require(t, os.Remove(filepath.Join(root, p)))
	a := engine.ReportArgs{Request: "2", Reason: "reclassify", Changes: []engine.Change{{Path: q, OldPath: p, Reservation: r["reservation"].(string)}}}
	testutil.Call(t, e, e.Report, a)
	testutil.Call(t, e, e.Report, a)
	if len(e.Events) != 3 {
		t.Fatal("duplicate events")
	}
	if _, err := os.Stat(filepath.Join(root, old)); !os.IsNotExist(err) {
		t.Fatal("old index still exists")
	}
	if len(testutil.Call(t, e, e.History, engine.PathArgs{Path: "RSK-001"})["events"].([]map[string]any)) != 2 {
		t.Fatal("history lost")
	}
	if !strings.Contains(testutil.Call(t, e, e.Read, engine.ReadArgs{Path: q, Section: "review--planned"})["text"].(string), "Supplier") {
		t.Fatal("heading")
	}
	idx := e.Accepted[q].IndexPath()
	data := testutil.Get(t, root, idx)
	testutil.Require(t, os.Remove(filepath.Join(root, idx)))
	testutil.Put(t, root, "other.md", "# New file")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	other := testutil.Engine(t, root)
	testutil.Call(t, other, other.Check, true)
	if !bytes.Equal(data, testutil.Get(t, root, idx)) || other.State("other.md") != "unregistered" {
		t.Fatal("reconciliation")
	}
	f, err := other.Root.Stat(idx)
	testutil.Require(t, err)
	testutil.Call(t, other, other.Check, true)
	f2, err := other.Root.Stat(idx)
	testutil.Require(t, err)
	if !os.SameFile(f, f2) || !f.ModTime().Equal(f2.ModTime()) {
		t.Fatal("unchanged sync rewrote index")
	}
	if testutil.Call(t, other, other.Reserve, engine.ReserveArgs{Type: "risk", Title: title, Request: "r"})["id"] != r["id"] {
		t.Fatal("lost reservation")
	}
	testutil.Require(t, os.Remove(filepath.Join(root, q)))
	_, err = other.Run(true, func() (map[string]any, error) { return other.Check(false) })
	testutil.Require(t, err)
	if other.State(q) != "missing" {
		t.Fatal("lost record")
	}
}

func TestImportResumeOutsideEvidence(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Put(t, root, "old/notes.md", "# ASK-07\n[Report](../../var/result.txt)")
	e := testutil.Engine(t, root)
	testutil.Call(t, e, e.ImportPMO, engine.ImportArgs{Action: "preview"})
	if _, err := e.Root.Stat(".projmo"); !os.IsNotExist(err) {
		t.Fatal("preview wrote project")
	}
	m := testutil.Call(t, e, e.ImportPMO, engine.ImportArgs{Action: "start"})
	id := m["import_id"].(string)
	cfg := catalog.Initial()
	cfg.Types["request"] = catalog.Definition{Path: "requests/{slug}.md", ID: &catalog.Number{Prefix: "ASK", Digits: 2}}
	proposal := engine.ReportArgs{Request: "config", Reason: "track requests", Import: id, Task: "catalog", Result: &engine.ImportResult{Catalog: &cfg}}
	proposal.Result.Review = testutil.Call(t, e, e.Report, proposal)["review_id"].(string)
	m = testutil.Call(t, e, e.Report, proposal)
	next := m["next_task"].(engine.Task)
	if next.Kind != "review_artifacts" {
		t.Fatal(next)
	}
	other := testutil.Engine(t, root)
	if testutil.Call(t, other, other.ImportPMO, engine.ImportArgs{Action: "resume"})["next_task"].(engine.Task).ID != next.ID {
		t.Fatal("resume changed task")
	}
	testutil.Put(t, root, "evidence/result.txt", "summary")
	testutil.Put(t, root, "requests/notes.md", "---\ntype: request\nid: ASK-07\n---\n# ASK-07\n[Report](../evidence/result.txt)\n")
	testutil.Require(t, os.Remove(filepath.Join(root, next.Path)))
	m = testutil.Call(t, other, other.Report, engine.ReportArgs{Request: "migration", Reason: "internalized", Import: id, Task: next.ID, Changes: []engine.Change{{OldPath: next.Path, Path: "requests/notes.md"}, {Path: "evidence/result.txt"}}})
	if m["state"] != "complete" {
		t.Fatal(m)
	}
	if testutil.Call(t, other, other.Reserve, engine.ReserveArgs{Type: "request", Title: "More", Request: "reserve"})["id"] != "ASK-08" {
		t.Fatal("bad sequence")
	}
	if len(testutil.Call(t, other, other.Related, engine.PathArgs{Path: "evidence/result.txt"})["backlinks"].([]map[string]any)) != 1 {
		t.Fatal("backlink")
	}
}

func TestCorrectAllocation(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["case"] = catalog.Definition{Path: "cases/{slug}.md", ID: &catalog.Number{Prefix: "CS", Digits: 2}}
	cfg.Types["note"] = catalog.Definition{Path: "notes/{slug}.md"}
	testutil.Require(t, e.SaveConfig(cfg))
	// Replay a reservation from a writer that counted a stray mention.
	testutil.Put(t, root, "notes/example.md", "---\ntype: note\n---\n# Example\nOther project CS-02")
	first := legacyAllocation(t, e, "case", "CS-03", "cases/one.md")
	p := first["path"].(string)
	testutil.Put(t, root, p, first["template"].(string))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "file", Reason: "Review legacy material", Changes: []engine.Change{
		{Path: p, Reservation: first["reservation"].(string)}, {Path: "notes/example.md"},
	}})
	oldIndex := e.Accepted[p].IndexPath()
	request := engine.ReserveArgs{Type: "case", Title: "One", Request: "fix", Corrects: "CS-03"}
	replacement := testutil.Call(t, e, e.Reserve, request)
	if replacement["id"] != "CS-01" || replacement["path"] != p || replacement["base_version"] != "v1" {
		t.Fatal(replacement)
	}
	testutil.Put(t, root, p, strings.ReplaceAll(first["template"].(string), "CS-03", "CS-01"))
	change := engine.Change{Path: p, Base: "v1", Reservation: replacement["reservation"].(string)}
	for _, invalid := range []engine.Change{
		{Path: p, Reservation: change.Reservation},
		{Path: p, Base: "v1", Reservation: first["reservation"].(string)},
		{Path: p, Base: "v1"},
	} {
		_, err := e.Run(false, func() (map[string]any, error) {
			return e.Report(engine.ReportArgs{Request: "bad", Reason: "invalid", Changes: []engine.Change{invalid}})
		})
		if err == nil {
			t.Fatal("accepted unverified correction", invalid)
		}
	}
	save := engine.ReportArgs{Request: "save", Reason: "Correct sequence", Changes: []engine.Change{change}}
	testutil.Call(t, e, e.Report, save)
	if _, err := e.Root.Stat(oldIndex); !os.IsNotExist(err) {
		t.Fatal("obsolete index retained")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	other := testutil.Engine(t, root)
	testutil.Call(t, other, other.Report, save)
	if other.Accepted[p].Version != "v2" || len(testutil.Call(t, other, other.History, engine.PathArgs{Path: "CS-01"})["events"].([]map[string]any)) != 2 {
		t.Fatal("correction lost history")
	}
	if testutil.Call(t, other, other.Reserve, request)["reservation"] != change.Reservation {
		t.Fatal("retry did not return original reservation")
	}
	for _, want := range []string{"CS-02", "CS-04"} {
		if got := testutil.Call(t, other, other.Reserve, engine.ReserveArgs{Type: "case", Title: want, Request: want})["id"]; got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}

func TestConcurrentReservations(t *testing.T) {
	root := testutil.Fixture(t)
	a, b := testutil.Engine(t, root), testutil.Engine(t, root)
	def := catalog.Definition{Path: "bugs/{slug}.md", ID: &catalog.Number{Prefix: "BUG", Digits: 2}}
	testutil.Call(t, a, a.Catalog, engine.CatalogArgs{Action: "add", Kind: "type", Key: "bug", Definition: &def})
	// Preserve the width rollover test with a real historical allocation.
	legacyAllocation(t, a, "bug", "BUG-99", "bugs/old.md")
	testutil.Put(t, root, "README.md", "# Index\nExternal example BUG-999")
	results := make(chan string, 8)
	for i := range 8 {
		go func(i int) {
			e := []*engine.Engine{a, b}[i%2]
			m, err := e.Run(false, func() (map[string]any, error) {
				return e.Reserve(engine.ReserveArgs{Type: "bug", Title: "Example", Request: fmt.Sprint(i)})
			})
			if err != nil {
				results <- err.Error()
			} else {
				results <- m["id"].(string)
			}
		}(i)
	}
	got := map[string]bool{}
	for range 8 {
		got[<-results] = true
	}
	for i := range 8 {
		if !got[fmt.Sprintf("BUG-%d", 100+i)] {
			t.Fatal(got)
		}
	}
}

func TestValidationAndManagedSection(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	def := catalog.Definition{Path: "cases/{slug}.md", ID: &catalog.Number{Prefix: "CASE", Digits: 3}, Statuses: catalog.StatusRules{Flat: []string{"open", "transferred"}}, Register: &catalog.Register{Path: "cases/README.md", Section: "cases"}}
	testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "add", Kind: "type", Key: "case", Definition: &def})
	reg := "intro\n<!-- projmo:begin cases -->\n<!-- projmo:end cases -->\nhandwritten\n"
	testutil.Put(t, root, def.Register.Path, reg)
	r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "case", Title: "Example", Request: "r"})
	p := r["path"].(string)
	a := engine.ReportArgs{Request: "a", Reason: "record", Changes: []engine.Change{{Path: p, Reservation: r["reservation"].(string)}}}
	testutil.Put(t, root, p, strings.Replace(r["template"].(string), "open", "transferred", 1))
	_, err := e.Run(false, func() (map[string]any, error) { return e.Report(a) })
	if err == nil || len(e.Events) != 1 || string(testutil.Get(t, root, def.Register.Path)) != reg {
		t.Fatal("accepted invalid transfer")
	}
	testutil.Put(t, root, p, r["template"].(string))
	testutil.Call(t, e, e.Report, a)
	text := string(testutil.Get(t, root, def.Register.Path))
	if !strings.HasPrefix(text, "intro") || !strings.HasSuffix(text, "handwritten\n") || !strings.Contains(text, "CASE-001") {
		t.Fatal(text)
	}
}

func TestBoundary(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	outside := t.TempDir()
	testutil.Put(t, outside, "secret.md", "secret")
	testutil.Require(t, os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "link.md")))
	testutil.Put(t, root, "a.md", "[link](../outside.md)\n`var/data.json`")
	m := testutil.Call(t, e, e.Check, false)
	if len(m["findings"].([]engine.Finding)) != 3 || len(e.Warnings) != 1 {
		t.Fatal(m)
	}
	if _, err := e.Read(engine.ReadArgs{Path: "link.md"}); err == nil {
		t.Fatal("read symlink")
	}
	for _, p := range []string{"../{slug}.md", "/bad/{slug}.md", ".projmo/{slug}.md"} {
		if (catalog.Config{Types: map[string]catalog.Definition{"bad": {Path: p}}}).Validate() == nil {
			t.Fatal(p)
		}
	}
}

func TestHandoffAndRegisters(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	for _, key := range []string{"ticket", "order"} {
		def := catalog.Definition{Path: key + "/{slug}.md", ID: &catalog.Number{Prefix: strings.ToUpper(key), Digits: 2}, Register: &catalog.Register{Path: key + "/README.md", Section: key}}
		testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "add", Kind: "type", Key: key, Definition: &def})
	}
	ticket := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "ticket", Title: "Gap", Request: "first"})
	order := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "order", Title: "Fix", Request: "next"})
	var changes []engine.Change
	for _, r := range []map[string]any{ticket, order} {
		p := r["path"].(string)
		fm := "status: open"
		if r["id"] == ticket["id"] {
			fm = "status: transferred\ntransferred_to: ORDER-01"
		}
		testutil.Put(t, root, p, strings.Replace(r["template"].(string), "---\n", "---\n"+fm+"\n", 1))
		changes = append(changes, engine.Change{Path: p, Reservation: r["reservation"].(string)})
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "handoff", Changes: changes, Reason: "handoff"})
	if e.Accepted["order/fix.md"].Status != "open" || !strings.Contains(string(testutil.Get(t, root, "ticket/README.md")), "ORDER-01") {
		t.Fatal("bad transfer")
	}
	if findings := e.Findings(); len(findings) != 0 {
		t.Fatal(findings)
	}
}
