package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"
)

func HasSource(d Doc, body string) bool {
	return TextFormat(d.Path) && (body != "" || d.Bytes == 0)
}

type Heading struct {
	Name  string `json:"name"`
	Line  int    `json:"line"`
	Level int    `json:"level"`
}

type Link struct {
	Target   string `json:"target"`
	Line     int    `json:"line"`
	Fragment string `json:"fragment,omitempty"`
	External bool   `json:"external,omitempty"`
	Hint     bool   `json:"hint,omitempty"`
}

type Doc struct {
	AttachmentTo string            `json:"attachment_to,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
	Path         string            `json:"path"`
	Hash         string            `json:"hash"`
	Bytes        int64             `json:"bytes"`
	Version      string            `json:"version,omitempty"`
	Title        string            `json:"title,omitempty"`
	Type         string            `json:"type,omitempty"`
	ID           string            `json:"id,omitempty"`
	Status       string            `json:"status,omitempty"`
	Container    string            `json:"container,omitempty"`
	Fields       map[string]any    `json:"fields,omitempty"`
	Headings     []Heading         `json:"headings,omitempty"`
	Links        []Link            `json:"links,omitempty"`
	Claims       []string          `json:"claims,omitempty"`
	Problem      string            `json:"problem,omitempty"`
}

func (d Doc) IndexPath() string {
	if d.Container != "" {
		return ".projmo/index/fallback/" + d.Container + "/" + d.Path + ".json"
	}
	if d.ID != "" {
		return ".projmo/index/" + d.Type + "/" + d.ID + ".json"
	}
	return ".projmo/index/" + d.Type + "/" + d.Path + ".json"
}

func (d Doc) Markdown() bool { return strings.EqualFold(path.Ext(d.Path), ".md") }

func (d Doc) MatchesSection(f string) bool {
	for _, h := range d.Headings {
		if strings.EqualFold(h.Name, f) || Slug(h.Name) == f {
			return true
		}
	}
	return false
}

var punctuation = regexp.MustCompile(`[^\pL\pN _-]`)

func Slug(s string) string {
	return strings.ReplaceAll(punctuation.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), ""), " ", "-")
}

var FrontMatter = regexp.MustCompile(`(?s)^---\r?\n(.*?)\r?\n---[ \t]*(?:\r?\n|$)`)

var localHint = regexp.MustCompile("`((?:\\.\\./|/|var/)[^`\\n]+)`")

var embedded = regexp.MustCompile(`(?i)(?:src|href)=["']([^"']+)["']`)

func (d *Doc) addLink(raw string, line int, hint bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	if u.Scheme != "" && u.Scheme != "file" || u.Host != "" {
		return
	}
	target := d.Path
	if u.Path != "" {
		target = path.Join(path.Dir(d.Path), u.Path)
	}
	outside := path.IsAbs(u.Path) || u.Scheme == "file" || !Source(target) || strings.HasPrefix(raw, "var/") && hint
	if outside {
		target = raw
	}
	l := Link{target, line, u.Fragment, outside, hint}
	if !slices.Contains(d.Links, l) {
		d.Links = append(d.Links, l)
	}
}

func Parse(p string, b []byte) Doc {
	d := Doc{Path: p, Hash: Hash(b), Bytes: int64(len(b))}
	if !d.Markdown() {
		return d
	}
	src := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	d.Claims = slices.Compact(slices.Sorted(slices.Values(ClaimPattern.FindAllString(string(src), -1))))
	offset := 0
	if bytes.HasPrefix(src, []byte("---\n")) {
		m := FrontMatter.FindSubmatch(src)
		if m == nil {
			d.Problem = "unterminated front matter"
		} else {
			if err := yaml.Unmarshal(m[1], &d.Fields); err != nil {
				d.Fields = nil
				d.Problem = err.Error()
			}
			if clean, err := json.Marshal(d.Fields); err != nil {
				d.Fields = nil
				d.Problem = "front matter cannot be represented as JSON"
			} else {
				d.Fields = nil
				_ = json.Unmarshal(clean, &d.Fields)
			}
			d.ID, _ = d.Fields["id"].(string)
			d.Type, _ = d.Fields["type"].(string)
			d.Status, _ = d.Fields["status"].(string)
			offset = bytes.Count(m[0], []byte("\n"))
			src = src[len(m[0]):]
		}
	}
	starts := []int{0}
	for i, c := range src {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	lineAt := func(pos int) int { i, _ := slices.BinarySearch(starts, pos+1); return offset + i }
	tree := goldmark.DefaultParser().Parse(text.NewReader(src))
	ast.Walk(tree, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.Heading:
			if t.Lines().Len() > 0 {
				name := string(t.Text(src))
				d.Headings = append(d.Headings, Heading{name, lineAt(t.Lines().At(0).Start), t.Level})
				if d.Title == "" && t.Level == 1 {
					d.Title = name
				}
			}
		case *ast.Link, *ast.Image:
			var target string
			if l, ok := t.(*ast.Link); ok {
				target = string(l.Destination)
			} else {
				target = string(t.(*ast.Image).Destination)
			}
			line := offset + 1
			for a := n.Parent(); a != nil; a = a.Parent() {
				if a.Type() == ast.TypeBlock && a.Lines().Len() > 0 {
					line = lineAt(a.Lines().At(0).Start)
					break
				}
			}
			if txt, ok := n.FirstChild().(*ast.Text); ok {
				line = lineAt(txt.Segment.Start)
			}
			d.addLink(target, line, false)
		}
		return ast.WalkContinue, nil
	})
	for _, re := range []*regexp.Regexp{localHint, embedded} {
		for _, m := range re.FindAllSubmatchIndex(src, -1) {
			d.addLink(string(src[m[2]:m[3]]), lineAt(m[0]), re == localHint)
		}
	}
	if d.Title == "" {
		d.Title = path.Base(p)
	}
	return d
}

func ArtifactDoc(p string, r io.Reader) (Doc, string, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	return Doc{Path: p, Hash: fmt.Sprintf("%x", h.Sum(nil)), Bytes: n}, "", err
}

const MaxSourceBytes = 2 << 20

func TextFormat(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case "", ".txt", ".json", ".yaml", ".yml", ".html", ".htm", ".log", ".csv", ".xml", ".toml", ".jsonl":
		return true
	}
	return false
}

var ClaimPattern = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9_-]*-[0-9]+\b`)

func ImageType(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	}
	return ""
}
