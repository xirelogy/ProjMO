package engine

import (
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"projmo/internal/document"
)

func (e *Engine) readObserved(p string) (document.Doc, string, error) {
	f, err := e.Root.Open(p)
	if err != nil {
		return document.Doc{}, "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return document.Doc{}, "", err
	}
	if !info.Mode().IsRegular() {
		return document.Doc{}, "", fmt.Errorf("nonregular file %s", p)
	}
	if !strings.EqualFold(path.Ext(p), ".md") {
		if info.Size() <= document.MaxSourceBytes && document.TextFormat(p) {
			b, err := io.ReadAll(io.LimitReader(f, document.MaxSourceBytes+1))
			if err != nil {
				return document.Doc{}, "", err
			}
			if len(b) <= document.MaxSourceBytes && utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 {
				return document.Parse(p, b), string(b), nil
			}
			return document.ArtifactDoc(p, io.MultiReader(bytes.NewReader(b), f))
		}
		return document.ArtifactDoc(p, f)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return document.Doc{}, "", err
	}
	return document.Parse(p, b), string(b), nil
}
