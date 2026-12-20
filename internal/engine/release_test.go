package engine_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"projmo/internal/catalog"
	"projmo/internal/cli"
	"projmo/internal/document"
	"projmo/internal/engine"
	"projmo/internal/release"
	"projmo/internal/testutil"
)

func TestProjectCompatibility(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, cli.Run([]string{"init", "--root", root}))
	data := testutil.Get(t, root, catalog.ConfigFile)
	if !bytes.Contains(data, []byte("schema_version: 6\n")) {
		t.Fatal(string(data))
	}
	legacy := []byte("types: {}\nfallbacks:\n  inbox:\n    path: inbox/{slug}.md\n    default: true\n")
	testutil.Put(t, root, catalog.ConfigFile, string(legacy))
	e := testutil.Engine(t, root)
	m := testutil.Call(t, e, e.Check, false)
	if !m["managed"].(bool) || m["build"].(map[string]any)["version"] != release.Version || !bytes.Equal(testutil.Get(t, root, catalog.ConfigFile), legacy) {
		t.Fatal(m)
	}
	if m["project_schema"] != 1 || m["upgrade"] == nil {
		t.Fatal("unversioned catalog should have a schema 1 upgrade", m)
	}
	// An already running client must also refuse incompatible changes.
	future := "schema_version: 8\n" + string(legacy)
	testutil.Put(t, root, catalog.ConfigFile, future)
	if e.StartupUpgrade() != nil {
		t.Fatal("suggested migration for an unsupported schema")
	}
	_, err := e.Run(false, func() (map[string]any, error) { t.Fatal("allowed incompatible write"); return nil, nil })
	if err == nil || !strings.Contains(err.Error(), "unsupported PMO schema") || string(testutil.Get(t, root, catalog.ConfigFile)) != future {
		t.Fatal(err)
	}
}

func TestUpgradeAdvice(t *testing.T) {
	root := testutil.Fixture(t)
	e := testutil.Engine(t, root)
	status := testutil.Call(t, e, e.Check, false)
	if e.StartupUpgrade() != nil || status["upgrade"] != nil || status["project_schema"] != nil {
		t.Fatal(status)
	}
	for schema := 1; schema < catalog.PortableSchema; schema++ {
		body := fmt.Sprintf("schema_version: %d\nfallbacks:\n  inbox:\n    path: inbox/{slug}.md\n    default: true\n", schema)
		testutil.Put(t, root, catalog.ConfigFile, body)
		startup := e.StartupUpgrade()
		status := testutil.Call(t, e, e.Check, false)
		if startup == nil || startup.FromSchema != schema || startup.ToSchema != catalog.PortableSchema ||
			status["project_schema"] != schema || !bytes.Equal(document.Encode(status["upgrade"]), document.Encode(startup)) {
			t.Fatalf("schema %d, startup %v, check %v", schema, startup, status)
		}
		if string(testutil.Get(t, root, catalog.ConfigFile)) != body {
			t.Fatal("inspection changed catalog")
		}
	}
	testutil.Put(t, root, engine.PendingCatalog, "{}")
	if e.StartupUpgrade() != nil {
		t.Fatal("suggested upgrade with a pending catalog migration")
	}
	testutil.Require(t, e.Root.Remove(engine.PendingCatalog))
	testutil.Put(t, root, catalog.ConfigFile, "schema_version: bad\n")
	if e.StartupUpgrade() != nil {
		t.Fatal("suggested upgrade with an invalid catalog")
	}
}

func TestCacheSchemaIsolation(t *testing.T) {
	root := testutil.Fixture(t)
	testutil.Require(t, testutil.Engine(t, root).SaveConfig(catalog.Initial()))
	cache := filepath.Join(os.Getenv("XDG_CACHE_HOME"), "projmo", document.Hash([]byte(root)))
	testutil.Put(t, cache, "index.sqlite", "previous cache")
	testutil.Put(t, root, "record.md", "# Fresh cache")
	e := testutil.Engine(t, root)
	if len(testutil.Call(t, e, e.Search, engine.SearchArgs{Query: "Fresh"})["results"].([]map[string]any)) != 1 || e.Memory {
		t.Fatal("did not rebuild from source")
	}
	if _, err := os.Stat(filepath.Join(cache, "index-v2.sqlite")); err != nil {
		t.Fatal(err)
	}
	if string(testutil.Get(t, cache, "index.sqlite")) != "previous cache" {
		t.Fatal("changed previous cache")
	}
}
