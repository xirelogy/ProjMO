package web

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/engine"
	"projmo/internal/testutil"
)

func TestListPaths(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["item"] = catalog.Definition{Path: "items/{slug}.md"}
	testutil.Require(t, e.SaveConfig(cfg))
	for i := range 27 {
		testutil.Put(t, root, fmt.Sprintf("items/%d.md", i), "---\ntype: item\nstatus: in progress\n---\n# Release A/B")
	}
	h := New(e).Handler("127.0.0.1:8787")
	get := func(route string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8787"+route, nil))
		return w
	}
	const filtered = "/catalog/item/status/in%20progress/search/A%2FB"
	for old, want := range map[string]string{
		"/?type=item":       "/catalog/item",
		"/?container=inbox": "/containers/inbox",
		"/?list=all":        "/all",
		"/?type=item&q=A%2FB&status=in+progress&offset=25": filtered + "/page/2",
		"/catalog/item?q=A%2FB&status=in+progress":         filtered,
		"/all?q=Release":                "/all/search/Release",
		"/image?path=assets%2Ftest.png": "/images/assets/test.png",
	} {
		w := get(old)
		if w.Code != 302 || w.Header().Get("Location") != want {
			t.Errorf("%s: got %d %q, want %s", old, w.Code, w.Header().Get("Location"), want)
		}
	}
	for _, route := range []string{"/", "/all", "/containers/inbox", filtered, filtered + "/page/2"} {
		w := get(route)
		if w.Code != 200 || strings.Contains(w.Body.String(), `href="/?`) {
			t.Errorf("%s: got %d or query navigation", route, w.Code)
		}
		if !strings.Contains(w.Body.String(), `action="/refresh`+route+`"`) {
			t.Errorf("%s: missing refresh action", route)
		}
		if w := get("/refresh" + route); w.Code != 302 || w.Header().Get("Location") != route {
			t.Errorf("%s: refresh returned %d %q", route, w.Code, w.Header().Get("Location"))
		}
	}
	if s := get(filtered).Body.String(); !strings.Contains(s, filtered+"/page/2") || strings.Count(s, `class="row item"`) != 25 {
		t.Error("first page")
	}
	if s := get(filtered + "/page/2").Body.String(); !strings.Contains(s, `href="`+filtered+`"`) || strings.Count(s, `class="row item"`) != 2 {
		t.Error("second page")
	}
	for _, bad := range []string{"/catalog/unknown", "/containers/item", "/all/status", "/all/page/0", "/all/page/bad", "/all/search/x/extra"} {
		if get(bad).Code != 404 {
			t.Errorf("expected 404 for %s", bad)
		}
	}
	for _, term := range []string{"..", ".", "~file", "a+b & c", "/page/2", "a?b#c", "25%", "資料"} {
		route := listPath(url.Values{"q": {term}})
		u, err := url.Parse(route)
		testutil.Require(t, err)
		q, err := New(e).listQuery(u)
		testutil.Require(t, err)
		if q.Get("q") != term {
			t.Errorf("%q lost in %s", term, route)
		}
	}
}

func TestListRefreshStatus(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["task"] = catalog.Definition{Path: "tasks/{slug}.md"}
	testutil.Require(t, e.SaveConfig(cfg))
	const file = "tasks/review.md"
	const task = "---\ntype: task\nstatus: open\n---\n# Review"
	testutil.Put(t, root, file, task)
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "file", Reason: "Start review", Changes: []engine.Change{{Path: file}}})
	h := New(e).Handler("127.0.0.1:8787")
	get := func(route string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8787"+route, nil))
		if w.Code != code {
			t.Fatalf("%s: got %d", route, w.Code)
		}
		return w.Body.String()
	}
	const list = "/catalog/task"
	body := get(list, 200)
	if !strings.Contains(body, `data-status="open">open</span>`) || strings.Contains(body, ">Index<") || strings.Contains(body, ">accepted<") {
		t.Fatal("expected record status without index state")
	}
	// An incremental scan can miss a replacement with identical size and mtime.
	info, err := e.Root.Stat(file)
	testutil.Require(t, err)
	testutil.Put(t, root, file, strings.Replace(task, "open", "done", 1))
	testutil.Require(t, os.Chtimes(root+"/"+file, info.ModTime(), info.ModTime()))
	get("/refresh"+list, 302)
	if !strings.Contains(get(list, 200), `data-status="done">done</span>`) {
		t.Fatal("refresh missed updated task status")
	}
	if doc := get("/files/tasks/review.md", 200); !strings.Contains(doc, `<dt data-ui>Status</dt><dd><span class="status" data-tone="green" data-category="" data-status="done">done</span>`) || strings.Contains(doc, "<dt data-ui>Category</dt>") {
		t.Fatal("missing flat status badge or guessed a category")
	}
	if !strings.Contains(get(list+"/status/open", 200), `value="open" selected`) {
		t.Fatal("empty result lost the active status filter")
	}
	if !strings.Contains(get("/files/"+file, 200), ">changed</span>") {
		t.Fatal("expected unreported change in document metadata")
	}
}

func TestNumberedListOrder(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["risk"] = catalog.Definition{Path: "risks/{slug}.md", ID: &catalog.Number{Prefix: "RSK", Digits: 2}}
	testutil.Require(t, e.SaveConfig(cfg))
	// A path sort places even and odd numbers in separate groups.
	file := func(n int) string { return fmt.Sprintf("risks/%d-%03d.md", n%2, n) }
	for n := 79; n <= 105; n++ {
		status, title := "open", "Review"
		if n == 100 {
			status = "done"
		}
		if n == 79 {
			title = "Needle"
		}
		testutil.Put(t, root, file(n), fmt.Sprintf("---\ntype: risk\nid: RSK-%d\nstatus: %s\n---\n# %s\nNeedle", n, status, title))
	}
	for p, id := range map[string]string{"a": "XYZ-300", "b": "RSK-3x", "c": "", "d": "RSK-0105"} {
		testutil.Put(t, root, "risks/"+p+".md", "---\ntype: risk\nid: "+id+"\n---\n# Other")
	}
	const host = "127.0.0.1:8787"
	const base = "http://" + host
	const list = "/catalog/risk"
	h := New(e).Handler(host)
	get := func(route, from string, code int) string {
		t.Helper()
		r := httptest.NewRequest("GET", base+route, nil)
		if from != "" {
			r.Header.Set("Referer", base+from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: got %d, want %d", route, w.Code, code)
		}
		if code == 302 {
			return w.Header().Get("Location")
		}
		return w.Body.String()
	}
	paths := func(body string) []string {
		var paths []string
		for _, row := range strings.Split(body, `class="row item"`)[1:] {
			_, rest, _ := strings.Cut(row, "<small>")
			p, _, _ := strings.Cut(rest, "</small>")
			paths = append(paths, p)
		}
		return paths
	}
	first := get(list, "", 200)
	if !strings.Contains(first, `value="id-desc" selected`) {
		t.Fatal("missing default sort")
	}
	for _, order := range []string{"", "/sort/id-asc", "/sort/path"} {
		var want []string
		for i := range 27 {
			n := 105 - i
			if order == "/sort/id-asc" {
				n = 79 + i
			}
			want = append(want, file(n))
			if n == 105 {
				want = append(want, "risks/d.md")
			}
		}
		want = append(want, "risks/a.md", "risks/b.md", "risks/c.md")
		if order == "/sort/path" {
			slices.Sort(want)
		}
		got := append(paths(get(list+order, "", 200)), paths(get(list+order+"/page/2", "", 200))...)
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", order, got, want)
		}
	}
	const filtered = list + "/status/open/sort/id-asc"
	const page = filtered + "/page/2"
	if got := get(list+"?status=open&sort=id-asc", "", 302); got != filtered {
		t.Errorf("form redirected to %s", got)
	}
	if body := get(filtered, "", 200); !strings.Contains(body, `href="`+page+`"`) || !strings.Contains(body, `value="id-asc" selected`) {
		t.Fatal("lost sort on filtered list")
	}
	if got := paths(get(page, "", 200)); !slices.Equal(got, []string{file(105)}) {
		t.Errorf("filtered second page: %v", got)
	}
	if get("/refresh"+page, "", 302) != page || !strings.Contains(get("/files/"+file(105), page, 200), `href="`+page+`"`) {
		t.Error("refresh or document breadcrumb lost list settings")
	}
	if get(page+"?sort=id-desc", "", 302) != list+"/status/open" {
		t.Error("changing order should reset the page")
	}
	search := get(list+"/search/Needle/sort/path", "", 200)
	if paths(search)[0] != file(79) || !strings.Contains(search, "Sorted by relevance") || !strings.Contains(search, `href="/catalog/risk/sort/path"`) {
		t.Error("search must prioritize the matching title and preserve the underlying list order")
	}
	if paths(get("/all", "", 200))[0] != file(80) {
		t.Error("all files should use path order")
	}
	results := testutil.Call(t, e, e.Search, engine.SearchArgs{Type: "risk", Limit: 1})["results"].([]map[string]any)
	if len(results) != 1 || results[0]["path"] != file(80) {
		t.Error("the browser default should not affect agent search")
	}
	for _, bad := range []string{list + "/sort/unknown", "/all/sort/unknown", "/containers/inbox/sort/id-asc"} {
		get(bad, "", 404)
	}
	testutil.Require(t, os.Rename(root+"/"+file(104), root+"/risks/z.md"))
	get("/refresh"+list, "", 302)
	if got := paths(get(list, "", 200)); got[2] != "risks/z.md" {
		t.Errorf("renamed record moved: %v", got)
	}
}
