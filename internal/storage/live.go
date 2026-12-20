package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"projmo/internal/release"
)

const LiveDir = ".projmo/.live"

const IgnoreFile = ".projmo/.gitignore"

const IgnoreRule = "/.live/"

func Ignored(b []byte) bool {
	lines := bytes.Split(bytes.TrimRight(b, "\r\n"), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSuffix(lines[i], []byte("\r"))
		if string(line) == IgnoreRule {
			return true
		}
		if len(line) > 0 && line[0] != '#' {
			return false
		}
	}
	return false
}

func PrivatePath(root *os.Root, p string, dir bool) error {
	info, err := root.Lstat(p)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0077 != 0 ||
		(dir && !info.IsDir()) || (!dir && (!info.Mode().IsRegular() || st.Nlink != 1)) {
		return fmt.Errorf("unsafe local storage %s", p)
	}
	return nil
}

func OpenLive(root *os.Root) (*os.Root, error) {
	for _, p := range []string{".projmo", IgnoreFile} {
		info, err := root.Lstat(p)
		if err != nil || (p == ".projmo" && !info.IsDir()) || (p == IgnoreFile && !info.Mode().IsRegular()) {
			return nil, errors.New("local storage requires a private directory and an ignore rule")
		}
	}
	b, err := root.ReadFile(IgnoreFile)
	if err != nil || !Ignored(b) {
		return nil, errors.New("local storage requires a private directory and an ignore rule")
	}
	if err = root.Mkdir(LiveDir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	if err = PrivatePath(root, LiveDir, true); err != nil {
		return nil, err
	}
	return root.OpenRoot(LiveDir)
}

func LiveDatabase(root *os.Root) (string, error) {
	return liveDatabase(root, fmt.Sprintf("index-v%d.sqlite", release.SQLiteSchema))
}

func ReservationDatabase(root *os.Root) (string, error) {
	return liveDatabase(root, "reservations.sqlite")
}

func liveDatabase(root *os.Root, name string) (string, error) {
	live, err := OpenLive(root)
	if err != nil {
		return "", err
	}
	defer live.Close()
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if err = PrivatePath(live, name+suffix, false); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	f, err := live.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return filepath.Join(live.Name(), name), nil
}

const LiveWarning = "local storage unavailable, using in-memory SQLite; check .projmo/.gitignore and .live permissions"

// Git is optional. The ignore rule cannot protect already tracked files.
// Only ask Git about its index on explicit checks, never during discovery.
func TrackedLive(root string) bool {
	cmd := exec.Command("git", "-c", "core.fsmonitor=false", "ls-files", "--error-unmatch", "--", LiveDir+"/")
	cmd.Dir = root
	return cmd.Run() == nil
}
