package cli

import (
	"os"
	"path/filepath"
	"testing"

	"projmo/internal/release"
	"projmo/internal/testutil"
)

func TestLocalReleases(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	original := release.Version
	t.Cleanup(func() { release.Version = original })
	launcher := filepath.Join(home, ".local/bin/projmo")
	store := filepath.Join(home, ".local/share/projmo/versions")
	wantActive := func(v string) {
		t.Helper()
		path, err := filepath.EvalSymlinks(launcher)
		testutil.Require(t, err)
		if path != filepath.Join(store, v, "projmo") {
			t.Fatalf("active release %s, want %s", path, v)
		}
	}
	release.Version = "0.1.0-dev"
	if Run([]string{"install"}) == nil {
		t.Fatal("installed a development build")
	}
	release.Version = "0.1.0"
	testutil.Put(t, home, ".local/bin/projmo", "keep me")
	if Run([]string{"install"}) == nil || string(testutil.Get(t, home, ".local/bin/projmo")) != "keep me" {
		t.Fatal("replaced another program")
	}
	testutil.Require(t, os.Remove(launcher))
	testutil.Require(t, Run([]string{"install"}))
	testutil.Require(t, Run([]string{"install"}))
	wantActive("0.1.0")
	first := filepath.Join(store, "0.1.0")
	testutil.Put(t, home, "different", "new content")
	if release.Install(filepath.Join(home, "different"), first) == nil {
		t.Fatal("overwrote installed version")
	}
	release.Version = "0.1.1"
	testutil.Require(t, Run([]string{"install"}))
	wantActive("0.1.1")
	testutil.Require(t, Run([]string{"use", "0.1.0"}))
	wantActive("0.1.0")
	testutil.Put(t, store, "0.1.1/projmo", "damaged")
	for _, bad := range []string{"../0.1.0", "0.1.1", "0.1.2", "", "01.2.3"} {
		if Run([]string{"use", bad}) == nil {
			t.Fatalf("activated %q", bad)
		}
		wantActive("0.1.0")
	}
}
