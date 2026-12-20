package storage

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"

	"github.com/google/uuid"
)

type Files struct {
	Root *os.Root
	Dir  *os.File
}

// Write a complete file by rename. Skip identical bytes to preserve mtimes.
func (e *Files) Write(p string, b []byte) error {
	old, err := e.Root.ReadFile(p)
	if err == nil && bytes.Equal(old, b) {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir := path.Dir(p)
	if err = e.Root.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp := path.Join(dir, ".tmp-"+uuid.NewString())
	f, err := e.Root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer e.Root.Remove(tmp)
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return e.Root.Rename(tmp, p)
}
