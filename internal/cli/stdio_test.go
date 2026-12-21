package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/release"
	"projmo/internal/testutil"
)

func TestStdioServerProcess(t *testing.T) {
	if root := os.Getenv("PROJMO_TEST_SERVER_ROOT"); root != "" {
		if err := Run([]string{"mcp", "--root", root}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func connectStdio(t *testing.T, ctx context.Context, root string) *mcp.ClientSession {
	t.Helper()
	return connectWithOptions(t, ctx, root, nil)
}

func connectWithOptions(t *testing.T, ctx context.Context, root string, options *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioServerProcess$")
	cmd.Env = append(os.Environ(), "PROJMO_TEST_SERVER_ROOT="+root)
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "projmo-integration", Version: "1"}, options)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	testutil.Require(t, err)
	return session
}

func TestStdioUpgradeAdvice(t *testing.T) {
	root := testutil.Fixture(t)
	const legacy = "schema_version: 5\nfallbacks:\n  inbox:\n    path: inbox/{slug}.md\n    default: true\n"
	testutil.Put(t, root, catalog.ConfigFile, legacy)
	connect := func(t *testing.T, schema int) {
		wantUpgrade := schema < 7
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		session := connectStdio(t, ctx, root)
		defer session.Close()
		instructions := session.InitializeResult().Instructions
		if strings.Contains(instructions, "projmo upgrade") != wantUpgrade {
			t.Fatal(instructions)
		}
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "project_status", Arguments: map[string]any{}})
		testutil.Require(t, err)
		if res.IsError {
			t.Fatal(res.Content)
		}
		var status map[string]any
		testutil.Require(t, json.Unmarshal(document.Encode(res.StructuredContent), &status))
		if wantUpgrade {
			advice, ok := status["upgrade"].(map[string]any)
			if !ok || status["project_schema"] != float64(schema) || advice["from_schema"] != float64(schema) || advice["to_schema"] != float64(schema+1) {
				t.Fatal(status)
			}
			expected := []string{"project_status", "owner approval", "back up"}
			if schema == 5 {
				expected = append(expected, "schema 5 to 6", ".projmo/.live/")
			} else {
				expected = append(expected, "schema 6 to 7", "--effort-ranges")
			}
			for _, s := range expected {
				if !strings.Contains(instructions, s) {
					t.Fatalf("missing %q in %s", s, instructions)
				}
			}
		} else if status["project_schema"] != float64(7) || status["upgrade"] != nil {
			t.Fatal(status)
		}
	}
	connect(t, 5)
	if string(testutil.Get(t, root, catalog.ConfigFile)) != legacy {
		t.Fatal("connection changed the project schema")
	}
	testutil.Require(t, Run([]string{"upgrade", "--root", root}))
	connect(t, 6)
	testutil.Require(t, Run([]string{"upgrade", "--effort-ranges", "--root", root}))
	connect(t, 7)
}

func TestStdioTaskStatusAdvice(t *testing.T) {
	root := testutil.Fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	session := connectStdio(t, ctx, root)
	defer session.Close()
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		testutil.Require(t, err)
		if res.IsError {
			t.Fatal(name, res.Content)
		}
		var out map[string]any
		testutil.Require(t, json.Unmarshal(document.Encode(res.StructuredContent), &out))
		return out
	}
	checkAdvice := func(text string) {
		t.Helper()
		for _, phrase := range []string{"strongly recommends", "in-progress status if defined", "report_changes", "Reservations do not change status"} {
			if !strings.Contains(text, phrase) {
				t.Errorf("missing %q in %q", phrase, text)
			}
		}
	}
	checkAdvice(session.InitializeResult().Instructions)
	for _, tc := range []struct {
		key   string
		task  bool
		rules catalog.StatusRules
		want  bool
	}{
		{"risk", true, catalog.StatusRules{Groups: map[string][]string{"open": {"queued", "investigating"}, "closed": {"settled"}}}, true},
		{"job", true, catalog.StatusRules{Flat: []string{"new", "underway"}}, true},
		{"note", false, catalog.StatusRules{Flat: []string{"active"}}, false},
		{"effort", true, catalog.StatusRules{}, false},
		{"archive", true, catalog.StatusRules{Groups: map[string][]string{"closed": {"active"}}}, false},
	} {
		def := catalog.Definition{Root: tc.key + "/", Task: tc.task, Statuses: tc.rules, ID: &catalog.Number{Prefix: strings.ToUpper(tc.key), Digits: 2}}
		call("catalog", map[string]any{"action": "add", "kind": "type", "key": tc.key, "definition": def})
		g := call("guide", map[string]any{"type": tc.key, "title": "Sample"})
		if tc.want {
			hint, _ := g["status_guidance"].(string)
			checkAdvice(hint)
		} else if g["status_guidance"] != nil {
			t.Errorf("unexpected status advice for %s", tc.key)
		}
	}
	r := call("reserve_id", map[string]any{"type": "risk", "title": "Delay", "request_id": "risk-id"})
	path, body := r["path"].(string), r["template"].(string)
	if !strings.Contains(body, "status: queued") {
		t.Fatal(body)
	}
	testutil.Put(t, root, path, body)
	call("report_changes", map[string]any{"reason": "File a risk", "request_id": "file-risk", "changes": []map[string]any{{"path": path, "reservation": r["reservation"]}}})
	g := call("guide", map[string]any{"path": path})
	hint, _ := g["status_guidance"].(string)
	checkAdvice(hint)
	version := g["record"].(map[string]any)["version"]
	testutil.Put(t, root, path, strings.Replace(body, "status: queued", "status: investigating", 1))
	call("report_changes", map[string]any{"reason": "Start investigation", "request_id": "start-risk", "changes": []map[string]any{{"path": path, "base_version": version}}})
	rows := call("search", map[string]any{"status": "investigating", "status_category": "open"})["results"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["path"] != path {
		t.Fatal(rows)
	}
}

func TestStdio(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Put(t, root, "unfiled.md", "# A new note\n[Details](#tkt-091102--details)\n## TKT-091–102 — Details\nExample TKT-4000\n")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	session := connectStdio(t, ctx, root)
	defer session.Close()
	if strings.Contains(session.InitializeResult().Instructions, "projmo upgrade") {
		t.Fatal("offered a migration before import")
	}
	t.Run("public tool reference", func(t *testing.T) {
		doc, err := os.ReadFile("../../docs/mcp.md")
		testutil.Require(t, err)
		headings := regexp.MustCompile("(?m)^## `([^`]+)`$").FindAllSubmatch(doc, -1)
		documented := make(map[string]bool)
		for _, heading := range headings {
			name := string(heading[1])
			if documented[name] {
				t.Errorf("duplicate tool in docs/mcp.md: %s", name)
			}
			documented[name] = true
		}
		for tool, err := range session.Tools(ctx, nil) {
			testutil.Require(t, err)
			if !documented[tool.Name] {
				t.Errorf("missing tool in docs/mcp.md: %s", tool.Name)
			}
			delete(documented, tool.Name)
		}
		for name := range documented {
			t.Errorf("tool documented but unavailable: %s", name)
		}
	})
	invoke := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		testutil.Require(t, err)
		if res.IsError {
			t.Fatal(name, string(document.Encode(res.Content)))
		}
		var out map[string]any
		testutil.Require(t, json.Unmarshal(document.Encode(res.StructuredContent), &out))
		return out
	}
	if info := session.InitializeResult().ServerInfo; info.Name != "projmo" || info.Title != "ProjMO" || info.Version != release.Version {
		t.Fatalf("unexpected MCP server identity: %+v", info)
	}
	if info := invoke("project_status", map[string]any{})["build"].(map[string]any); info["version"] != release.Version {
		t.Fatal(info)
	}
	t.Run("temporary preview before import", func(t *testing.T) {
		// A missing reader must never downgrade questions to a disk preview,
		// even when there is a valid standalone Markdown introduction.
		offline, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "preview_create", Arguments: map[string]any{
			"title": "Feedback", "markdown": "This must stay in memory", "questions": []map[string]any{{"id": "q", "prompt": "**Which?**"}},
		}})
		testutil.Require(t, err)
		if !offline.IsError || !strings.Contains(string(document.Encode(offline.Content)), "reader unavailable") {
			t.Fatal("expected reader guidance", offline.Content)
		}
		p := invoke("preview_create", map[string]any{"title": "Discussion", "markdown": "TKT-9999", "assets": map[string]any{"chart.png": testutil.PreviewPNG}})
		id := p["id"].(string)
		if p["revision"] != float64(1) || p["url"] != "/previews/"+id || p["hint"] == nil {
			t.Fatal(p)
		}
		args := map[string]any{"id": id, "revision": p["revision"], "title": "Updated", "markdown": "New body", "ttl_seconds": 60}
		update := invoke("preview_update", args)
		if update["url"] != p["url"] || update["revision"] != float64(2) || update["ttl_seconds"] != float64(60) {
			t.Fatal(update)
		}
		stale, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "preview_update", Arguments: args})
		testutil.Require(t, err)
		if !stale.IsError {
			t.Fatal("accepted stale client")
		}
		list := invoke("preview_list", map[string]any{})["previews"].([]any)
		if len(list) != 1 || list[0].(map[string]any)["title"] != "Updated" {
			t.Fatal(list)
		}
		for range 2 {
			invoke("preview_remove", map[string]any{"id": id})
		}
		if len(invoke("preview_list", map[string]any{})["previews"].([]any)) != 0 {
			t.Fatal("preview left behind")
		}
		if _, err := os.Stat(root + "/.projmo"); !os.IsNotExist(err) {
			t.Fatal("preview initialized project state")
		}
	})
	start := invoke("import_pmo", map[string]any{"action": "start"})
	id := start["import_id"]
	cfg := catalog.Initial()
	cfg.Types["note"] = catalog.Definition{Root: "notes/", Statuses: catalog.StatusRules{Groups: map[string][]string{"open": {"queued"}, "closed": {"archived"}}}}
	cfg.Types["ticket"] = catalog.Definition{Path: "tickets/{slug}.md", ID: &catalog.Number{Prefix: "TKT", Digits: 4}}
	r := invoke("report_changes", map[string]any{"request_id": "decide", "reason": "new catalog", "import_id": id, "task_id": "catalog", "result": map[string]any{"catalog": cfg}})
	if r["state"] != "review_catalog" || invoke("project_status", map[string]any{})["managed"] != false {
		t.Fatal(r)
	}
	r = invoke("report_changes", map[string]any{"request_id": "approve", "reason": "owner approved", "import_id": id, "task_id": "catalog", "result": map[string]any{"catalog": cfg, "review_id": r["review_id"]}})
	task := r["next_task"].(map[string]any)
	testutil.Put(t, root, "inbox/new.md", "# A new note\n")
	testutil.Require(t, os.Remove(root+"/unfiled.md"))
	r = invoke("report_changes", map[string]any{"request_id": "file", "reason": "inbox", "import_id": id, "task_id": task["id"], "changes": []map[string]any{{"old_path": "unfiled.md", "path": "inbox/new.md"}}})
	if r["state"] != "complete" {
		t.Fatal(r)
	}
	ticket := invoke("reserve_id", map[string]any{"type": "ticket", "title": "Invoice", "request_id": "new"})
	if ticket["id"] != "TKT-0001" {
		t.Fatal(ticket)
	}
	body := ticket["template"].(string) + "\n[Note](../inbox/new.md)\n\n[See also](../inbox/new.md)\n"
	testutil.Put(t, root, ticket["path"].(string), body)
	invoke("report_changes", map[string]any{"request_id": "save", "reason": "customer", "changes": []map[string]any{{"reservation": ticket["reservation"], "path": ticket["path"]}}})
	links := invoke("related", map[string]any{"path": "inbox/new.md"})["backlinks"].([]any)
	last := strings.Count(body, "\n")
	if len(links) != 2 || links[0].(map[string]any)["line"] != float64(last-2) || links[1].(map[string]any)["line"] != float64(last) {
		t.Fatalf("expected both lines from the same source, got %v", links)
	}
	found := invoke("search", map[string]any{"query": "Invoice", "state": "accepted"})
	if len(found["results"].([]any)) != 1 {
		t.Fatal(found)
	}
	t.Run("batch membership", func(t *testing.T) {
		invoke("catalog", map[string]any{"action": "add", "kind": "type", "key": "sprint", "definition": catalog.Definition{Root: "sprints/", ID: &catalog.Number{Prefix: "SPR", Digits: 2}, Batch: true}})
		outer := invoke("reserve_id", map[string]any{"type": "sprint", "title": "Delivery", "request_id": "plan"})
		inner := invoke("reserve_id", map[string]any{"type": "sprint", "title": "Billing", "request_id": "billing"})
		var changes []map[string]any
		for i, r := range []map[string]any{outer, inner} {
			member := []string{inner["id"].(string), ticket["id"].(string)}[i]
			body := strings.Replace(r["template"].(string), "members: []", "members: ["+member+"]", 1)
			testutil.Put(t, root, r["path"].(string), body)
			changes = append(changes, map[string]any{"path": r["path"], "reservation": r["reservation"]})
		}
		invoke("report_changes", map[string]any{"request_id": "plan-scope", "reason": "plan the delivery", "changes": changes})
		for _, tool := range []string{"read", "related"} {
			rows := invoke(tool, map[string]any{"path": outer["id"]})["members"].([]any)
			if len(rows) != 2 || rows[1].(map[string]any)["parent_id"] != inner["id"] || rows[1].(map[string]any)["id"] != ticket["id"] {
				t.Fatal(rows)
			}
		}
	})
	invoke("catalog", map[string]any{"action": "add", "kind": "type", "key": "order", "definition": catalog.Definition{Path: "orders/{slug}.md", ID: &catalog.Number{Prefix: "ORD", Digits: 3}}})
	migration := map[string]any{"action": "migrate", "kind": "type", "key": "ticket", "target": "order", "mapping": map[string]any{"TKT-0001": "ORD-001"}}
	preview := invoke("catalog", migration)
	if preview["plan_id"] == nil || invoke("read", map[string]any{"path": "TKT-0001"})["path"] != ticket["path"] {
		t.Fatal("preview changed the ticket")
	}
	migration["plan_id"] = preview["plan_id"]
	migration["request_id"] = "merge"
	migration["reason"] = "Consolidate the delivery queue"
	if invoke("catalog", migration)["accepted"] != true || invoke("read", map[string]any{"path": "ORD-001"})["path"] != "orders/invoice.md" {
		t.Fatal("catalog migration failed")
	}
	if member := invoke("related", map[string]any{"path": "SPR-02"})["members"].([]any)[0].(map[string]any); member["id"] != "ORD-001" {
		t.Fatal("batch membership lost during renumbering", member)
	}
	def := catalog.Definition{Root: "cases/", Template: "{slug}.md", ID: &catalog.Number{Prefix: "CASE", Digits: 2}, Statuses: catalog.StatusRules{Flat: []string{"new", "done"}}, Required: []string{"id", "type", "status"}}
	invoke("catalog", map[string]any{"action": "add", "kind": "type", "key": "case", "definition": def})
	flags, err := CatalogFlags([]string{"add", "type", "case", "--root-dir", "cases/", "--template", "{slug}.md", "--prefix", "CASE", "--digits", "2", "--statuses", "new,done", "--required", "id,type,status"})
	testutil.Require(t, err)
	var cliDefinition map[string]any
	testutil.Require(t, json.Unmarshal(document.Encode(flags.Definition), &cliDefinition))
	if string(document.Encode(cliDefinition)) != string(document.Encode(invoke("catalog", map[string]any{"action": "show", "kind": "type", "key": "case"})["definition"])) {
		t.Fatal("CLI and MCP differ")
	}
	args := map[string]any{"type": "case", "title": "Review", "subfolder": "client/week"}
	if g := invoke("guide", args); g["path"] != "cases/client/week/review.md" {
		t.Fatal(g)
	}
	args["request_id"] = "nested"
	rec := invoke("reserve_id", args)
	testutil.Put(t, root, rec["path"].(string), rec["template"].(string))
	const evidence = "cases/client/week/verification.json"
	testutil.Put(t, root, evidence, "{}")
	invoke("report_changes", map[string]any{"request_id": "with-evidence", "reason": "review", "changes": []map[string]any{{"path": evidence, "attachment_to": rec["id"], "metadata": map[string]any{"title": "Report"}}, {"path": rec["path"], "reservation": rec["reservation"]}}})
	if invoke("related", map[string]any{"path": evidence})["attachment_to"] != "CASE-01" || invoke("reserve_id", map[string]any{"request_id": "next", "type": "case", "title": "Next"})["id"] != "CASE-02" {
		t.Fatal("incorrect attachment or sequence")
	}
	t.Run("grouped statuses", func(t *testing.T) {
		if g := invoke("guide", map[string]any{"type": "note", "title": "Test"}); !strings.Contains(g["template"].(string), "status: queued") {
			t.Fatal(g)
		}
		cliDefinition["statuses"] = map[string]any{"open": []string{"new", "pending"}, "closed": []string{"done"}}
		invoke("catalog", map[string]any{"action": "update", "kind": "type", "key": "case", "definition": cliDefinition})
		flags, err := CatalogFlags([]string{"update", "type", "case", "--root-dir", "cases/", "--template", "{slug}.md", "--prefix", "CASE", "--digits", "2", "--open-statuses", "new,pending", "--closed-statuses", "done", "--required", "id,type,status"})
		testutil.Require(t, err)
		var expected map[string]any
		testutil.Require(t, json.Unmarshal(document.Encode(flags.Definition), &expected))
		if string(document.Encode(expected)) != string(document.Encode(invoke("catalog", map[string]any{"action": "show", "kind": "type", "key": "case"})["definition"])) {
			t.Fatal("inconsistent groups")
		}
		rows := invoke("search", map[string]any{"status_category": "open", "state": "accepted"})["results"].([]any)
		if len(rows) != 1 || rows[0].(map[string]any)["id"] != "CASE-01" || rows[0].(map[string]any)["status_category"] != "open" {
			t.Fatal(rows)
		}
		if invoke("read", map[string]any{"path": "CASE-01"})["status_category"] != "open" {
			t.Fatal("read lost category")
		}
		cliDefinition["statuses"] = map[string]any{"open": []string{"new"}, "closed": []string{"new"}}
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "catalog", Arguments: map[string]any{"action": "update", "kind": "type", "key": "case", "definition": cliDefinition}})
		testutil.Require(t, err)
		if !res.IsError {
			t.Fatal("conflicting mapping accepted")
		}
	})
	t.Run("temporary effort comparison", func(t *testing.T) {
		invoke("catalog", map[string]any{"action": "effort", "effort": map[string]any{"hours_per_day": 7.5, "rounding_minutes": 5, "rounding": "up"}})
		for _, key := range []string{"case", "order"} {
			def := invoke("catalog", map[string]any{"action": "show", "kind": "type", "key": key})["definition"].(map[string]any)
			def["task"] = true
			invoke("catalog", map[string]any{"action": "update", "kind": "type", "key": key, "definition": def})
		}
		if n := invoke("convert_effort", map[string]any{"value": "1.5d"})["minutes"]; n != float64(675) {
			t.Fatal(n)
		}
		var changes []map[string]any
		for i, fields := range []string{"effort: 300", "effort: 120", "effort: 0", ""} {
			tp := "order"
			if i%2 == 1 {
				tp = "case"
			}
			title := []string{"Develop", "Repair", "Confirm", "Investigate"}[i]
			r := invoke("reserve_id", map[string]any{"type": tp, "title": title, "request_id": "effort-" + title})
			body := strings.Replace(r["template"].(string), "---\n", "---\n"+fields+"\n", 1)
			testutil.Put(t, root, r["path"].(string), body)
			changes = append(changes, map[string]any{"path": r["path"], "reservation": r["reservation"]})
		}
		invoke("report_changes", map[string]any{"request_id": "estimated", "reason": "Compare tasks", "changes": changes})
		compare := func(ids ...string) map[string]any {
			return invoke("workload", map[string]any{"ids": ids, "limit": "8h"})
		}
		all := []string{"ORD-002", "CASE-03", "ORD-003", "CASE-04"}
		if r := compare(all...); r["balance_minutes"] != float64(60) || r["provisional"] != true {
			t.Fatal(r)
		}
		path := changes[3]["path"].(string)
		testutil.Put(t, root, path, strings.Replace(string(testutil.Get(t, root, path)), "---\n", "---\neffort: 180\n", 1))
		invoke("report_changes", map[string]any{"request_id": "estimated-more", "changes": []map[string]any{{"path": path, "base_version": "v1"}}, "reason": "Record supplied estimate"})
		if r := compare(all...); r["balance_minutes"] != float64(-120) || r["provisional"] != false {
			t.Fatal(r)
		}
		if r := compare(all[0], all[3]); r["balance_minutes"] != float64(0) {
			t.Fatal(r)
		}
		// A has only its original estimate, B has a revised forecast,
		// C has logged time and no revised forecast.
		for i, fields := range []string{
			"priority: 10\neffort: 240",
			"priority: 2\neffort: 480\nspent_effort: 360\nremaining_effort: 180",
			"priority: 1\neffort: 360\nspent_effort: 240",
		} {
			path := changes[i]["path"].(string)
			body := string(testutil.Get(t, root, path))
			start, rest, _ := strings.Cut(body, "effort: ")
			_, tail, _ := strings.Cut(rest, "\n")
			testutil.Put(t, root, path, start+fields+"\n"+tail)
			changes[i] = map[string]any{"path": path, "base_version": "v1"}
		}
		invoke("report_changes", map[string]any{"request_id": "mixed", "reason": "Compare supplied and approximate hours", "changes": changes[:3]})
		r := invoke("workload", map[string]any{"ids": all[:3], "basis": "mixed", "limit": "8h"})
		demand := r["summary"].(map[string]any)["planning_demand"].(map[string]any)
		if demand["known_minutes"] != float64(420) || demand["approximate_minutes"] != float64(120) || demand["combined_minutes"] != float64(540) || r["known_balance_minutes"] != float64(60) || r["balance_minutes"] != float64(-60) || r["provisional"] != true {
			t.Fatal(r)
		}
		ranked := invoke("search", map[string]any{"sort": "priority", "limit": 3})["results"].([]any)
		for i, id := range []string{all[2], all[1], all[0]} {
			if ranked[i].(map[string]any)["id"] != id {
				t.Fatal(ranked)
			}
		}
	})
}
