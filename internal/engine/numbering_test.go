package engine_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/engine"
	"projmo/internal/storage"
	"projmo/internal/testutil"
)

func legacyAllocation(t *testing.T, e *engine.Engine, typ, id, path string) map[string]any {
	t.Helper()
	r := storage.Reservation{Type: typ, ID: id, Token: "legacy-token"}
	receipt := map[string]any{"id": id, "reservation": r.Token, "path": path, "template": fmt.Sprintf("---\ntype: %s\nid: %s\n---\n# %s — Historical record\n", typ, id, id)}
	_, err := e.Run(false, func() (map[string]any, error) {
		return receipt, e.AppendEvent(storage.Event{Request: "legacy-reserve", Digest: "old", Reservation: &r, Receipt: receipt})
	})
	testutil.Require(t, err)
	return receipt
}

const register = "# Register\n[KI-091–102](#ki-091102--mail-reference-findings)\n### KI-091–102 — Mail reference findings\n"
const legacyNote = "Example `KI-78001` and [external](https://example.org/KI-88000)\n"
const issueBody = "---\ntype: issue\nid: KI-148\n---\n# KI-148 — Prior issue\n"

func issueConfig() catalog.Config {
	cfg := catalog.Initial()
	cfg.Types["issue"] = catalog.Definition{Root: "issues/", ID: &catalog.Number{Prefix: "KI", Digits: 3}}
	return cfg
}

func TestImportNumbering(t *testing.T) {
	for _, confirmed := range []bool{false, true} {
		t.Run(fmt.Sprint(confirmed), func(t *testing.T) {
			root := testutil.Fixture(t)
			testutil.Put(t, root, "README.md", register+"| KI-210 | Old entry |\n")
			testutil.Put(t, root, "inbox/note.md", legacyNote)
			testutil.Put(t, root, "issues/old.md", issueBody)
			e := testutil.Engine(t, root)
			m := testutil.Call(t, e, e.ImportPMO, engine.ImportArgs{Action: "start"})
			cfg := issueConfig()
			imp := m["import_id"].(string)
			args := engine.ReportArgs{Request: "config", Reason: "review numbers", Import: imp, Task: "catalog", Result: &engine.ImportResult{Catalog: &cfg}}
			preview := testutil.Call(t, e, e.Report, args)
			want := "KI-149"
			if confirmed {
				for _, invalid := range [][]string{{"KI-148"}, {"KI-210", "KI-0210"}, {"KI-500"}, {"KI-X"}, {"NONE-1"}, {"KI-0"}} {
					args.Result.LegacyIDs = invalid
					if _, err := e.Run(false, func() (map[string]any, error) { return e.Report(args) }); err == nil {
						t.Fatalf("accepted invalid historical IDs %v", invalid)
					}
				}
				args.Result.LegacyIDs = []string{"KI-210"}
				args.Result.Review = preview["review_id"].(string)
				if _, err := e.Run(false, func() (map[string]any, error) { return e.Report(args) }); err == nil {
					t.Fatal("changed historical numbers accepted with stale review")
				}
				args.Result.Review = ""
				preview = testutil.Call(t, e, e.Report, args)
				if preview["legacy_ids"].(map[string]string)["KI-210"] != "README.md" {
					t.Fatal(preview)
				}
				want = "KI-211"
			}
			args.Result.Review = preview["review_id"].(string)
			review := testutil.Call(t, e, e.Report, args)
			task := review["next_task"].(engine.Task)
			testutil.Call(t, e, e.Report, engine.ReportArgs{Import: imp, Task: task.ID, Request: "adopt", Reason: "adopt existing records", Changes: []engine.Change{{Path: "issues/old.md"}, {Path: "README.md"}, {Path: "inbox/note.md"}}})
			testutil.Put(t, root, "inbox/stray.md", "External KI-49000\n")
			testutil.Put(t, root, "issues/pending.md", "---\ntype: issue\nid: KI-83000\n---\n")
			e = testutil.Engine(t, root)
			r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Request: "new", Title: "Next", Type: "issue"})
			if r["id"] != want || len(e.Events[0].Claims) != len(args.Result.LegacyIDs) {
				t.Fatal(r, e.Events[0].Claims)
			}
		})
	}
}

func TestPersistedAnchorCorrection(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, cli.Run([]string{"init", "--root", root}))
	e := testutil.Engine(t, root)
	testutil.Require(t, e.SaveConfig(issueConfig()))
	// Pre-fix catalog approval retained raw mentions independently of the
	// document. The padded claim for 151 is ambiguous and remains occupied.
	_, err := e.Run(false, func() (map[string]any, error) {
		return nil, e.AppendEvent(storage.Event{Request: "old-import", Digest: "old", Claims: []string{"ki-091102", "KI-148", "ki-000151"}, Receipt: map[string]any{"accepted": true}})
	})
	testutil.Require(t, err)
	testutil.Put(t, root, "README.md", register)
	testutil.Put(t, root, "issues/prior.md", issueBody)
	imp := testutil.Call(t, e, e.ImportPMO, engine.ImportArgs{Action: "start"})
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "adopt", Reason: "retain issue 148", Import: imp["import_id"].(string), Task: imp["next_task"].(engine.Task).ID, Changes: []engine.Change{{Path: "README.md"}, {Path: "issues/prior.md"}}})
	const path = "issues/jump.md"
	old := legacyAllocation(t, e, "issue", "KI-91103", path)
	testutil.Put(t, root, path, old["template"].(string))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "file", Reason: "accept", Changes: []engine.Change{{Path: path, Reservation: old["reservation"].(string)}}})
	a := engine.ReserveArgs{Request: "repair", Corrects: "KI-91103", Type: "issue", Title: "Fix"}
	r := testutil.Call(t, e, e.Reserve, a)
	if r["id"] != "KI-149" {
		t.Fatal(r)
	}
	testutil.Put(t, root, path, strings.ReplaceAll(old["template"].(string), "KI-91103", "KI-149"))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "correct", Reason: "repair", Changes: []engine.Change{{Path: path, Reservation: r["reservation"].(string), Base: r["base_version"].(string)}}})
	testutil.Require(t, os.Rename(root+"/.projmo/.live", root+"/.old-live"))
	other := testutil.Engine(t, root)
	if testutil.Call(t, other, other.Reserve, a)["id"] != "KI-149" || other.CurrentID("KI-91103") != "KI-149" {
		t.Fatal("lost correction")
	}
	testutil.Put(t, root, "issues/conflict.md", "---\nid: ki-000150\n---\n")
	next := engine.ReserveArgs{Request: "next", Type: "issue", Title: "Next"}
	_, err = other.Run(true, func() (map[string]any, error) { return other.Reserve(next) })
	if err == nil || !strings.Contains(err.Error(), "Reconcile") {
		t.Fatal(err)
	}
	testutil.Require(t, os.Remove(root+"/issues/conflict.md"))
	for _, want := range []string{"KI-150", "KI-152"} {
		next.Request = want
		got, err := other.Run(true, func() (map[string]any, error) { return other.Reserve(next) })
		if err != nil || got["id"] != want {
			t.Fatal(got, err)
		}
	}
}
