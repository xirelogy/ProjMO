package engine_test

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/testutil"
)

func TestPreviewDoesNotChangePMO(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["risk"] = catalog.Definition{Path: "risks/{slug}.md", ID: &catalog.Number{Prefix: "RSK", Digits: 3}}
	testutil.Require(t, e.SaveConfig(cfg))
	testutil.Put(t, root, "README.md", "# Register")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "start", Reason: "Create register", Changes: []engine.Change{{Path: "README.md"}}})
	snapshot := func() map[string]any {
		files := map[string]any{}
		testutil.Require(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				files[p] = fmt.Sprint(document.Hash(b), info.ModTime())
			}
			return nil
		}))
		check, err := e.Run(true, func() (map[string]any, error) { return e.Check(false) })
		testutil.Require(t, err)
		return map[string]any{"files": files, "check": check, "search": testutil.Call(t, e, e.Search, engine.SearchArgs{}), "import": testutil.Call(t, e, e.ImportPMO, engine.ImportArgs{Action: "preview"})}
	}
	before := snapshot()
	s := testutil.PreviewStore(t, root)
	p, err := s.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("preview changed PMO")
	}
	testutil.Require(t, s.Remove(p.ID))
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("removal changed PMO")
	}
	if r := testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Request: "next", Type: "risk", Title: "Example"}); r["id"] != "RSK-001" {
		t.Fatal(r)
	}
}

func TestKeepPreviewAsDesignNote(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	cfg := catalog.Initial()
	cfg.Types["design"] = catalog.Definition{Path: "design/{slug}.md", Required: []string{"type"}}
	testutil.Require(t, e.SaveConfig(cfg))
	s := testutil.PreviewStore(t, root)
	a := testutil.PreviewExample()
	p, err := s.Publish("", 0, a)
	testutil.Require(t, err)
	guide := testutil.Call(t, e, e.Guide, catalog.GuideArgs{Type: "design", Title: a.Title})
	note := guide["path"].(string)
	const image = "evidence/chart.png"
	testutil.Put(t, root, note, "---\ntype: unknown\n---\n# Example")
	req := engine.ReportArgs{Request: "save", Reason: "Keep the approved discussion as a design note", Changes: []engine.Change{{Path: note}, {Path: image}}}
	if _, err := e.Run(true, func() (map[string]any, error) { return e.Report(req) }); err == nil {
		t.Fatal("invalid report succeeded")
	}
	if _, _, err := s.Load(p.ID, ""); err != nil {
		t.Fatal("failure lost preview", err)
	}
	testutil.Put(t, root, note, guide["template"].(string)+"\n"+strings.ReplaceAll(a.Markdown, "(chart.png)", "(../"+image+")"))
	b, err := base64.StdEncoding.DecodeString(a.Assets["chart.png"])
	testutil.Require(t, err)
	testutil.Put(t, root, image, string(b))
	testutil.Call(t, e, e.Report, req)
	testutil.Require(t, s.Remove(p.ID))
	detached := t.TempDir()
	testutil.Require(t, os.CopyFS(detached, os.DirFS(root)))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	fresh := testutil.Engine(t, detached)
	if !strings.Contains(testutil.Call(t, fresh, fresh.Read, engine.ReadArgs{Path: note})["text"].(string), "RSK-999") {
		t.Fatal("lost note")
	}
	if string(testutil.Get(t, detached, image)) != string(b) || len(testutil.Call(t, fresh, fresh.Related, engine.PathArgs{Path: image})["backlinks"].([]map[string]any)) != 1 {
		t.Fatal("lost attachment")
	}
	h := testutil.Call(t, fresh, fresh.History, engine.PathArgs{Path: note})
	if !strings.Contains(string(document.Encode(h)), req.Reason) {
		t.Fatal("missing acceptance reason")
	}
}
