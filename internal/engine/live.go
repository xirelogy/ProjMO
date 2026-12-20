package engine

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"projmo/internal/document"
	"projmo/internal/release"
	"projmo/internal/storage"
)

func (e *Engine) ensureIgnore() error {
	if err := e.MetadataPath(storage.IgnoreFile); err != nil {
		return err
	}
	b, err := e.Root.ReadFile(storage.IgnoreFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if storage.Ignored(b) {
		return nil
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	return e.Write(storage.IgnoreFile, append(b, storage.IgnoreRule+"\n"...))
}

func (e *Engine) connectDB(p string) error {
	db, err := sql.Open("sqlite", p)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=10000;
 PRAGMA trusted_schema=OFF;
 CREATE TABLE IF NOT EXISTS files(path TEXT PRIMARY KEY,mtime INTEGER,size INTEGER,doc TEXT);
 CREATE VIRTUAL TABLE IF NOT EXISTS search USING fts5(path UNINDEXED,title,body);`)
	if err != nil {
		db.Close()
		return err
	}
	if e.db != nil {
		e.db.Close()
	}
	e.Memory = p == ":memory:"
	e.db = db
	e.ready = false
	return nil
}

func (e *Engine) refreshCache() error {
	if !e.Portable {
		if !e.Memory {
			return nil
		}
		if base, err := os.UserCacheDir(); err == nil {
			abs := e.Root.Name()
			cache := filepath.Join(base, "projmo", document.Hash([]byte(abs)))
			if rel, err := filepath.Rel(abs, cache); err == nil && !filepath.IsLocal(rel) && os.MkdirAll(cache, 0700) == nil {
				name := filepath.Join(cache, fmt.Sprintf("index-v%d.sqlite", release.SQLiteSchema))
				if f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600); err == nil {
					f.Close()
					return e.connectDB(name)
				}
			}
		}
		return nil
	}
	if e.liveInfo != nil && storage.PrivatePath(e.Root, storage.LiveDir, true) == nil && storage.PrivatePath(e.Root, e.livePath, false) == nil {
		st, err := e.Root.Lstat(e.livePath)
		if err == nil && os.SameFile(st, e.liveInfo) {
			return nil
		}
	}
	p, err := storage.LiveDatabase(e.Root)
	if err == nil {
		err = e.connectDB(p)
	}
	if err != nil {
		e.liveInfo = nil
		if !e.Memory {
			return e.connectDB(":memory:")
		}
		return nil
	}
	e.livePath, _ = filepath.Rel(e.Root.Name(), p)
	e.liveInfo, _ = e.Root.Lstat(e.livePath)
	return nil
}
