package engine_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/preview"
	"projmo/internal/storage"
	"projmo/internal/testutil"
)

func TestPortableRecovery(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, cli.Run([]string{"init", "--root", root}))
	e := testutil.Engine(t, root)
	risk := catalog.Definition{Root: "risks/", ID: &catalog.Number{Prefix: "RSK", Digits: 3}}
	testutil.Call(t, e, e.Catalog, engine.CatalogArgs{Action: "add", Kind: "type", Key: "risk", Definition: &risk})
	reserve := engine.ReserveArgs{Type: "risk", Title: "Plan", Request: "reserve"}
	receipt := testutil.Call(t, e, e.Reserve, reserve)
	const target = "inbox/long-name-for-shared-target.md"
	p := receipt["path"].(string)
	testutil.Put(t, root, target, "# Origin\n")
	testutil.Put(t, root, p, receipt["template"].(string)+strings.Repeat("[ref](../"+target+")\n", 4)+"## RSK-010\n")
	a := engine.ReportArgs{Request: "adopt", Reason: "record", Changes: []engine.Change{{Path: target}, {Path: p, Reservation: receipt["reservation"].(string)}}}
	result := testutil.Call(t, e, e.Report, a)
	const moved = "inbox/folder/new.md"
	testutil.Require(t, os.MkdirAll(filepath.Join(root, "inbox/folder"), 0755))
	testutil.Require(t, e.Root.Rename(target, moved))
	testutil.Put(t, root, p, receipt["template"].(string)+"[different](../"+moved+")\n")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "move", Reason: "sort", Changes: []engine.Change{{Path: moved, OldPath: target, Base: "v1"}, {Path: p, Base: "v1"}}})
	history := document.Encode(e.Events)
	if b := testutil.Get(t, root, ".projmo/events/000000000002.jsonl"); bytes.Count(b, []byte(target)) != 2 || !bytes.Contains(b, []byte(`["T",1,`)) {
		t.Fatal(string(b))
	}
	if b := testutil.Get(t, root, ".projmo/events/000000000003.jsonl"); bytes.Contains(b, []byte(target)) || !bytes.Contains(b, []byte(`"move"`)) {
		t.Fatal(string(b))
	}
	if _, err := e.Root.Lstat(storage.IndexRoot); !os.IsNotExist(err) {
		t.Fatal("legacy tree generated")
	}
	store := testutil.PreviewStore(t, root)
	if !strings.HasPrefix(store.Root.Name(), filepath.Join(root, storage.LiveDir)) {
		t.Fatal(store.Root.Name())
	}
	_, err := store.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	testutil.Require(t, e.Root.Rename(storage.LiveDir, ".old"))
	testutil.Put(t, root, p, "# Pending quartz")
	testutil.Require(t, e.Root.Remove(moved))
	testutil.Put(t, root, "notes.md", "# New")
	testutil.Require(t, cli.Run([]string{"check", "--root", root}))
	if _, err = e.Root.Lstat(storage.LiveDir); !os.IsNotExist(err) {
		t.Fatal("check wrote cache")
	}
	for _, client := range []*engine.Engine{testutil.Engine(t, root), e} {
		rows := testutil.Call(t, client, client.Search, engine.SearchArgs{Query: "quartz"})["results"].([]map[string]any)
		if client.Memory || len(rows) != 1 || client.State(p) != "changed" || client.State(moved) != "missing" || client.State("notes.md") != "unregistered" {
			t.Fatal(client.Status())
		}
		if !engine.EquivalentJSON(history, client.Events) || !bytes.Equal(document.Encode(result), document.Encode(testutil.Call(t, client, client.Report, a))) || !engine.EquivalentJSON(document.Encode(receipt), testutil.Call(t, client, client.Reserve, reserve)) {
			t.Fatal("replay changed history or retry")
		}
	}
	if rows, err := testutil.PreviewStore(t, root).List(); err != nil || len(rows) != 0 {
		t.Fatal("recovered temporary preview")
	}
	if testutil.Call(t, e, e.Reserve, engine.ReserveArgs{Type: "risk", Title: "Two", Request: "next"})["id"] != "RSK-002" {
		t.Fatal("lost sequence")
	}
}

func TestLegacyPruneAndUpgrade(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	testutil.Require(t, e.SaveConfig(catalog.Initial()))
	const p = "inbox/a/b/x.md"
	const q = "inbox/a/b/y.md"
	testutil.Put(t, root, p, "# X")
	testutil.Put(t, root, q, "# Y")
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "1", Reason: "adopt", Changes: []engine.Change{{Path: p}, {Path: q}}})
	const dir = ".projmo/index/fallback/inbox/inbox/a"
	testutil.Require(t, e.Root.Rename(p, "inbox/x.md"))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "2", Reason: "move", Changes: []engine.Change{{Path: "inbox/x.md", OldPath: p}}})
	if _, err := e.Root.Stat(dir); err != nil {
		t.Fatal(err)
	}
	testutil.Require(t, e.Root.Remove(q))
	testutil.Call(t, e, e.Report, engine.ReportArgs{Request: "3", Reason: "remove", Changes: []engine.Change{{Path: q, Delete: true}}})
	if _, err := e.Root.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("uncleared parents")
	}
	testutil.Require(t, e.Root.MkdirAll(storage.IndexRoot+"/unused/a/b", 0755))
	testutil.Put(t, root, storage.IndexRoot+"/keep/unknown.json", "{}")
	testutil.Put(t, root, storage.IndexRoot+"/keep/other", "other")
	outside := t.TempDir()
	testutil.Require(t, e.Root.Symlink(outside, storage.IndexRoot+"/link"))
	testutil.Call(t, e, e.Check, false)
	_, err := e.Root.Stat(storage.IndexRoot + "/unused/a/b")
	testutil.Require(t, err)
	for range 2 {
		testutil.Call(t, e, e.Check, true)
	}
	if _, err := e.Root.Stat(storage.IndexRoot + "/unused"); !os.IsNotExist(err) {
		t.Fatal("missed old branches")
	}
	history := document.Encode(e.Events)
	// Stop after staging the first event. A mismatched staged entry must block cutover.
	first, err := (&engine.Engine{}).LogBytes(e.Events[0])
	testutil.Require(t, err)
	testutil.Put(t, root, ".projmo/events/000000000001.jsonl", string(first))
	const conflict = ".projmo/events/000000000002.jsonl"
	testutil.Put(t, root, conflict, "different")
	if _, err = e.Upgrade(); err == nil || e.Portable {
		t.Fatal("accepted divergent history")
	}
	testutil.Require(t, e.Root.Remove(conflict))
	prior := testutil.Get(t, root, ".projmo/events/000000000001.json")
	session := engine.Session{ID: "import", Exclusions: map[string]string{"draft.md": "deferred"}, Originals: map[string]string{"draft.md": "hash"}}
	testutil.Put(t, root, engine.SessionPath, string(document.Encode(session)))
	testutil.Require(t, cli.Run([]string{"upgrade", "--root", root}))
	// Resume after the selector changed but cleanup was incomplete.
	testutil.Put(t, root, ".projmo/events/000000000001.json", string(prior))
	testutil.Require(t, cli.Run([]string{"upgrade", "--root", root}))
	other := testutil.Engine(t, root)
	restored, err := other.Session()
	testutil.Require(t, err)
	if !bytes.Equal(document.Encode(session), document.Encode(restored)) || bytes.Count(testutil.Get(t, root, engine.SessionPath), []byte("\n")) < 4 {
		t.Fatal("lost import inventory")
	}
	testutil.Call(t, other, other.Check, true)
	if !bytes.Equal(history, document.Encode(other.Events)) || !other.Portable {
		t.Fatal("migration changed history")
	}
	for _, name := range []string{"/keep/other", "/keep/unknown.json", "/link"} {
		_, err = e.Root.Lstat(storage.IndexRoot + name)
		testutil.Require(t, err)
	}
	if _, err = e.Root.Stat(".projmo/events/000000000001.json"); !os.IsNotExist(err) {
		t.Fatal("incomplete cleanup")
	}
	testutil.Put(t, root, conflict, string(testutil.Get(t, root, conflict))+"junk")
	if err = cli.Run([]string{"check", "--root", root}); err == nil {
		t.Fatal("accepted damaged log")
	}
}

func TestLiveIsolation(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Put(t, root, storage.IgnoreFile, "# preserve\n*.tmp")
	testutil.Require(t, cli.Run([]string{"init", "--root", root}))
	if b := string(testutil.Get(t, root, storage.IgnoreFile)); b != "# preserve\n*.tmp\n/.live/\n" {
		t.Fatal(b)
	}
	if _, err := exec.LookPath("git"); err == nil {
		for _, args := range [][]string{{"init", "-q"}, {"check-ignore", "-q", storage.LiveDir + "/index-v2.sqlite"}, {"check-ignore", "-q", storage.LiveDir + "/previews/1.json"}} {
			c := exec.Command("git", args...)
			c.Dir = root
			if b, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%v %s %v", args, b, err)
			}
		}
	}
	if _, err := exec.LookPath("git"); err == nil {
		testutil.Put(t, root, storage.LiveDir+"/forced", "forced")
		c := exec.Command("git", "add", "-f", storage.LiveDir+"/forced")
		c.Dir = root
		testutil.Require(t, c.Run())
		if !storage.TrackedLive(root) {
			t.Fatal("missed force-added local file")
		}
	}
	e := testutil.Engine(t, root)
	testutil.Require(t, e.Root.Rename(storage.LiveDir, ".cache-old"))
	target := t.TempDir()
	testutil.Require(t, e.Root.Symlink(target, storage.LiveDir))
	testutil.Call(t, e, e.Check, true)
	if !e.Memory || len(e.Status()["warnings"].([]string)) == 0 {
		t.Fatal("expected safe fallback")
	}
	if _, err := preview.Open(root); err == nil {
		t.Fatal("unsafe previews")
	}
	entries, err := os.ReadDir(target)
	testutil.Require(t, err)
	if len(entries) > 0 {
		t.Fatal("followed link")
	}
}

func TestPortableCatalogReplay(t *testing.T) {
	e, root, a := catalogFixture(t)
	testutil.Require(t, cli.Run([]string{"upgrade", "--root", root}))
	applyCatalog(t, e, a)
	fresh := testutil.Engine(t, root)
	testutil.Call(t, fresh, fresh.Check, false)
	if !engine.EquivalentJSON(document.Encode(e.Events), fresh.Events) || !bytes.Equal(document.Encode(e.Accepted), document.Encode(fresh.Accepted)) {
		t.Fatal("lost catalog transition")
	}
	if _, err := fresh.Root.Stat(storage.IndexRoot); !os.IsNotExist(err) {
		t.Fatal("recreated legacy tree")
	}
}
