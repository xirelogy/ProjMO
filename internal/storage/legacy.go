package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

const IndexRoot = ".projmo/index"

// Reject in-root aliases as well as paths that escape the root. os.Root
// alone permits symlinks whose targets are elsewhere within the project.
func (e *Files) MetadataPath(p string) error {
	if !fs.ValidPath(p) || !strings.HasPrefix(p, ".projmo/") {
		return fmt.Errorf("invalid metadata path %s", p)
	}
	for dir := p; ; dir = path.Dir(dir) {
		info, err := e.Root.Lstat(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err == nil && (info.Mode()&os.ModeSymlink != 0 || dir != p && !info.IsDir()) {
			return fmt.Errorf("unsafe metadata path %s", dir)
		}
		if dir == ".projmo" {
			return nil
		}
	}
}

func (e *Files) PruneDir(p string) (bool, error) {
	if p != IndexRoot && !strings.HasPrefix(p, IndexRoot+"/") {
		return false, nil
	}
	if err := e.MetadataPath(p); err != nil {
		return false, err
	}
	// Use rmdir so a newly arrived file cannot be unlinked by cleanup.
	fd, err := unix.Openat(int(e.Dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false, err
	}
	defer func() { unix.Close(fd) }()
	for _, part := range strings.Split(path.Dir(p), "/") {
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err == unix.ENOENT {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		unix.Close(fd)
		fd = next
	}
	err = unix.Unlinkat(fd, path.Base(p), unix.AT_REMOVEDIR)
	if err == unix.ENOTEMPTY || err == unix.EEXIST {
		return false, nil
	}
	if err == unix.ENOENT {
		return true, nil
	}
	return err == nil, err
}

func (e *Files) RemoveIndex(p string) error {
	if err := e.MetadataPath(p); err != nil {
		return err
	}
	if err := e.Root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for dir := path.Dir(p); dir != IndexRoot; dir = path.Dir(dir) {
		ok, err := e.PruneDir(dir)
		if err != nil || !ok {
			return err
		}
	}
	return nil
}

func (e *Files) PruneTree() error {
	if err := e.MetadataPath(IndexRoot); err != nil {
		return err
	}
	var dirs []string
	err := fs.WalkDir(e.Root.FS(), IndexRoot, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() && p != IndexRoot {
			dirs = append(dirs, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, dir := range slices.Backward(dirs) {
		if _, err := e.PruneDir(dir); err != nil {
			return err
		}
	}
	return nil
}
