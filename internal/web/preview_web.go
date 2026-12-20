package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"projmo/internal/document"
	"projmo/internal/preview"
)

//go:embed preview-assets/*
var previewAssets embed.FS

type previewPage struct {
	Interactive bool
	Items       []preview.Summary
	ListWarning string
	Item        preview.Info
	Message     string
}

func (e *Reader) servePreview(w http.ResponseWriter, r *http.Request) {
	// The ordinary reader remains read-only. This page additionally polls
	// the same origin and delegates diagram layout to an isolated frame.
	previewPolicy(w)
	if strings.HasPrefix(r.URL.Path, "/previews/static/") {
		servePreviewStatic(w, r)
		return
	}
	if r.URL.Path == "/previews/" {
		http.Redirect(w, r, "/previews", http.StatusFound)
		return
	}
	p := &previewPage{}
	v := webPage{Project: filepath.Base(e.Root.Name()), Preview: p}
	if v.Project == "pmo" {
		v.Project = filepath.Base(filepath.Dir(e.Root.Name()))
	}
	var err error
	if r.URL.Path == "/previews" {
		p.Items, err = e.previews.Active()
		if err != nil && len(p.Items) > 0 {
			p.ListWarning = "Some question previews are unavailable. Check the running readers and refresh."
			err = nil
		}
	} else {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/previews/"), "/")
		asset := len(parts) == 4 && parts[1] == "assets" && preview.AssetPattern.MatchString(parts[3])
		if !preview.IDPattern.MatchString(parts[0]) || (len(parts) != 1 && !asset) {
			http.NotFound(w, r)
			return
		}
		var body preview.Body
		var tag string
		if !asset {
			tag = r.Header.Get("If-None-Match")
		}
		p.Item, body, err = e.previews.Load(parts[0], tag)
		if err == nil {
			if asset {
				name := parts[3]
				data := body.Assets[name]
				if parts[2] != strconv.Itoa(p.Item.Revision) || len(data) == 0 || http.DetectContentType(data) != document.ImageType(name) {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", document.ImageType(name))
				w.Write(data)
				return
			}
			w.Header().Set("ETag", p.Item.ETag())
			if tag == p.Item.ETag() {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			v.PreviewImages = body.Assets
			err = e.renderMarkdown(&v, []byte(body.Markdown))
		}
	}
	code := http.StatusOK
	if errors.Is(err, preview.ErrGone) {
		code = http.StatusGone
		p.Item = preview.Info{}
		p.Message = "This preview has expired or was removed."
	} else if err != nil {
		code = http.StatusServiceUnavailable
		p.Item = preview.Info{}
		p.Message = "Previews are unavailable. Check the reader’s local storage."
	}
	var out bytes.Buffer
	if err := browser.Execute(&out, v); err != nil {
		http.Error(w, "Could not render this preview.", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	w.Write(out.Bytes())
}

func servePreviewStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/previews/static/")
	switch name {
	case "diagram.html":
		// Even a direct visit runs the renderer without same-origin privileges.
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case "questions.js", "preview.js", "diagram.js", "mermaid.js", "highlight.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case "mermaid.LICENSE", "highlight.LICENSE":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	default:
		http.NotFound(w, r)
		return
	}
	compressed := name == "mermaid.js" || name == "highlight.js"
	if compressed {
		name += ".gz"
	}
	data, err := previewAssets.ReadFile("preview-assets/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if compressed {
		w.Header().Set("Vary", "Accept-Encoding")
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			z, err := gzip.NewReader(bytes.NewReader(data))
			if err != nil {
				http.Error(w, "asset unavailable", 500)
				return
			}
			defer z.Close()
			io.Copy(w, z)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Write(data)
}

func previewPolicy(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; frame-src 'self'; img-src 'self' blob:; script-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
}
