package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"projmo/internal/preview"
)

type renderedQuestion struct {
	preview.Question
	Number int
	HTML   template.HTML
}

type discussion struct {
	preview.Feedback
	Intro   template.HTML
	Prompts []renderedQuestion
}

func replyTag(p preview.Session) string {
	return fmt.Sprintf(`"%s-%d-%d"`, p.ID, p.Revision, p.AnswerRevision)
}

// Only the empty shell is addressable without a link fragment. JavaScript
// sends its token in a header for the rendered content, images and replies.
func (e *Reader) serveQuestions(w http.ResponseWriter, r *http.Request) {
	previewPolicy(w)
	w.Header().Set("Referrer-Policy", "no-referrer")
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/previews/"), "/")
	id := parts[0]
	if !preview.QuestionID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	replies := len(parts) == 2 && parts[1] == "answers"
	write := r.Method == http.MethodPost && replies
	if !write && r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD")
		if replies {
			w.Header().Set("Allow", "GET, HEAD, POST")
		}
		http.Error(w, "Method not allowed", 405)
		return
	}
	if len(parts) == 1 {
		page := webPage{Project: filepath.Base(e.Root.Name()), Preview: &previewPage{Interactive: true, Item: preview.Info{ID: id}}}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browser.Execute(w, page)
		return
	}
	token := r.Header.Get("X-Preview-Token")
	if token == "" || (write && r.Header.Get("Origin") != "http://"+r.Host) {
		http.Error(w, "A local preview link is required", 403)
		return
	}
	if e.questions == nil {
		http.Error(w, "Preview unavailable", 410)
		return
	}
	if write {
		e.shareAnswers(w, r, id, token)
		return
	}
	p, err := e.questions.View(id, token)
	if err != nil {
		http.Error(w, "Preview unavailable", 410)
		return
	}
	if len(parts) == 4 && parts[1] == "assets" && parts[2] == fmt.Sprint(p.Revision) {
		img := p.Body.Assets[parts[3]]
		if len(img) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(img))
		w.Write(img)
		return
	}
	if !replies {
		http.NotFound(w, r)
		return
	}
	tag := replyTag(p)
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(304)
		return
	}
	v := webPage{Preview: &previewPage{Item: p.Info, Interactive: true}, PreviewImages: p.Body.Assets}
	d := discussion{Feedback: p.Feedback}
	render := func(src, prefix string) template.HTML {
		if err == nil {
			err = e.markdownFragment(&v, []byte(src), prefix)
		}
		return v.Body
	}
	d.Intro = render(p.Body.Markdown, "intro-")
	for i, q := range p.Questions {
		d.Prompts = append(d.Prompts, renderedQuestion{q, i + 1, render(q.Prompt, fmt.Sprintf("prompt-%d-", i+1))})
	}
	var out bytes.Buffer
	if err != nil || browser.ExecuteTemplate(&out, "discussion", d) != nil {
		http.Error(w, "Could not render questions", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(out.Bytes())
}

func (e *Reader) shareAnswers(w http.ResponseWriter, r *http.Request, id, token string) {
	if typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); typ != "application/json" {
		http.Error(w, "Expected JSON", 415)
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	sub := preview.Submission{AnswerRevision: -1}
	if dec.Decode(&sub) != nil || dec.Decode(new(any)) != io.EOF || sub.Revision <= 0 || sub.AnswerRevision < 0 {
		http.Error(w, "Invalid answer submission", 400)
		return
	}
	p, err := e.questions.Share(id, token, sub)
	switch {
	case errors.Is(err, preview.ErrConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, preview.ErrGone):
		http.Error(w, "Preview unavailable", 410)
	case err != nil:
		http.Error(w, err.Error(), 400)
	default:
		w.Header().Set("ETag", replyTag(p))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p.Progress)
	}
}
