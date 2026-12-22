package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/engine"
	"projmo/internal/testutil"
)

func TestBrowser(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	handler := New(e).Handler("127.0.0.1:8787")
	request := func(method, target string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, target, nil))
		if w.Code != status {
			t.Fatalf("%s %s: got %d, expected %d", method, target, w.Code, status)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self';") {
			t.Fatal("expected scripts restricted to the browser server")
		}
		return w.Body.String()
	}
	const addr = "http://127.0.0.1:8787/"
	if !strings.Contains(request("GET", addr+"local-time.js", 200), "Intl.DateTimeFormat") {
		t.Fatal("missing browser time formatter")
	}
	request("POST", addr, http.StatusMethodNotAllowed)
	request("GET", "http://other.example/", http.StatusForbidden)
	request("GET", addr+".projmo/project.yaml", 404)
	request("GET", addr+"?doc=../private.md", 404)
	request("GET", addr+"?doc=.projmo/project.yaml", 404)
	home := request("GET", addr, 200)
	if !strings.Contains(home, "<title>ProjMO</title>") || !strings.Contains(home, "ProjMO</a>") {
		t.Error("expected ProjMO in the tab title and header")
	}
	if !strings.Contains(home, "No files indexed") {
		t.Error("empty state")
	}
	// Use a second engine to simulate an MCP session reporting a change.
	agent := testutil.Engine(t, root)
	testutil.Require(t, agent.SaveConfig(catalog.Initial())) // verify the legacy reader leaves missing indexes alone
	d := catalog.Definition{Path: "cases/{slug}.md", ID: &catalog.Number{Prefix: "CASE", Digits: 2}, Statuses: catalog.StatusRules{Flat: []string{"new", "open"}}}
	testutil.Call(t, agent, agent.Catalog, engine.CatalogArgs{Action: "add", Kind: "type", Key: "case", Definition: &d})
	r := testutil.Call(t, agent, agent.Reserve, engine.ReserveArgs{Type: "case", Title: "Report", Request: "r"})
	testutil.Put(t, root, "cases/report.md", r["template"].(string)+"\n## Details\nA highlighted **finding**.\n\n[Overview](../README.md#home)\n\n<script>alert(1)</script>\n\n[bad](javascript:alert(42))")
	testutil.Put(t, root, "README.md", "# Home\n[Details](cases/report.md#details)")
	testutil.Call(t, agent, agent.Report, engine.ReportArgs{Request: "file", Reason: "Confirm the handoff", Changes: []engine.Change{{Path: "cases/report.md", Reservation: r["reservation"].(string)}, {Path: "README.md"}}})
	// Event delivery is asynchronous. Mark the view dirty deterministically.
	e.Invalidate()
	for _, legacy := range []string{"?doc=CASE-01&type=case", "?doc=cases%2Freport.md", "files/cases/report.md", "docs/CASE-01?type=case"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", addr+legacy, nil))
		if w.Code != 302 || w.Header().Get("Location") != "/docs/CASE-01" {
			t.Errorf("invalid redirect for %s: %d %s", legacy, w.Code, w.Header().Get("Location"))
		}
	}
	for _, bad := range []string{"docs/", "docs/README.md", "docs/unknown", "files/../secret.md", "files/.projmo/project.yaml", "files/CASE-01"} {
		request("GET", addr+bad, 404)
	}
	list := request("GET", addr+"catalog/case/status/new/search/finding", 200)
	if !strings.Contains(list, `href="/docs/CASE-01"`) || strings.Contains(list, "?doc=") {
		t.Error("list did not link directly by ID")
	}
	overview := request("GET", addr+"files/README.md", 200)
	if !strings.Contains(overview, `href="/docs/CASE-01#details"`) || !strings.Contains(overview, `href="/docs/CASE-01"`) {
		t.Error("expected ID links in Markdown and backlinks")
	}
	page := request("GET", addr+"docs/CASE-01", 200)
	if !strings.Contains(page, " · ProjMO</title>") {
		t.Error("missing ProjMO in document title")
	}
	for _, part := range []string{`id="details"`, "<strong>finding</strong>", "Confirm the handoff", "Backlinks · 1", "/files/README.md#home", "CASE-01"} {
		if !strings.Contains(page, part) {
			t.Errorf("missing %s", part)
		}
	}
	if strings.Contains(page, "<script>") || strings.Contains(page, "javascript:") {
		t.Error("active content in document")
	}
	testutil.Put(t, root, "cases/report.md", r["template"].(string)+"\nFollow-up finding\n")
	testutil.Call(t, agent, agent.Report, engine.ReportArgs{Request: "update", Reason: "Document follow-up", Changes: []engine.Change{{Path: "cases/report.md", Base: "v1"}}})
	e.Invalidate()
	page = request("GET", addr+"docs/CASE-01", 200)
	_, body, _ := strings.Cut(page, "<article>")
	article, rest, _ := strings.Cut(body, "</article>")
	_, frame, _ := strings.Cut(article, `<div class="document">`)
	content, history, separate := strings.Cut(frame, "</div>")
	if !separate || !strings.Contains(content, "Follow-up finding") || !strings.Contains(history, "<h2 data-ui>Change history</h2>") {
		t.Fatal("expected a separate document frame before the history")
	}
	if !strings.Contains(page, `<script src="/local-time.js" defer></script>`) ||
		strings.Count(history, `<time datetime="`) != 2 {
		t.Error("missing timestamp data or browser formatter")
	}
	newest := strings.Index(history, "Document follow-up")
	older := strings.Index(history, "Confirm the handoff")
	if newest < 0 || older <= newest || strings.Count(history, "<li>") != 2 || strings.Count(history, " UTC</time>") != 2 {
		t.Errorf("expected two timestamped changes, newest first, in the article: %s", history)
	}
	if strings.Contains(rest, "Change history") || strings.Contains(rest, "Document follow-up") {
		t.Error("change history duplicated outside document pane")
	}
	if !strings.Contains(request("GET", addr+"catalog/case/status/new/search/finding", 200), "cases/report.md") {
		t.Error("filtered search")
	}
	if !strings.Contains(request("GET", addr+"all/status/open/search/finding", 200), "No matching files") {
		t.Error("status filter")
	}
	idx := e.Accepted["cases/report.md"].IndexPath()
	testutil.Require(t, agent.Root.Remove(idx))
	request("GET", addr+"docs/CASE-01", 200)
	if _, err := e.Root.Stat(idx); !os.IsNotExist(err) {
		t.Fatal("browser modified managed files")
	}
}

func TestBacklinksBySource(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	testutil.Put(t, root, "target.md", "# Target\n")
	const link = "[Target](../target.md)\n"
	testutil.Put(t, root, "a/note.md", link+link)
	testutil.Put(t, root, "b/note.md", link)
	testutil.Put(t, root, "README.md", "[Target](target.md)\n")
	const host = "127.0.0.1:8787"
	h := New(e).Handler(host)
	get := func(route string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+route, nil))
		if w.Code != code {
			t.Fatalf("%s: got %d, want %d", route, w.Code, code)
		}
		return w.Body.String()
	}
	check := func(count string, wantA, repeated bool) {
		t.Helper()
		body := get("/files/target.md", 200)
		_, sidebar, _ := strings.Cut(body, "<aside>")
		if !strings.Contains(sidebar, "Backlinks · "+count+"</h2>") || strings.Contains(sidebar, "2 references") != repeated {
			t.Fatalf("unexpected backlink counts: %s", sidebar)
		}
		for path, want := range map[string]bool{"a/note.md": wantA, "b/note.md": true, "README.md": true} {
			link := `href="/files/` + path + `">` + path
			n := strings.Count(sidebar, link)
			if want && n != 1 || !want && n != 0 {
				t.Errorf("%s: got %d rows, want present once = %v", path, n, want)
			}
		}
	}
	check("3", true, true)
	testutil.Put(t, root, "a/note.md", link)
	get("/refresh/all", 302)
	check("3", true, false)
	testutil.Put(t, root, "a/note.md", "# No links\n")
	get("/refresh/all", 302)
	check("2", false, false)
}

func TestCatalogNavigationAndMarkdown(t *testing.T) {
	const addr = "http://127.0.0.1:8787/"
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	testutil.Require(t, e.SaveConfig(catalog.Config{
		Types:     map[string]catalog.Definition{"note": {Label: "Field notes", Path: "notes/{slug}.md"}},
		Fallbacks: map[string]catalog.Definition{"incoming": {Label: "Inbox", Path: "inbox/{slug}.md"}, "empty": {Path: "empty/{slug}.md"}},
	}))
	testutil.Put(t, root, "notes/test.md", "---\ntype: note\nstatus: active\n---\n# Example\n\n| Task | Owner |\n| --- | --- |\n| Demo | Alex |\n\n- [x] Done\n\n```go\nx := 2\n```\n\n![sample](../images/a.png)\n\n![remote](https://example.org/remote.png)")
	testutil.Put(t, root, "inbox/one.md", "# Inbox item")
	testutil.Put(t, root, "images/a.png", "\x89PNG\r\n\x1a\n")
	testutil.Put(t, root, "images/fake.png", "<script>not an image</script>")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "file", Reason: "file", Changes: []engine.Change{{Path: "notes/test.md"}, {Path: "inbox/one.md"}}})
	h := New(e).Handler("127.0.0.1:8787")
	get := func(q string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8787/"+q, nil))
		if w.Code != code {
			t.Fatalf("%s: got %d", q, w.Code)
		}
		return w.Body.String()
	}
	home := get("", 200)
	if !strings.Contains(home, "Field notes") || !strings.Contains(home, "Inbox") || !strings.Contains(home, "0 files") || strings.Contains(home, "Example") {
		t.Error("catalog landing page")
	}
	list := get("catalog/note", 200)
	if strings.Contains(list, "<article>") || !strings.Contains(list, "Example") || strings.Contains(list, "Inbox item") {
		t.Error("list did not isolate type")
	}
	inbox := get("containers/incoming", 200)
	if !strings.Contains(inbox, "Inbox item") || strings.Contains(inbox, "notes/test.md") {
		t.Error("fallback list")
	}
	req := httptest.NewRequest("GET", addr+"files/notes/test.md", nil)
	req.Header.Set("Referer", addr+"catalog/note/status/active/search/Demo")
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	page := recorder.Body.String()
	for _, want := range []string{"<table>", "type=\"checkbox\"", "language-go", "/images/images/a.png", "/catalog/note/status/active/search/Demo"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(page, "secret.png") || strings.Contains(page, "remote.png") || strings.Contains(page, "type: note") {
		t.Error("unwanted source content in rendered document")
	}
	testutil.Put(t, root, "pending.md", "![secret](../secret.png)")
	e.Invalidate()
	pending := get("files/pending.md", 200)
	if !strings.Contains(pending, "No accepted changes") {
		t.Error("missing empty history state")
	}
	if strings.Contains(pending, "secret.png") {
		t.Error("escaping image rendered")
	}
	get("images/images/a.png", 200)
	for _, bad := range []string{"../secret.png", "images/fake.png", ".projmo/image.png", "notes/test.md"} {
		get("images/"+bad, 404)
	}
}

func TestDocumentDiagramPolicy(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Put(t, root, "diagram.md", "# Drawing\n\n~~~mermaid\nflowchart LR\n A --> B\n~~~")
	testutil.Put(t, root, "notes.md", "# Mermaid\n\n~~~text\nmermaid\n~~~")
	handler := New(testutil.Engine(t, root)).Handler("localhost")
	for _, tc := range []struct {
		path    string
		diagram bool
	}{
		{"/files/diagram.md", true},
		{"/files/notes.md", false},
		{"/all", false},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+tc.path, nil))
		body := w.Body.String()
		policy := w.Header().Get("Content-Security-Policy")
		if w.Code != http.StatusOK || strings.Contains(body, `src="/previews/static/diagrams.js"`) != tc.diagram ||
			strings.Contains(body, `src="/previews/static/preview.js"`) || strings.Contains(policy, "connect-src") ||
			strings.Contains(policy, "frame-src 'self'") != tc.diagram || strings.Contains(policy, "blob:") != tc.diagram {
			t.Errorf("%s: status %d, unexpected diagram assets or permissions %s", tc.path, w.Code, policy)
		}
	}
}
