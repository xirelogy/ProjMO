package engine

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fsnotify/fsnotify"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/planning"
	"projmo/internal/release"
	"projmo/internal/storage"
)

// Invalidate requests a rescan on the next operation.
func (e *Engine) Invalidate() { e.dirty.Store(true) }

// Body returns the text captured during the current scan.
func (e *Engine) Body(p string) (string, error) {
	var b string
	err := e.db.QueryRow("SELECT body FROM search WHERE path=?", p).Scan(&b)
	return b, err
}

// Engine coordinates one PMO. Use Run or RunWithPlan for each operation.
// Treat the catalog, inventory and history as read-only during queries.
// Only the reporting, migration and reservation paths can accept changes.
type Engine struct {
	storage.Store
	inspect  bool
	livePath string
	liveInfo os.FileInfo

	Memory bool
	mu     sync.Mutex

	db      *sql.DB
	watch   *fsnotify.Watcher
	dirty   atomic.Bool
	Config  catalog.Config
	Managed bool
	schema  int // Stored version can exceed the minimum required by the catalog.

	Observed map[string]document.Doc
	Warnings []string
	ready    bool
}

func Open(folder string) (*Engine, error) { return OpenFor(folder, false) }

func OpenFor(folder string, inspect bool) (*Engine, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	e := &Engine{Store: storage.Store{Files: storage.Files{Root: root}}, inspect: inspect}
	ok := false
	defer func() {
		if !ok {
			e.Close()
		}
	}()
	e.Dir, err = root.Open(".")
	if err != nil {
		return nil, err
	}
	// Restricted agent environments may have a read-only home. The same
	// schema can run in memory because the durable state is in the PMO.
	if err = e.connectDB(":memory:"); err != nil {
		return nil, err
	}
	e.watch, _ = fsnotify.NewWatcher()
	if e.watch != nil {
		go e.listen()
	}
	ok = true
	return e, nil
}

func (e *Engine) Close() {
	if e.watch != nil {
		e.watch.Close()
	}
	if e.db != nil {
		e.db.Close()
	}
	if e.Dir != nil {
		e.Dir.Close()
	}
	e.Root.Close()
}

func (e *Engine) listen() {
	for {
		select {
		case ev, ok := <-e.watch.Events:
			if !ok {
				return
			}
			if !strings.HasPrefix(filepath.Base(ev.Name), ".") {
				e.dirty.Store(true)
			}
		case _, ok := <-e.watch.Errors:
			if !ok {
				return
			}
			e.dirty.Store(true)
		}
	}
}

// A directory lock is shared by CLI processes and MCP sessions on this root.
func (e *Engine) Run(force bool, fn func() (map[string]any, error)) (map[string]any, error) {
	return e.RunWithPlan(force, "", fn)
}

func (e *Engine) RunWithPlan(force bool, plan string, fn func() (map[string]any, error)) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fd := int(e.Dir.Fd())
	if err := unix.Flock(fd, unix.LOCK_EX); err != nil {
		return nil, err
	}
	defer unix.Flock(fd, unix.LOCK_UN)
	if _, err := e.Root.Lstat(PendingCatalog); err == nil {
		if plan == "" {
			return nil, errors.New("unfinished catalog migration: retry the original catalog apply with its plan_id")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := e.loadConfig(); err != nil {
		return nil, err
	}
	if err := e.LoadEvents(force); err != nil {
		return nil, err
	}
	if !e.inspect && e.Managed {
		if err := e.refreshCache(); err != nil {
			return nil, err
		}
	}
	if dirty := e.dirty.Swap(false); force || dirty || !e.ready || e.watch == nil {
		if err := e.Scan(force); err != nil {
			e.ready = false
			return nil, err
		}
	}

	return fn()
}

func (e *Engine) Scan(full bool, refresh ...string) error {
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type cached struct {
		stamp, size int64
		doc         document.Doc
	}
	cache := map[string]cached{}
	rows, err := tx.Query("SELECT path,mtime,size,doc FROM files")
	if err != nil {
		return err
	}
	for rows.Next() {
		var p, s string
		var f cached
		if err = rows.Scan(&p, &f.stamp, &f.size, &s); err != nil {
			rows.Close()
			return err
		}
		if json.Unmarshal([]byte(s), &f.doc) != nil {
			f.stamp = -1
		}
		cache[p] = f
	}
	if err = rows.Err(); err != nil {
		return err
	}
	next := map[string]document.Doc{}
	e.Warnings = nil
	err = fs.WalkDir(e.Root.FS(), ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "." && !document.Source(p) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if e.watch != nil {
				if err := e.watch.Add(filepath.Join(e.Root.Name(), p)); err != nil {
					e.Warnings = append(e.Warnings, "watch failed: "+p)
					e.dirty.Store(true)
				}
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			e.Warnings = append(e.Warnings, "skipped symlink or special file: "+p)
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		old, exists := cache[p]
		delete(cache, p)
		stamp := info.ModTime().UnixNano()
		if exists && !full && !slices.Contains(refresh, p) && old.stamp == stamp && old.size == info.Size() {
			next[p] = old.doc
			return nil
		}
		d, body, err := e.readObserved(p)
		if err != nil {
			return err
		}
		next[p] = d
		if exists && old.stamp == stamp && bytes.Equal(document.Encode(old.doc), document.Encode(d)) {
			return nil
		}
		if _, err = tx.Exec("INSERT OR REPLACE INTO files VALUES(?,?,?,?)", p, stamp, d.Bytes, string(document.Encode(d))); err != nil {
			return err
		}
		if exists {
			if _, err = tx.Exec("DELETE FROM search WHERE path=?", p); err != nil {
				return err
			}
		}
		title := d.Title
		if !d.Markdown() {
			title = filepath.Base(p)
		}
		_, err = tx.Exec("INSERT INTO search VALUES(?,?,?)", p, title, body)
		return err
	})
	if err != nil {
		return err
	}
	for p := range cache {
		if _, err = tx.Exec("DELETE FROM files WHERE path=?", p); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM search WHERE path=?", p); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	e.Observed = next
	e.ready = true
	return nil
}

func (e *Engine) State(p string) string {
	d, ok := e.Observed[p]
	if !ok {
		return "missing"
	}
	prev, ok := e.Accepted[p]
	if !ok {
		return "unregistered"
	}
	if d.Hash != prev.Hash {
		return "changed"
	}
	return "accepted"
}

func (e *Engine) Document(p string) document.Doc {
	if e.State(p) == "accepted" {
		return e.Accepted[p]
	}
	d := e.Observed[p]
	if old, ok := e.Accepted[p]; ok && d.Path != "" {
		d.Type, d.Container, d.AttachmentTo = old.Type, old.Container, old.AttachmentTo
		if old.ID != "" {
			d.ID = old.ID
		}
		if len(old.Metadata) > 0 && len(d.Fields) == 0 {
			d.Metadata, d.Fields, d.Status = old.Metadata, old.Fields, old.Status
			if old.Metadata["title"] != "" {
				d.Title = old.Title
			}
		}
	}
	return d
}

type Finding struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
	Line   int    `json:"line,omitempty"`
}

// An ID in a heading can identify either the owner or a supporting document.
// Only conflicting explicit front matter establishes a duplicate automatically.
func (e *Engine) Findings() []Finding {
	out := []Finding{}
	owners := map[string]string{}
	titles := map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(e.Observed)) {
		d := e.Observed[p]
		if s := e.State(p); s != "accepted" {
			out = append(out, Finding{p, s, "review and report_changes", 0})
		}
		if d.ID != "" {
			if prev := owners[numberKey(d.ID)]; prev != "" {
				out = append(out, Finding{p, "duplicate_id", d.ID + " also claimed by " + prev, 1})
			}
			owners[numberKey(d.ID)] = p
		} else if id := document.ClaimPattern.FindString(d.Title); id != "" && strings.HasPrefix(d.Title, id+" ") {
			if prev := titles[id]; prev != "" {
				out = append(out, Finding{p, "review_identity", id + " also heads " + prev, 1})
			} else {
				titles[id] = p
			}
		}
		if d.Problem != "" {
			out = append(out, Finding{p, "invalid_metadata", d.Problem, 1})
		}
		if err := e.Config.Types[d.Type].ValidatePriority(d); err != nil {
			out = append(out, Finding{p, "invalid_metadata", err.Error(), 1})
		}
		if d.ID != "" && e.Config.Types[d.Type].Task {
			if _, err := planning.ParseEffort(d, e.rangesEnabled()); err != nil {
				out = append(out, Finding{p, "invalid_metadata", err.Error(), 1})
			}
		}
		if _, ok := d.Fields["planned_date"]; ok && planning.PlannedDate(d) == "" {
			out = append(out, Finding{p, "invalid_metadata", "planned_date must be a calendar date in YYYY-MM-DD format", 1})
		}
		for _, l := range d.Links {
			k := ""
			if l.External {
				k = "external"
			} else if target, ok := e.Observed[l.Target]; !ok {
				k = "broken_link"
			} else if l.Fragment != "" && target.Markdown() && !target.MatchesSection(l.Fragment) {
				k = "check_anchor"
			}
			if k != "" {
				if l.Hint {
					k = "review_path"
				}
				detail := l.Target
				if l.Fragment != "" && !l.External {
					detail += "#" + l.Fragment
				}
				out = append(out, Finding{p, k, detail, l.Line})
			}
		}
	}
	for _, p := range slices.Sorted(maps.Keys(e.Accepted)) {
		if _, ok := e.Observed[p]; !ok {
			out = append(out, Finding{p, "missing", "restore or report move/deletion", 0})
		}
	}
	return out
}

func (e *Engine) Status() map[string]any {
	counts := map[string]int{}
	for p := range e.Observed {
		counts[e.State(p)]++
	}
	for p := range e.Accepted {
		if e.State(p) == "missing" {
			counts["missing"]++
		}
	}
	warnings := e.Warnings
	if e.Portable && !e.inspect && e.Memory {
		warnings = append(slices.Clone(warnings), storage.LiveWarning)
	}
	status := map[string]any{"build": release.Info(), "in_memory": e.Memory, "managed": e.Managed, "files": len(e.Observed), "states": counts, "events": len(e.Events), "warnings": warnings}
	if e.Managed {
		status["project_schema"] = e.schema
		if advice := upgradeAdvice(e.schema); advice != nil {
			status["upgrade"] = advice
		}
	}
	return status
}

func (e *Engine) RestoreMissingIndexes() error {
	if e.Portable {
		return nil
	}
	for _, d := range e.Accepted {
		if err := e.MetadataPath(d.IndexPath()); err != nil {
			return err
		}
		if _, err := e.Root.Lstat(d.IndexPath()); errors.Is(err, fs.ErrNotExist) {
			if err := e.Write(d.IndexPath(), append(document.Encode(d), '\n')); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) indexes(repair bool) ([]Finding, error) {
	if e.Portable {
		return nil, nil
	}
	if err := e.MetadataPath(storage.IndexRoot); err != nil {
		return nil, err
	}
	var out []Finding
	valid := map[string]bool{}
	for _, d := range e.Accepted {
		p := d.IndexPath()
		if !fs.ValidPath(p) || valid[p] {
			return nil, fmt.Errorf("invalid or duplicate index path %s", p)
		}
		if err := e.MetadataPath(p); err != nil {
			return nil, err
		}
		valid[p] = true
		b := append(document.Encode(d), '\n')
		old, err := e.Root.ReadFile(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if !bytes.Equal(old, b) {
			out = append(out, Finding{d.Path, "index_mismatch", p, 0})
			if repair {
				if err := e.Write(p, b); err != nil {
					return nil, err
				}
			}
		}
	}
	err := fs.WalkDir(e.Root.FS(), ".projmo/index", func(p string, f fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if f.Type().IsRegular() && strings.HasSuffix(p, ".json") && !valid[p] {
			out = append(out, Finding{p, "orphan_index", "", 0})
			if repair && e.Managed {
				// Only remove derived entries that our own history identifies.
				for _, ev := range e.Events {
					for _, old := range ev.Before {
						if p == old.IndexPath() {
							return e.Root.Remove(p)
						}
					}
				}
			}
		}
		return nil
	})
	if err == nil && repair && e.Managed {
		err = e.PruneTree()
	}
	return out, err
}

func (e *Engine) Check(repair bool) (map[string]any, error) {
	idx, err := e.indexes(repair)
	if err != nil {
		return nil, err
	}
	result := e.Status()
	if e.Portable {
		warnings := slices.Clone(result["warnings"].([]string))
		if b, err := e.Root.ReadFile(storage.IgnoreFile); err != nil || !storage.Ignored(b) {
			warnings = append(warnings, "restore /.live/ as the last rule in .projmo/.gitignore")
		}
		if storage.TrackedLive(e.Root.Name()) {
			warnings = append(warnings, "Git tracks files in .projmo/.live; review and untrack them before sharing")
		}
		result["warnings"] = warnings
	}
	result["findings"] = e.Findings()
	if repair {
		result["sync_findings"] = idx
	} else {
		result["index_findings"] = idx
	}
	return result, nil
}
