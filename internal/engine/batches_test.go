package engine_test

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/engine"
	"projmo/internal/planning"
	"projmo/internal/testutil"
	"projmo/internal/web"
)

func TestBatchMembers(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, testutil.Engine(t, root).SaveConfig(catalog.Initial())) // exercise legacy schema evolution and index repair
	testutil.Require(t, cli.Run([]string{"catalog", "add", "type", "phase", "--root", root, "--root-dir", "phases/", "--batch", "--prefix", "P", "--statuses", "active,completed"}))
	testutil.Require(t, cli.Run([]string{"catalog", "add", "type", "risk", "--root", root, "--root-dir", "risks/", "--prefix", "R", "--open-statuses", "deferred", "--closed-statuses", "fixed"}))
	if !bytes.HasPrefix(testutil.Get(t, root, catalog.ConfigFile), []byte("schema_version: 4\n")) {
		t.Fatal("batch config needs schema 4")
	}
	e := testutil.Engine(t, root)
	bodies := map[string]string{}
	add := func(typ, title, members string) engine.Change {
		r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: typ, Title: title, Request: title})
		p := r["path"].(string)
		body := r["template"].(string)
		if typ == "phase" {
			if !strings.Contains(body, "members: []") {
				t.Fatal(body)
			}
			body = strings.Replace(body, "members: []", "members: "+members, 1)
		} else {
			// This is ordinary user data on a type that did not opt in.
			body = strings.Replace(body, "type: risk", "type: risk\nmembers: note", 1)
		}
		bodies[p] = body
		return engine.Change{Path: p, Reservation: r["reservation"].(string)}
	}
	top := add("phase", "Release", "[P-002, R-001]")
	child := add("phase", "Review", "[R-001]")
	task := add("risk", "Delays", "")
	for p, body := range bodies {
		testutil.Put(t, root, p, body)
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "all", Reason: "plan", Changes: []engine.Change{top, child, task}})
	rows := func() []planning.BatchMember {
		return testutil.Call(t, e, e.Related, engine.PathArgs{Path: "P-001"})["members"].([]planning.BatchMember)
	}
	r := rows()
	if len(r) != 3 || !r[0].Batch || r[1].Parent != "P-002" || r[1].Depth != 1 || r[1].Category != "open" || !r[2].Repeated {
		t.Fatal(r)
	}
	parents := testutil.Call(t, e, e.Related, engine.PathArgs{Path: "R-001"})["member_of"].([]planning.BatchMember)
	if len(parents) != 2 || parents[0].ID != "P-001" {
		t.Fatal(parents)
	}
	parentIndex := e.Accepted[top.Path].IndexPath()
	before := testutil.Get(t, root, parentIndex)
	info, err := e.Root.Stat(parentIndex)
	testutil.Require(t, err)
	body := string(testutil.Get(t, root, task.Path))
	testutil.Put(t, root, task.Path, strings.Replace(body, "deferred", "fixed", 1))
	testutil.Require(t, e.Scan(true))
	if row := rows()[1]; row.State != "changed" || row.Status != "deferred" {
		t.Fatal(row)
	}
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "fix", Reason: "resolve", Changes: []engine.Change{{Path: task.Path, Base: "v1"}}})
	r = testutil.Call(t, e, e.Read, engine.ReadArgs{Path: "P-001"})["members"].([]planning.BatchMember)
	if r[1].Status != "fixed" || r[1].Category != "closed" || r[0].Status != "active" {
		t.Fatal(r)
	}
	after, err := e.Root.Stat(parentIndex)
	testutil.Require(t, err)
	if !os.SameFile(info, after) || !bytes.Equal(before, testutil.Get(t, root, parentIndex)) {
		t.Fatal("parent rewritten")
	}
	view := httptest.NewRecorder()
	web.New(e).Handler("localhost").ServeHTTP(view, httptest.NewRequest("GET", "http://localhost/docs/P-001", nil))
	for _, want := range []string{"1 task · 0 open · 1 closed", "via </span>P-002", `href="/docs/R-001"`, `data-status="fixed"`} {
		if !strings.Contains(view.Body.String(), want) {
			t.Fatal(want)
		}
	}
	original := string(testutil.Get(t, root, child.Path))
	for value, why := range map[string]string{
		"[P-001]": "cycle", "[P-002]": "cycle", "[R-001, R-001]": "duplicate", "[R-009]": "unknown", "R-001": "list",
		"[{}]": "unknown", "[]\ncompleted_on: \"2025-02-29\"": "date",
	} {
		testutil.Put(t, root, child.Path, strings.Replace(original, "[R-001]", value, 1))
		_, err := e.Report(engine.ReportArgs{Request: "invalid", Reason: "invalid", Changes: []engine.Change{{Path: child.Path, Base: "v1"}}})
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("%s: %v", value, err)
		}
	}
	testutil.Put(t, root, child.Path, original)
	testutil.Require(t, os.Remove(filepath.Join(root, task.Path)))
	if _, err := e.Report(engine.ReportArgs{Request: "delete", Reason: "remove", Changes: []engine.Change{{Path: task.Path, Delete: true, Base: "v2"}}}); err == nil || !strings.Contains(err.Error(), "unknown batch member") {
		t.Fatal(err)
	}
	if row := rows()[1]; row.State != "missing" || row.Status != "fixed" {
		t.Fatal(row)
	}
}

func TestBatchDefinition(t *testing.T) {
	for _, cfg := range []catalog.Config{
		{Types: map[string]catalog.Definition{"plan": {Root: "plans/", Batch: true}}},
		{Fallbacks: map[string]catalog.Definition{"plan": {Root: "plans/", Batch: true}}},
	} {
		if err := cfg.Validate(); err == nil {
			t.Fatal("unnumbered batch")
		}
	}
}

func TestBatchListTargets(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	testutil.Require(t, e.SaveConfig(catalog.Config{Types: map[string]catalog.Definition{
		"wave":  {Batch: true, Label: "Delivery wave", Root: "waves/", ID: &catalog.Number{Prefix: "WAV", Digits: 2}},
		"batch": {Root: "notes/", ID: &catalog.Number{Prefix: "N", Digits: 2}},
	}}))
	show := func(route string) string {
		t.Helper()
		testutil.Require(t, e.Scan(true))
		rec := httptest.NewRecorder()
		web.New(e).Handler("localhost").ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost"+route, nil))
		if rec.Code != 200 {
			t.Fatal(route, rec.Code)
		}
		return rec.Body.String()
	}
	check := func(route string, version, date bool) string {
		t.Helper()
		body := show(route)
		if strings.Contains(body, "<span data-ui>Target version</span>") != version || strings.Contains(body, "<span data-ui>Target date</span>") != date {
			t.Fatalf("%s: expected target version=%v date=%v", route, version, date)
		}
		return body
	}
	const waves = "/catalog/wave"
	const first = "---\ntype: wave\nid: WAV-01\nstatus: completed\ncompleted_on: \"2026-10-21\"\n"
	testutil.Put(t, root, "waves/first.md", first+"---\n# First")
	testutil.Put(t, root, "notes/one.md", "---\ntype: batch\nid: N-01\ntarget_version: private\ntarget_date: \"2027-02-01\"\n---\n# Note")
	check(waves, false, false)
	check("/catalog/batch", false, false)
	testutil.Put(t, root, "waves/first.md", first+"target_version: \"2.10\"\n---\n# First")
	if s := check(waves, true, false); !strings.Contains(s, "2.10") || strings.Contains(s, "2026-10-21") {
		t.Fatal("incorrect version or completion date")
	}
	testutil.Put(t, root, "waves/second.md", "---\ntype: wave\nid: WAV-02\nstatus: planned\ntarget_date: \"2027-02-01\"\n---\n# Second")
	if s := check(waves+"/status/planned", true, true); !strings.Contains(s, "2027-02-01") || strings.Contains(s, "2.10") {
		t.Fatal("filter lost or leaked a target")
	}
	testutil.Put(t, root, "waves/first.md", first+"---\n# First")
	check(waves, false, true)
	check("/all", false, false)
}
