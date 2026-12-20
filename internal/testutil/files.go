package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func Require(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func Fixture(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return t.TempDir()
}

func Put(t *testing.T, dir, p, body string) {
	t.Helper()
	file := filepath.Join(dir, p)
	Require(t, os.MkdirAll(filepath.Dir(file), 0755))
	Require(t, os.WriteFile(file, []byte(body), 0644))
}

func Get(t *testing.T, dir, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, p))
	Require(t, err)
	return b
}
