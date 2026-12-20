package engine_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/planning"
	"projmo/internal/storage"
	"projmo/internal/testutil"
)

func TestAcceptedEffort(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, testutil.Engine(t, root).SaveConfig(catalog.Initial())) // exercise legacy schema evolution and index repair
	for _, k := range []string{"fix", "risk", "wave"} {
		flag := "--task"
		if k == "wave" {
			flag = "--batch"
		}
		testutil.Require(t, cli.Run([]string{"catalog", "add", "type", k, "--root", root, "--root-dir", k + "/", "--prefix", strings.ToUpper(k), "--digits", "2", flag}))
	}
	if !bytes.HasPrefix(testutil.Get(t, root, catalog.ConfigFile), []byte("schema_version: 5\n")) {
		t.Fatal("expected schema 5")
	}
	e := testutil.Engine(t, root)
	var changes []engine.Change
	bodies := map[string]string{}
	add := func(k, title, fields string) {
		r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: k, Title: title, Request: title})
		body := strings.Replace(r["template"].(string), "implemented_by: []\n", "", 1)
		body = strings.Replace(body, "members: []\n", "", 1)
		body = strings.Replace(body, "---\n", "---\n"+fields+"\n", 1)
		path := r["path"].(string)
		bodies[path] = body
		changes = append(changes, engine.Change{Path: path, Reservation: r["reservation"].(string)})
	}
	add("wave", "Root", "members: [RISK-01, RISK-02, WAVE-02, FIX-01]")
	add("wave", "Child", "members: [FIX-01]")
	add("risk", "Report", "implemented_by: [FIX-01]\nspent_effort: 30\neffort: 0")
	add("risk", "Audit", "implemented_by: [FIX-01]")
	add("fix", "Restore", "effort: 300\nspent_effort: 240")
	for path, body := range bodies {
		testutil.Put(t, root, path, body)
	}
	a := engine.ReportArgs{Request: "all", Reason: "Record contributions", Changes: changes}
	testutil.Call(t, e, e.Report, a)
	testutil.Call(t, e, e.Report, a)
	check := func(e *engine.Engine) *planning.WorkloadSummary {
		t.Helper()
		r := testutil.Call(t, e, e.Workload, engine.WorkloadArgs{IDs: []string{"WAVE-01", "WAVE-02", "FIX-01"}, Limit: "8h"})
		s := r["summary"].(*planning.WorkloadSummary)
		if len(s.Contributions) != 3 || s.Estimate.Minutes != planning.Exact(300) || s.Estimate.Unknown != 1 || s.Spent.Minutes != planning.Exact(270) || s.Spent.Unknown != 1 || r["balance_minutes"] != int64(180) || r["provisional"] != true {
			t.Fatal(string(document.Encode(r)))
		}
		return s
	}
	s := check(e)
	if s.Forecast.Unknown != 3 || s.Remaining.Unknown != 3 || *s.Contributions[1].BudgetBalance != planning.Exact(60) {
		t.Fatal(s)
	}
	parent := e.Accepted[changes[0].Path].IndexPath()
	before := testutil.Get(t, root, parent)
	path := changes[4].Path
	original := string(testutil.Get(t, root, path))
	for _, bad := range []string{"effort: -1", "effort: 1.5", "effort: null", "effort: '60'", "spent_effort: false", "remaining_effort: -2", "implemented_by: [RISK-01]", "implemented_by: [WAVE-01]", "implemented_by: [FIX-01]", "implemented_by: [MISSING-01]", "implemented_by: RISK-01", "implemented_by: [RISK-01, RISK-01]"} {
		testutil.Put(t, root, path, strings.Replace(original, "effort: 300\nspent_effort: 240", bad, 1))
		if _, err := e.Report(engine.ReportArgs{Changes: []engine.Change{{Path: path, Base: "v1"}}, Request: "invalid", Reason: "validate"}); err == nil {
			t.Fatal(bad)
		}
	}
	testutil.Put(t, root, path, strings.Replace(original, "effort: 300", "effort: 300\nremaining_effort: 120", 1))
	testutil.Require(t, e.Scan(true))
	if s = check(e); len(s.Pending) != 1 || s.Remaining.Unknown != 3 {
		t.Fatal(s)
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "forecast", Reason: "Explicit forecast", Changes: []engine.Change{{Path: path, Base: "v1"}}})
	if !bytes.Equal(before, testutil.Get(t, root, parent)) {
		t.Fatal("rewrote parent totals")
	}
	testutil.Require(t, cli.Run([]string{"catalog", "effort", "--hours-per-day", "7.5", "--rounding-minutes", "5", "--rounding", "up", "--root", root}))
	testutil.Require(t, cli.Run([]string{"upgrade", "--root", root}))
	testutil.Require(t, e.Root.Rename(storage.LiveDir, ".previous"))
	fresh := testutil.Engine(t, root)
	s = check(fresh)
	if s.Forecast.Minutes != planning.Exact(360) || s.Forecast.Unknown != 2 || s.Remaining.Minutes != planning.Exact(120) || len(s.Pending) != 0 {
		t.Fatal(s)
	}
	r := testutil.Call(t, fresh, fresh.Workload, engine.WorkloadArgs{IDs: []string{"FIX-01"}, Basis: "remaining_effort", Limit: "1d"})
	if r["balance_minutes"] != int64(330) || r["provisional"] != false {
		t.Fatal(r)
	}
	if !bytes.Equal(document.Encode(testutil.Call(t, fresh, fresh.Related, engine.PathArgs{Path: "WAVE-01"})["workload"]), document.Encode(s)) {
		t.Fatal("query mismatch")
	}
	for _, a := range []engine.WorkloadArgs{{}, {IDs: []string{"MISSING-01"}}, {IDs: []string{"FIX-01"}, Limit: "-1h"}, {IDs: []string{"FIX-01"}, Basis: "spent_effort"}} {
		if _, err := fresh.Workload(a); err == nil {
			t.Fatal("accepted invalid comparison", a)
		}
	}
	// Remove direct membership in both groups. The association alone
	// still accounts for it in the first wave and prevents deleting it.
	var transfer []engine.Change
	for i, members := range []string{"[RISK-01, RISK-02]", "[]"} {
		p := changes[i].Path
		body := string(testutil.Get(t, root, p))
		first, tail, ok := strings.Cut(body, "members: ")
		if !ok {
			t.Fatal(body)
		}
		_, tail, _ = strings.Cut(tail, "\n")
		testutil.Put(t, root, p, first+"members: "+members+"\n"+tail)
		transfer = append(transfer, engine.Change{Path: p, Base: "v1"})
	}
	testutil.Call(t, fresh, fresh.Report, engine.ReportArgs{Request: "transfer", Reason: "Track via the two issues", Changes: transfer})
	r = testutil.Call(t, fresh, fresh.Workload, engine.WorkloadArgs{IDs: []string{"WAVE-01"}})
	if r["summary"].(*planning.WorkloadSummary).Spent.Minutes != planning.Exact(270) {
		t.Fatal("lost shared implementation", r)
	}
	if links := testutil.Call(t, fresh, fresh.Related, engine.PathArgs{Path: "FIX-01"})["backlinks"].([]map[string]any); len(links) != 2 {
		t.Fatal(links)
	}
	testutil.Require(t, os.Remove(filepath.Join(root, path)))
	testutil.Require(t, fresh.Scan(true))
	if _, err := fresh.Report(engine.ReportArgs{Request: "delete", Reason: "remove", Changes: []engine.Change{{Path: path, Base: "v2", Delete: true}}}); err == nil || !strings.Contains(err.Error(), "implemented_by") {
		t.Fatal(err)
	}
	if len(check(fresh).Pending) != 1 {
		t.Fatal("missing contributor not flagged")
	}
}

func TestEffortOptIn(t *testing.T) {
	for _, def := range []catalog.Definition{{Task: true, Root: "a/"}, {Batch: true, Task: true, Root: "a/", ID: &catalog.Number{Prefix: "X", Digits: 2}}} {
		cfg := catalog.Config{Types: map[string]catalog.Definition{"a": def}}
		if cfg.Validate() == nil {
			t.Fatal("invalid task type")
		}
	}
	d := document.Parse("a/example.md", []byte("---\nid: X-01\ntype: a\neffort: custom\nimplemented_by: note\n---\n"))
	cfg := catalog.Config{Types: map[string]catalog.Definition{"a": {Root: "a/", ID: &catalog.Number{Prefix: "X", Digits: 2}}}}
	testutil.Require(t, cfg.ValidateRelationships(map[string]document.Doc{d.Path: d}, false))
}

func TestRangeAdoption(t *testing.T) {
	root := testutil.Fixture(t)
	run := func(args ...string) { t.Helper(); testutil.Require(t, cli.Run(append(args, "--root", root))) }
	run("init")
	run("catalog", "add", "type", "job", "--root-dir", "jobs/", "--prefix", "JOB", "--digits", "2", "--task")
	e := testutil.Engine(t, root)
	r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "job", Title: "Repair", Request: "allocate"})
	path := r["path"].(string)
	put := func(fields string) {
		testutil.Put(t, root, path, strings.Replace(r["template"].(string), "---\n", "---\n"+fields+"\n", 1))
	}
	report := engine.ReportArgs{Changes: []engine.Change{{Path: path, Reservation: r["reservation"].(string)}}, Reason: "test range", Request: "add"}
	put("effort: [120, 240]")
	if _, err := e.Report(report); err == nil || !strings.Contains(err.Error(), "schema 7") {
		t.Fatal(err)
	}
	run("upgrade", "--effort-ranges")
	run("upgrade", "--effort-ranges")
	run("catalog", "effort", "--hours-per-day", "8", "--rounding-minutes", "1", "--rounding", "up")
	testutil.Call(t, e, e.Report, report)
	for _, bad := range []string{"spent_effort: [1, 2]", "effort: [4, 3]", "remaining_effort: [1.5, 3]"} {
		put(bad)
		if _, err := e.Report(engine.ReportArgs{Changes: []engine.Change{{Path: path, Base: "v1"}}, Request: "invalid", Reason: "validation"}); err == nil {
			t.Fatal(bad)
		}
	}
	put("effort: [120, 240]")
	testutil.Require(t, e.Scan(true))
	query := engine.WorkloadArgs{IDs: []string{"JOB-01"}, Limit: "3h"}
	before := testutil.Call(t, e, e.Workload, query)
	if before["assessment"] != "may_fit" || before["balance_minutes"] != ([2]int64{-60, 60}) {
		t.Fatal(before)
	}
	history := document.Encode(e.Events)
	testutil.Require(t, e.Root.Rename(storage.LiveDir, ".prior"))
	fresh := testutil.Engine(t, root)
	after := testutil.Call(t, fresh, fresh.Workload, query)
	if !engine.EquivalentJSON(history, fresh.Events) || !bytes.Equal(document.Encode(before), document.Encode(after)) || fresh.Status()["project_schema"] != 7 {
		t.Fatalf("before %s\nafter %s", history, document.Encode(fresh.Events))
	}
}
