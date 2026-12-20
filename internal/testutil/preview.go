package testutil

import (
	"testing"

	"projmo/internal/preview"
)

const PreviewPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func PreviewExample() preview.PreviewContent {
	return preview.PreviewContent{Title: "Example", Markdown: "![Chart](chart.png)\n\nRSK-999", Assets: map[string]string{"chart.png": PreviewPNG}}
}

func PreviewStore(t *testing.T, project string) *preview.Store {
	t.Helper()
	s, err := preview.Open(project)
	Require(t, err)
	t.Cleanup(func() { s.Root.Close() })
	return s
}
