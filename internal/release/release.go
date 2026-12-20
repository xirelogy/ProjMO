package release

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func Command(args []string) error {
	cmd := args[0]
	if cmd == "use" {
		if len(args) != 2 || !releaseVersion.MatchString(args[1]) {
			return errors.New("usage: projmo use MAJOR.MINOR.PATCH")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if !filepath.IsAbs(home) {
		return errors.New("expected an absolute home directory")
	}
	base := filepath.Join(home, ".local")
	store := filepath.Join(base, "share", "projmo")
	versions := filepath.Join(store, "versions")
	current := filepath.Join(store, "current")
	launcher := filepath.Join(base, "bin", "projmo")
	if cmd == "versions" {
		releases := []string{}
		dirs, err := os.ReadDir(versions)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, dir := range dirs {
			if dir.IsDir() && releaseVersion.MatchString(dir.Name()) {
				releases = append(releases, dir.Name())
			}
		}
		active, err := os.Readlink(current)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"installed": releases, "active": strings.TrimPrefix(active, "versions/")})
	}
	selected := Version
	if cmd == "use" {
		selected = args[1]
	}
	if !releaseVersion.MatchString(selected) {
		return errors.New("install requires a release binary built with make release VERSION=MAJOR.MINOR.PATCH")
	}
	if cmd == "install" {
		if err := os.MkdirAll(versions, 0755); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(launcher), 0755); err != nil {
			return err
		}
	}
	lock, err := os.Open(store)
	if err != nil {
		return fmt.Errorf("open local release directory: %w", err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	// Only manage our own symlinks, even if a foreign link is dangling.
	target := "../share/projmo/current/projmo"
	link, err := os.Readlink(launcher)
	missing := errors.Is(err, fs.ErrNotExist)
	if !missing && (err != nil || link != target) {
		return fmt.Errorf("refusing to replace existing %s", launcher)
	}
	active, err := os.Readlink(current)
	if !errors.Is(err, fs.ErrNotExist) && (err != nil || !strings.HasPrefix(active, "versions/") || !releaseVersion.MatchString(strings.TrimPrefix(active, "versions/"))) {
		return fmt.Errorf("refusing to replace existing %s", current)
	}
	dest := filepath.Join(versions, selected)
	if cmd == "install" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := Install(exe, dest); err != nil {
			return err
		}
	}
	if err := verifyRelease(dest); err != nil {
		return fmt.Errorf("cannot activate %s: %w", selected, err)
	}
	if missing {
		if err := os.Symlink(target, launcher); err != nil {
			return err
		}
	}
	if active != "versions/"+selected {
		tmp := current + "-" + uuid.NewString()
		if err := os.Symlink("versions/"+selected, tmp); err != nil {
			return err
		}
		if err := os.Rename(tmp, current); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"active": selected, "command": launcher, "executable": filepath.Join(dest, "projmo")})
}

func checksum(filename string) (string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x  projmo\n", h.Sum(nil)), nil
}

func verifyRelease(dir string) error {
	for _, name := range []string{dir, filepath.Join(dir, "projmo"), filepath.Join(dir, "SHA256SUMS")} {
		fi, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if name == dir && !fi.IsDir() || name != dir && !fi.Mode().IsRegular() {
			return fmt.Errorf("unexpected release path %s", name)
		}
		if fi.Name() == "projmo" && fi.Mode()&0100 == 0 {
			return fmt.Errorf("missing executable permission for %s", name)
		}
	}
	sum, err := checksum(filepath.Join(dir, "projmo"))
	if err != nil {
		return err
	}
	expected, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	if string(expected) != sum {
		return errors.New("release checksum mismatch")
	}
	return nil
}

func Install(exe, dest string) error {
	sum, err := checksum(exe)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		if err := verifyRelease(dest); err != nil {
			return err
		}
		existing, err := os.ReadFile(filepath.Join(dest, "SHA256SUMS"))
		if err != nil {
			return err
		}
		if string(existing) != sum {
			return fmt.Errorf("different binary already installed at %s, choose a new version", dest)
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	in, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.OpenFile(filepath.Join(stage, "projmo"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, in)
	if err := f.Close(); err != nil {
		return err
	}
	if copyErr != nil {
		return copyErr
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sum), 0644); err != nil {
		return err
	}
	if err := verifyRelease(stage); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}
