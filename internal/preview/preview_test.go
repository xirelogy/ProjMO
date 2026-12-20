package preview_test

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"projmo/internal/preview"
	"projmo/internal/testutil"
)

func TestPreviewLifecycle(t *testing.T) {
	root := testutil.Fixture(t)
	first, second := testutil.PreviewStore(t, root), testutil.PreviewStore(t, root)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	first.Now = func() time.Time { return now }
	second.Now = first.Now
	p, err := first.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	if p.Revision != 1 || p.Expires.Sub(now) != 24*time.Hour {
		t.Fatal(p)
	}
	now = now.Add(time.Hour)
	other, err := second.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	r, err := second.List()
	testutil.Require(t, err)
	if len(r) != 2 || r[0].ID != other.ID || r[1] != p {
		t.Fatalf("list changed order or lifetime: %v", r)
	}
	lease, err := second.Advertise(54321)
	testutil.Require(t, err)
	if first.ReaderURL() != "http://127.0.0.1:54321" {
		t.Fatal("missing reader")
	}
	testutil.Require(t, lease.Close())
	if first.ReaderURL() != "" {
		t.Fatal("stale reader")
	}
	seconds := 30
	a := testutil.PreviewExample()
	a.TTL = &seconds
	a.Title = "New"
	got := make(chan error, 2)
	for _, s := range []*preview.Store{first, second} {
		go func() { _, err := s.Publish(p.ID, 1, a); got <- err }()
	}
	var successes int
	for range 2 {
		err := <-got
		if err == nil {
			successes++
		} else if !strings.Contains(err.Error(), "stale") {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatal("compare and replace was not atomic")
	}
	cur, body, err := first.Load(p.ID, "")
	testutil.Require(t, err)
	if cur.Revision != 2 || cur.Title != "New" || cur.Created != p.Created || cur.Expires.Sub(now) != 30*time.Second || len(body.Assets) != 1 {
		t.Fatal(cur)
	}
	now = cur.Expires
	if _, _, err := second.Load(p.ID, cur.ETag()); !errors.Is(err, preview.ErrGone) {
		t.Fatal("expired content available", err)
	}
	if _, err := first.Root.Lstat(p.ID + ".json"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("expired file remains")
	}
	if _, err := first.Publish(p.ID, 2, a); !errors.Is(err, preview.ErrGone) {
		t.Fatal("expired preview revived")
	}
	if _, _, err := first.Load(other.ID, ""); err != nil {
		t.Fatal(err)
	}
	now = other.Expires
	items, err := second.List()
	testutil.Require(t, err)
	if len(items) != 0 {
		t.Fatal(items)
	}
	if _, err := first.Root.Lstat(other.ID + ".json"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("sweep left expired files")
	}
}

func TestPreviewBoundary(t *testing.T) {
	root := testutil.Fixture(t)
	s := testutil.PreviewStore(t, root)
	a := testutil.PreviewExample()
	for _, name := range []string{"../chart.png", "/chart.png", "img/chart.png", `..\chart.png`, "chart.svg", "chart.jpeg", "chart.html"} {
		a.Assets = map[string]string{name: testutil.PreviewPNG}
		if _, err := s.Publish("", 0, a); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	a.Assets = map[string]string{"large.png": strings.Repeat("A", base64.StdEncoding.EncodedLen(4<<20)+1)}
	if _, err := s.Publish("", 0, a); err == nil {
		t.Fatal("oversized image accepted")
	}
	for _, ttl := range []int{-1, 0, preview.MaxPreviewTTL + 1} {
		a := testutil.PreviewExample()
		a.TTL = &ttl
		if _, err := s.Publish("", 0, a); err == nil {
			t.Fatal("invalid lifetime accepted")
		}
	}
	p, err := s.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	other := testutil.PreviewStore(t, t.TempDir())
	if _, _, err := other.Load(p.ID, ""); !errors.Is(err, preview.ErrGone) {
		t.Fatal("cross-project read")
	}
	testutil.Require(t, other.Remove(p.ID))
	if _, _, err := s.Load(p.ID, ""); err != nil {
		t.Fatal(err)
	}
	name := p.ID + ".json"
	testutil.Require(t, other.Root.Symlink(filepath.Join(s.Root.Name(), name), name))
	if _, _, err := other.Load(p.ID, ""); err == nil {
		t.Fatal("followed symlink")
	}
	if err := other.Remove(p.ID); err == nil {
		t.Fatal("accepted symlink")
	}
	if err := s.Remove("../bad"); err == nil {
		t.Fatal("accepted traversal")
	}
	testutil.Require(t, s.Remove(p.ID))
	testutil.Require(t, s.Remove(p.ID))
	if _, err := s.Root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("removal left data")
	}
	t.Setenv("XDG_CACHE_HOME", root)
	if _, err := preview.Open(root); err == nil {
		t.Fatal("allowed cache in PMO")
	}
}

func TestPreviewCleanupOnRestart(t *testing.T) {
	root := testutil.Fixture(t)

	first := testutil.PreviewStore(t, root)
	first.Now = func() time.Time { return time.Now().Add(-48 * time.Hour) }
	p, err := first.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	other := testutil.PreviewStore(t, t.TempDir())
	other.Now = first.Now
	foreign, err := other.Publish("", 0, testutil.PreviewExample())
	testutil.Require(t, err)
	_, stop := preview.Start(root)
	defer stop()
	if _, err := first.Root.Lstat(p.ID + ".json"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("expired data survived restart")
	}
	if _, err := other.Root.Lstat(foreign.ID + ".json"); err != nil {
		t.Fatal("startup swept another project's cache", err)
	}
}
