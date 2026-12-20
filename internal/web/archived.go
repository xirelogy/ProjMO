package web

import (
	"html"
	"io"
	"net/http"
	"path"
	"strings"

	xhtml "golang.org/x/net/html"

	"projmo/internal/document"
)

func htmlFile(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	return ext == ".html" || ext == ".htm"
}

// Build a standalone, opaque-origin reading copy from text and inert HTML
// elements only. No original attributes, URLs or raw markup reach the reader.
func (e *Reader) renderArchived(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/rendered/")
	var body string
	_, err := e.Run(false, func() (map[string]any, error) {
		d, ok := e.Observed[p]
		if !ok || !document.Source(p) || !htmlFile(p) || e.SafeDirectory(path.Dir(p)) != nil {
			return nil, errNotFound
		}
		var err error
		body, err = e.Body(p)
		if err != nil || !document.HasSource(d, body) {
			return nil, errNotFound
		}
		return nil, nil
	})
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, "<!doctype html><meta charset=utf-8><meta name=viewport content='width=device-width,initial-scale=1'><title>"+html.EscapeString(path.Base(p))+"</title><body>")
	z := xhtml.NewTokenizer(strings.NewReader(body))
	skip := false
	for {
		kind := z.Next()
		switch kind {
		case xhtml.ErrorToken:
			return
		case xhtml.TextToken:
			if !skip {
				io.WriteString(w, html.EscapeString(string(z.Text())))
			}
		case xhtml.StartTagToken, xhtml.EndTagToken, xhtml.SelfClosingTagToken:
			name, _ := z.TagName()
			switch tag := string(name); tag {
			case "script", "style", "title":
				skip = kind != xhtml.EndTagToken
			case "main", "article", "header", "footer", "section", "div", "span", "p", "br", "hr", "h1", "h2", "h3", "h4", "h5", "h6", "pre", "code", "b", "strong", "i", "em", "s", "u", "small", "sub", "sup", "blockquote", "ul", "ol", "li", "dl", "dt", "dd", "table", "caption", "thead", "tbody", "tfoot", "tr", "th", "td", "figure", "figcaption", "details", "summary":
				if kind == xhtml.EndTagToken {
					tag = "/" + tag
				}
				io.WriteString(w, "<"+tag+">")
			}
		}
	}
}
