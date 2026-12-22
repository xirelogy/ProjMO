package web

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"projmo/internal/testutil"
)

func TestPreviewBrowser(t *testing.T) {
	root := testutil.Fixture(t)
	e := New(testutil.Engine(t, root))
	e.previews = testutil.PreviewStore(t, root)
	now := time.Now()
	e.previews.Now = func() time.Time { return now }
	a := testutil.PreviewExample()
	a.Markdown += "\n\n|A|B|\n|---|---|\n|x|y|\n\n<script>alert(1)</script>\n\n![foreign](https://invalid.example/file.png) ![outside](../other.png)\n\n```mermaid\nflowchart LR\n A-->B\n```"
	p, err := e.previews.Publish("", 0, a)
	testutil.Require(t, err)
	const host = "127.0.0.1:5555"
	h := e.Handler(host)
	getPage := func(path, tag string, code int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "http://"+host+path, nil)
		req.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("GET %s: got %d, want %d", path, w.Code, code)
		}
		return w.Body.String()
	}
	path := "/previews/" + p.ID
	if !strings.Contains(getPage("/previews", "", 200), path) {
		t.Fatal("missing list entry")
	}
	page := getPage(path, "", 200)
	asset := path + "/assets/1/chart.png"
	for _, part := range []string{"Temporary", "<table>", "language-mermaid", asset, "preview.js", "<time datetime="} {
		if !strings.Contains(page, part) {
			t.Errorf("missing %s", part)
		}
	}
	for _, part := range []string{"<script>", "invalid.example", "other.png", "<aside>", "Change history", "Backlinks"} {
		if strings.Contains(page, part) {
			t.Errorf("unexpected %s", part)
		}
	}
	getPage(path, p.ETag(), 304)
	if b := getPage(asset, "", 200); base64.StdEncoding.EncodeToString([]byte(b)) != testutil.PreviewPNG {
		t.Fatal("wrong image")
	}
	getPage(path+"/assets/1/unknown.png", "", 404)
	getPage(path+"/assets/1/..%2Fsecret.png", "", 404)
	now = p.Expires
	getPage(asset, "", 410)
	if b := getPage(path, p.ETag(), 410); !strings.Contains(b, "expired or was removed") || strings.Contains(b, "RSK-999") {
		t.Fatal("missing expiry notice")
	}
}

func TestPreviewLinkDestinations(t *testing.T) {
	src := []byte("## Here\n\n[local](#here) [site](https://example.org/p?q=1&amp;x=2#here) <http://example.org/>\n\n" +
		"[**File**](../note.md)[Empty]()[Hostless](https:///missing)[Port](http://example.org:99999) " +
		"[Bad](https://example.org/%ZZ) [Relative](//example.org) [Script](javascript:alert%281%29) " +
		"<javascript:alert(1)> <user@example.org>")
	v := &webPage{Preview: &previewPage{}}
	if err := new(Reader).markdownFragment(v, src, "q1-"); err != nil {
		t.Fatal(err)
	}
	body := string(v.Body)
	for _, want := range []string{`href="#q1-here"`, `href="https://example.org/p?q=1&amp;x=2#here"`, `href="http://example.org/"`,
		"<strong>File</strong>EmptyHostlessPort", "Bad Relative Script", "user@example.org"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	if strings.Count(body, "<a ") != 3 || strings.Count(body, `target="_blank"`) != 2 || strings.Count(body, `rel="noopener noreferrer"`) != 2 {
		t.Fatal(body)
	}
}
