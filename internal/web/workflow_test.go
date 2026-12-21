package web

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/testutil"
)

func TestWorkflowBuckets(t *testing.T) {
	var styles statusStyles
	var items []webItem
	for _, tc := range []struct{ status, category, bucket, color string }{
		{"draft", "open", "backlog", "slate"},
		{"planned", "open", "ready", "blue"},
		{"active", "open", "progress", "purple"},
		{"blocked", "open", "progress", "red"},
		{"closed", "closed", "done", "green"},
		{"done", "closed", "done", "green"},
		{"completed", "closed", "done", "green"},
		{"deferred", "open", "deferred", "yellow"},
		{"cancelled", "closed", "cancelled", "gray"},
		{"triage", "open", "unmapped", "gray"},
		{"done", "", "unmapped", "green"},
		{"", "", "", ""},
	} {
		badge := styles.Badge("example", tc.status, tc.category)
		bucket := badge.Bucket
		if bucket != tc.bucket || badge.Tone != tc.color {
			t.Errorf("%+v: got %s/%s", tc, bucket, badge.Tone)
		}
		items = append(items, webItem{statusBadge: badge})
	}
	var names []string
	var counts []int
	for _, col := range workflowColumns(items) {
		names = append(names, col.Label)
		counts = append(counts, len(col.Cards))
		if col.Bucket == "done" && (col.Cards[0].Status != "closed" || col.Cards[2].Status != "completed") {
			t.Fatal("lost sort order within Done")
		}
	}
	if !slices.Equal(names, []string{"Backlog", "Ready", "In Progress", "Verification", "Done", "Deferred", "Cancelled", "Unmapped", "No status"}) || !slices.Equal(counts, []int{1, 1, 2, 0, 3, 1, 1, 2, 1}) {
		t.Fatalf("%v %v", names, counts)
	}
	if cols := workflowColumns(nil); len(cols) != 5 {
		t.Fatal(cols)
	}
}

func TestWorkflowMappingAndRoutes(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	for _, kind := range []string{"project", "proposal"} {
		cfg.Types[kind] = catalog.Definition{Root: kind + "/", Statuses: catalog.StatusRules{Groups: map[string][]string{"open": {"triage", "review"}}}}
	}
	testutil.Require(t, e.SaveConfig(cfg))
	for _, kind := range []string{"project", "proposal"} {
		testutil.Put(t, root, kind+"/a.md", "---\ntype: "+kind+"\nstatus: triage\n---\n# Incoming")
	}
	const mapping = "proposal:triage=verification,red"
	for _, mappings := range [][]string{{"bad:triage=ready,blue"}, {"project:bad=ready,blue"}, {"project:review=unsupported,blue"}, {"project:review=ready,custom"}, {mapping, mapping}} {
		if _, err := parseKanbanMap(cfg, mappings); err == nil {
			t.Fatalf("accepted %s", mappings)
		}
	}
	r := New(e)
	var err error
	r.kanbanMap, err = parseKanbanMap(cfg, []string{mapping, "project:triage=ready,indigo"})
	testutil.Require(t, err)
	h := r.Handler("localhost")
	get := func(uri string) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+uri, nil))
		if w.Code != 200 {
			t.Fatalf("%s: HTTP %d", uri, w.Code)
		}
		return w.Body.String()
	}
	for _, uri := range []string{"/all/view/kanban", "/all/category/open/view/workflow", "/all/search/Incoming/view/workflow"} {
		body := get(uri)
		if strings.Count(body, `class="lane"`) != 5 || strings.Count(body, `data-status="triage"`) != 2 || !strings.Contains(body, `<span data-ui>Verification</span><b>1`) || !strings.Contains(body, `<span data-ui>Ready</span><b>1`) || !strings.Contains(body, `data-tone="red"`) || !strings.Contains(body, `data-tone="indigo"`) {
			t.Fatal(uri)
		}
	}
	for _, tc := range []struct{ uri, tone string }{
		{"/catalog/project", "indigo"},
		{"/files/project/a.md", "indigo"},
		{"/catalog/proposal", "red"},
		{"/files/proposal/a.md", "red"},
		{"/all/view/status", "red"},
		{"/all/view/status", "indigo"},
	} {
		if !strings.Contains(get(tc.uri), `class="status" data-tone="`+tc.tone+`" data-category="open" title="Category · open" data-status="triage">triage</span>`) {
			t.Errorf("%s missing %s triage badge", tc.uri, tc.tone)
		}
	}
	if body := get("/all/view/status"); !strings.Contains(body, "<span>triage</span><b>2") || !strings.Contains(body, "/all/planned/today/view/status") {
		t.Fatal("exact status grouping or date toggle")
	}
	// An explicit label order affects By status only.
	r.kanbanOrder = []string{"review", "triage"}
	for _, uri := range []string{"/catalog/project/view/kanban", "/catalog/proposal/view/kanban", "/all/view/kanban"} {
		body := get(uri)
		if !strings.Contains(body, `aria-current="page" data-ui>Workflow</a>`) || strings.Count(body, `class="lane"`) != 5 {
			t.Errorf("%s did not default to Workflow", uri)
		}
	}
	if body := get("/catalog/project/view/status"); !strings.Contains(body, "<span>review</span><b>0") {
		t.Fatal("single type lost exact stages")
	}
	if body := get("/catalog/project/view/workflow"); !strings.Contains(body, `data-bucket="ready"`) {
		t.Fatal("explicit workflow")
	}
}

func TestTableTones(t *testing.T) {
	cfg := catalog.Initial()
	for kind, labels := range map[string][]string{
		"task":  {"active", "done", "ready", "triage", "QA"},
		"batch": {"Active", "done", "ready", "triage"},
	} {
		cfg.Types[kind] = catalog.Definition{Statuses: catalog.StatusRules{Flat: labels}}
	}
	styles, err := parseKanbanMap(cfg, []string{
		"task:active=progress,red", // Conflicts with the batch default.
		"task:ready=ready,teal", "batch:ready=progress,teal",
		"task:triage=verification,orange", "batch:triage=ready,blue",
		"task:QA=verification,indigo",
	})
	testutil.Require(t, err)
	for _, tc := range []struct {
		styles statusStyles
		want   map[string]string
	}{
		{nil, map[string]string{"active": "purple", "done": "green", "ready": "blue", "qa": "orange"}},
		{styles, map[string]string{"active": "gray", "done": "green", "ready": "teal", "triage": "gray", "qa": "indigo", "blocked": "red"}},
	} {
		data, err := tc.styles.tableTones(cfg)
		testutil.Require(t, err)
		var tones map[string]string
		testutil.Require(t, json.Unmarshal([]byte(data), &tones))
		for key, want := range tc.want {
			if tones[key] != want {
				t.Errorf("%q: got %q, want %q", key, tones[key], want)
			}
		}
	}
}
