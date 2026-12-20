package engine_test

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/planning"
	"projmo/internal/testutil"
	"projmo/internal/web"
)

func TestMixedDemand(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["action"] = catalog.Definition{Root: "actions/", ID: &catalog.Number{Prefix: "ACT", Digits: 2}, Task: true, Statuses: catalog.StatusRules{Groups: map[string][]string{"open": {"queued"}, "closed": {"resolved", "withdrawn"}}}}
	cfg.Types["wave"] = catalog.Definition{Root: "waves/", ID: &catalog.Number{Prefix: "W", Digits: 2}, Batch: true}
	testutil.Require(t, e.SaveConfig(cfg))
	var changes []engine.Change
	bodies := map[string]string{}
	add := func(kind, title, fields string) {
		r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: kind, Title: title, Request: title})
		body := strings.Replace(r["template"].(string), "members: []\n", "", 1)
		body = strings.Replace(body, "implemented_by: []\n", "", 1)
		body = strings.Replace(body, "---\n", "---\n"+fields+"\n", 1)
		if title == "Withdrawn" {
			body = strings.Replace(body, "queued", "withdrawn", 1)
		}
		p := r["path"].(string)
		bodies[p] = body
		changes = append(changes, engine.Change{Path: p, Reservation: r["reservation"].(string)})
	}
	add("action", "Original", "effort: 240\npriority: 10\nimplemented_by: [ACT-03]")
	add("action", "Forecast", "effort: 480\nspent_effort: 360\nremaining_effort: 180\npriority: 2")
	add("action", "Approximate", "effort: 360\nspent_effort: 240\npriority: 1")
	add("action", "Exhausted", "effort: 60\nspent_effort: 60")
	add("action", "Over", "effort: 60\nspent_effort: 75")
	add("action", "Withdrawn", "effort: 300\nspent_effort: 40\nremaining_effort: 10")
	add("action", "Reported zero", "remaining_effort: 0\nspent_effort: 40")
	add("action", "Unestimated", "spent_effort: 30")
	add("action", "Zero estimate", "effort: 0\nspent_effort: 0")
	add("wave", "First", "priority: 2\nmembers: [ACT-01, ACT-02, W-02]")
	add("wave", "Second", "priority: 10\nmembers: [ACT-03]")
	for p, b := range bodies {
		testutil.Put(t, root, p, b)
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Reason: "Review demand", Request: "accept", Changes: changes})
	events := len(e.Events)
	compare := func(ids ...string) map[string]any {
		t.Helper()
		return testutil.Call(t, e, e.Workload, engine.WorkloadArgs{IDs: ids, Basis: "mixed", Limit: "8h"})
	}
	r := compare("W-01", "W-02", "ACT-03")
	s := r["summary"].(*planning.WorkloadSummary)
	if r["balance_minutes"] != int64(-60) || r["known_balance_minutes"] != int64(60) || r["provisional"] != true || s.Demand != (planning.PlanningDemand{Known: 2, Approximate: 1, KnownMinutes: planning.Exact(420), ApproximateMinutes: planning.Exact(120), CombinedMinutes: planning.Exact(540)}) {
		t.Fatal(string(document.Encode(r)))
	}
	for i, source := range []string{"effort", "effort_minus_spent", "remaining_effort"} {
		if s.Contributions[i].Demand.Source != source {
			t.Fatal(s.Contributions)
		}
	}
	r = compare("ACT-04", "ACT-05", "ACT-06", "ACT-07", "ACT-08", "ACT-09")
	s = r["summary"].(*planning.WorkloadSummary)
	if s.Demand.Unknown != 3 || s.Demand.Exhausted != 2 || s.Demand.Closed != 1 || s.Demand.Known != 2 || s.Demand.CombinedMinutes != planning.Exact(0) || r["provisional"] != true || s.Spent.Minutes != planning.Exact(245) {
		t.Fatal(string(document.Encode(r)))
	}
	for _, row := range s.Contributions[:2] {
		if row.Demand.Minutes != nil || row.Demand.Source != "estimate_exhausted" {
			t.Fatal(row)
		}
	}
	if *s.Contributions[3].Demand.Minutes != planning.Exact(0) || s.Contributions[3].Demand.Source != "remaining_effort" {
		t.Fatal("explicit zero discarded")
	}
	if r := compare("ACT-07", "ACT-09"); r["provisional"] != false {
		t.Fatal(r)
	}
	if len(e.Events) != events {
		t.Fatal("comparison recorded an event")
	}
	for p, body := range bodies {
		if string(testutil.Get(t, root, p)) != body {
			t.Fatal("comparison rewrote", p)
		}
	}
	// Mixed demand only uses accepted data. Verify the warning and result
	// survive a new client with a clean SQLite cache.
	p := changes[2].Path
	testutil.Put(t, root, p, strings.Replace(bodies[p], "spent_effort: 240", "spent_effort: 410", 1))
	testutil.Require(t, e.Scan(true))
	before := compare("W-01")
	pending := before["summary"].(*planning.WorkloadSummary)
	if len(pending.Pending) != 1 || pending.Demand.ApproximateMinutes != planning.Exact(120) {
		t.Fatal(pending)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	fresh := testutil.Engine(t, root)
	after := testutil.Call(t, fresh, fresh.Workload, engine.WorkloadArgs{IDs: []string{"W-01"}, Basis: "mixed", Limit: "8h"})
	if !bytes.Equal(document.Encode(before), document.Encode(after)) {
		t.Fatal("rebuild changed planning demand")
	}
	for _, i := range []int{0, 9} {
		path := changes[i].Path
		for _, bad := range []string{"0", "-2", "1.2", "null", "true", "'2'", "[1]", "9007199254740992"} {
			original := bodies[path]
			body := strings.Replace(original, strings.Split(original, "\n")[1], "priority: "+bad, 1)
			testutil.Put(t, root, path, body)
			_, err := fresh.Report(engine.ReportArgs{Request: "bad", Reason: "check", Changes: []engine.Change{{Path: path, Base: "v1"}}})
			if err == nil || !strings.Contains(err.Error(), "priority") {
				t.Fatal(path, bad, err)
			}
		}
		testutil.Put(t, root, path, bodies[path])
	}
}

func TestPriorityPaging(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["case"] = catalog.Definition{Task: true, ID: &catalog.Number{Prefix: "C", Digits: 2}, Root: "cases/"}
	testutil.Require(t, e.SaveConfig(cfg))
	for i := 1; i <= 28; i++ {
		field := ""
		if i > 2 {
			field = fmt.Sprintf("priority: %d\n", max(1, 28-i))
		}
		testutil.Put(t, root, fmt.Sprintf("cases/%02d.md", i), fmt.Sprintf("---\nid: C-%02d\ntype: case\n%s---\n# Example %02d", i, field, i))
	}
	testutil.Require(t, e.Scan(true))
	for _, q := range []string{"", "Example"} {
		rows := testutil.Call(t, e, e.Search, engine.SearchArgs{Sort: "priority", Query: q, Limit: 2})["results"].([]map[string]any)
		if rows[0]["id"] != "C-27" || rows[1]["id"] != "C-28" {
			t.Fatal(rows)
		}
		rows = testutil.Call(t, e, e.Search, engine.SearchArgs{Sort: "priority", Query: q, Offset: 25})["results"].([]map[string]any)
		if len(rows) != 3 || rows[0]["id"] != "C-03" || rows[1]["id"] != "C-01" || rows[2]["priority"] != nil {
			t.Fatal(rows)
		}
	}
	rec := httptest.NewRecorder()
	web.New(e).Handler("localhost").ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/catalog/case/sort/priority/page/2", nil))
	html := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(html, `href="/catalog/case/sort/priority"`) || !strings.Contains(html, ">P25<") || strings.Count(html, `class="row item"`) != 3 {
		t.Fatal(rec.Code)
	}
	if _, err := e.Search(engine.SearchArgs{Sort: "bad"}); err == nil {
		t.Fatal("accepted bad sort")
	}
	unrelated := document.Doc{ID: "X-01", Type: "other", Fields: map[string]any{"priority": "urgent"}}
	if cfg.Priority(unrelated) != 0 || cfg.Types["other"].ValidatePriority(unrelated) != nil {
		t.Fatal("unrelated metadata")
	}
}

func TestPlanningTransferRecovery(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["job"] = catalog.Definition{Task: true, ID: &catalog.Number{Prefix: "J", Digits: 2}, Root: "jobs/"}
	cfg.Types["run"] = catalog.Definition{Batch: true, ID: &catalog.Number{Prefix: "R", Digits: 2}, Root: "runs/"}
	testutil.Require(t, e.SaveConfig(cfg))
	var changes []engine.Change
	for _, row := range []struct{ typ, title, fields string }{
		{"job", "Five", "effort: 300"}, {"job", "Two", "effort: 120"}, {"job", "Zero", "effort: 0"}, {"job", "Three", "effort: 180"},
		{"run", "One", "target_version: '2.4'\nmembers: [J-01, J-02, J-03, J-04]"},
		{"run", "Two", "target_date: '2027-03-10'\nmembers: []"},
	} {
		r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: row.typ, Title: row.title, Request: row.typ + row.title})
		body := strings.Replace(r["template"].(string), "members: []\n", "", 1)
		p := r["path"].(string)
		testutil.Put(t, root, p, strings.Replace(body, "---\n", "---\n"+row.fields+"\n", 1))
		changes = append(changes, engine.Change{Path: p, Reservation: r["reservation"].(string)})
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "scope", Reason: "Assign four tasks", Changes: changes})
	first, second := changes[4].Path, changes[5].Path
	testutil.Put(t, root, first, strings.Replace(string(testutil.Get(t, root, first)), ", J-04", "", 1))
	testutil.Put(t, root, second, strings.Replace(string(testutil.Get(t, root, second)), "members: []", "members: [J-04]", 1))
	transfer := engine.ReportArgs{Request: "transfer", Reason: "Move three hours to the next run", Changes: []engine.Change{{Path: first, Base: "v1"}, {Path: second, Base: "v1"}}}
	// Block the second derived index so publication stops after the
	// authoritative event and first index have already been written.
	index := e.Accepted[second].IndexPath()
	testutil.Require(t, e.Root.Rename(index, index+".prev"))
	testutil.Require(t, e.Root.Mkdir(index, 0755))
	events := len(e.Events)
	if _, err := e.Report(transfer); err == nil || len(e.Events) != events+1 {
		t.Fatal("expected interrupted publication", err)
	}
	testutil.Require(t, e.Root.Remove(index))
	testutil.Require(t, e.Root.Rename(index+".prev", index))
	detached := t.TempDir()
	testutil.Require(t, os.CopyFS(detached, e.Root.FS()))
	fresh := testutil.Engine(t, detached)
	testutil.Call(t, fresh, fresh.Report, transfer)
	if len(fresh.Events) != events+1 {
		t.Fatal("duplicate transfer")
	}
	check := testutil.Call(t, fresh, fresh.Check, false)
	if len(check["index_findings"].([]engine.Finding)) != 0 {
		t.Fatal(check)
	}
	for id, want := range map[string]int64{"R-01": 420, "R-02": 180} {
		result := testutil.Call(t, fresh, fresh.Workload, engine.WorkloadArgs{IDs: []string{id}, Basis: "mixed", Limit: "8h"})
		demand := result["summary"].(*planning.WorkloadSummary).Demand
		if demand.KnownMinutes != planning.Exact(want) || demand.Unclassified == 0 || result["provisional"] != true {
			t.Fatal(result)
		}
		history := testutil.Call(t, fresh, fresh.History, engine.PathArgs{Path: id})["events"].([]map[string]any)
		if len(history) != 2 || history[0]["reason"] != transfer.Reason {
			t.Fatal(history)
		}
	}
	testutil.Put(t, detached, second, strings.Replace(string(testutil.Get(t, detached, second)), "[J-04]", "[]", 1))
	unassign := engine.ReportArgs{Request: "remove", Reason: "Unassign job", Changes: []engine.Change{{Path: second, Base: "v1"}}}
	if _, err := fresh.Report(unassign); err == nil || !strings.Contains(err.Error(), "stale base") {
		t.Fatal(err)
	}
	unassign.Changes[0].Base = "v2"
	testutil.Call(t, fresh, fresh.Report, unassign)
	if testutil.Call(t, fresh, fresh.Related, engine.PathArgs{Path: "J-04"})["member_of"] != nil {
		t.Fatal("membership remains")
	}
}
