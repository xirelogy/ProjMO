package preview

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/storage"
)

const (
	defaultPreviewTTL = 24 * 60 * 60
	MaxPreviewTTL     = 7 * defaultPreviewTTL
	maxPreviewText    = 256 << 10
	maxPreviewAssets  = 8 << 20
)

type PreviewContent struct {
	Title     string            `json:"title" jsonschema:"Plain text up to 240 bytes"`
	Markdown  string            `json:"markdown,omitempty" jsonschema:"Markdown up to 256 KiB. Required unless questions are supplied."`
	Questions []Question        `json:"questions,omitempty" jsonschema:"Ordered Markdown prompts with optional choices. Requires a live reader and stays in memory."`
	Assets    map[string]string `json:"assets,omitempty" jsonschema:"Up to 16 flat filenames mapped to standard base64 PNG JPEG GIF or WebP data. 4 MiB each and 8 MiB total."`
	TTL       *int              `json:"ttl_seconds,omitempty" jsonschema:"1 to 604800 seconds. Defaults to 86400 or the previous lifetime on update."`
}

type PreviewUpdate struct {
	ID       string `json:"id"`
	Revision int    `json:"revision" jsonschema:"Current revision from create, update or list"`
	PreviewContent
}

type PreviewID struct {
	ID string `json:"id"`
}

type Info struct {
	ID       string    `json:"id"`
	Revision int       `json:"revision"`
	Title    string    `json:"title"`
	TTL      int       `json:"ttl_seconds"`
	Created  time.Time `json:"created_at"`
	Updated  time.Time `json:"updated_at"`
	Expires  time.Time `json:"expires_at"`
}

type Body struct {
	Markdown string            `json:"markdown"`
	Assets   map[string][]byte `json:"assets,omitempty"`
}

var (
	IDPattern    = regexp.MustCompile("^[0-9a-f]{32}$")
	AssetPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,119}$`)
	ErrGone      = errors.New("preview expired, removed or unknown in this project")
	ErrCache     = errors.New("previews require private writable local storage shared by the reader and MCP")
)

func (a PreviewContent) validate() (Body, error) {
	var body Body
	if strings.TrimSpace(a.Title) == "" || len(a.Title) > 240 || (len(a.Questions) == 0 && strings.TrimSpace(a.Markdown) == "") || len(a.Markdown) > maxPreviewText {
		return body, errors.New("provide a title (1–240 bytes) and Markdown (1 byte–256 KiB)")
	}
	if a.TTL != nil && (*a.TTL < 1 || *a.TTL > MaxPreviewTTL) {
		return body, errors.New("ttl_seconds must be between 1 and 604800")
	}
	if len(a.Assets) > 16 {
		return body, errors.New("at most 16 images per preview")
	}
	body.Markdown = a.Markdown
	body.Assets = make(map[string][]byte)
	total := 0
	for name, encoded := range a.Assets {
		mime := document.ImageType(name)
		if !AssetPattern.MatchString(name) || mime == "" {
			return body, errors.New("use simple PNG, JPEG, GIF or WebP filenames without directories")
		}
		if len(encoded) > base64.StdEncoding.EncodedLen(4<<20) {
			return body, errors.New("image exceeds 4 MiB")
		}
		b, err := base64.StdEncoding.DecodeString(encoded)
		total += len(b)
		if err != nil || http.DetectContentType(b) != mime {
			return body, fmt.Errorf("invalid base64 image or mismatched format for %s", name)
		}
		if len(b) > 4<<20 || total > maxPreviewAssets {
			return body, errors.New("images limited to 4 MiB each and 8 MiB total")
		}
		body.Assets[name] = b
	}
	return body, nil
}

// A preview is one atomic file. Its first JSON line is enough for listing,
// polling and expiry, even when the second line holds several MiB of images.
type Store struct {
	Root *os.Root
	Now  func() time.Time
}

func Open(project string) (*Store, error) {
	r, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	file, err := catalog.Load(r)
	if err != nil {
		return nil, err
	}
	if file.Schema >= catalog.PortableSchema {
		live, err := storage.OpenLive(r)
		if err != nil {
			return nil, ErrCache
		}
		defer live.Close()
		if err = live.Mkdir("previews", 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, ErrCache
		}
		if err = storage.PrivatePath(live, "previews", true); err != nil {
			return nil, ErrCache
		}
		root, err := live.OpenRoot("previews")
		if err != nil {
			return nil, err
		}
		return &Store{Root: root, Now: time.Now}, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return nil, ErrCache
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return nil, ErrCache
	}
	dir := filepath.Join(base, "projmo", document.Hash([]byte(project)), "previews")
	rel, err := filepath.Rel(project, dir)
	if err != nil || filepath.IsLocal(rel) {
		return nil, ErrCache
	}
	for _, part := range []string{"projmo", document.Hash([]byte(project)), "previews"} {
		base = filepath.Join(base, part)
		if err := os.Mkdir(base, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, ErrCache
		}
		info, err := os.Lstat(base)
		if err != nil || !info.IsDir() || (part == "previews" && info.Mode().Perm()&0077 != 0) {
			return nil, ErrCache
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrCache
	}
	return &Store{Root: root, Now: time.Now}, nil
}

// Each operation opens its own lock descriptor, including callers in one process.
func (s *Store) lock() (func(), error) {
	if s == nil {
		return nil, ErrCache
	}
	dir, err := s.Root.Open(".")
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(dir.Fd()), unix.LOCK_EX); err != nil {
		dir.Close()
		return nil, err
	}
	return func() { dir.Close() }, nil
}

func (s *Store) read(id string, body *Body, tag string) (Info, error) {
	var info Info
	if !IDPattern.MatchString(id) {
		return info, ErrGone
	}
	name := id + ".json"
	st, err := s.Root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return info, ErrGone
	}
	if err != nil {
		return info, err
	}
	if !st.Mode().IsRegular() || st.Size() > 14<<20 {
		return info, errors.New("invalid preview cache entry")
	}
	f, err := s.Root.Open(name)
	if err != nil {
		return info, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) {
		return info, errors.New("changed preview cache entry")
	}
	dec := json.NewDecoder(f)
	if err = dec.Decode(&info); err != nil || info.ID != id {
		return info, errors.New("invalid preview header")
	}
	if !s.Now().Before(info.Expires) {
		if err = s.Root.Remove(name); err != nil {
			return info, err
		}
		return info, ErrGone
	}
	if body != nil && tag != info.ETag() {
		err = dec.Decode(body)
	}
	return info, err
}

func (s *Store) Load(id, tag string) (Info, Body, error) {
	var body Body
	unlock, err := s.lock()
	if err != nil {
		return Info{}, body, err
	}
	defer unlock()
	info, err := s.read(id, &body, tag)
	return info, body, err
}

func (s *Store) Publish(id string, revision int, a PreviewContent) (Info, error) {
	var info Info
	if a.Questions != nil {
		return Info{}, errors.New("create a new preview for questions")
	}
	body, err := a.validate()
	if err != nil {
		return info, err
	}
	unlock, err := s.lock()
	if err != nil {
		return info, err
	}
	defer unlock()
	now := s.Now().UTC()
	if id == "" {
		info = Info{ID: strings.ReplaceAll(uuid.NewString(), "-", ""), Created: now, TTL: defaultPreviewTTL}
	} else {
		info, err = s.read(id, nil, "")
		if err != nil {
			return info, err
		}
		if info.Revision != revision {
			return info, fmt.Errorf("stale preview revision, current revision is %d", info.Revision)
		}
	}
	if a.TTL != nil {
		info.TTL = *a.TTL
	}
	info.Title = strings.TrimSpace(a.Title)
	info.Revision++
	info.Updated = now
	info.Expires = now.Add(time.Duration(info.TTL) * time.Second)
	tmp := info.ID + ".tmp"
	f, err := s.Root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return info, err
	}
	defer s.Root.Remove(tmp)
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	if err = enc.Encode(info); err == nil {
		err = enc.Encode(body)
	}
	if err == nil {
		err = w.Flush()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return info, err
	}
	return info, s.Root.Rename(tmp, info.ID+".json")
}

func (s *Store) Remove(id string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if !IDPattern.MatchString(id) {
		return errors.New("invalid preview ID")
	}
	if _, err = s.read(id, nil, ""); errors.Is(err, ErrGone) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Root.Remove(id + ".json")
}

func (s *Store) List() ([]Info, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	files, err := fs.ReadDir(s.Root.FS(), ".")
	if err != nil {
		return nil, err
	}
	out := []Info{}
	var failures []error
	for _, f := range files {
		id, ext, _ := strings.Cut(f.Name(), ".")
		if !IDPattern.MatchString(id) || !f.Type().IsRegular() {
			continue
		}
		if ext == "tmp" { // An interrupted publisher no longer holds the lock.
			if err := s.Root.Remove(f.Name()); err != nil {
				failures = append(failures, err)
			}
		}
		if ext != "json" {
			continue
		}
		info, err := s.read(id, nil, "")
		if errors.Is(err, ErrGone) {
			continue
		}
		if err != nil {
			// A damaged file must not stop cleanup of other expired entries.
			failures = append(failures, err)
			continue
		}
		out = append(out, info)
	}
	slices.SortStableFunc(out, func(a, b Info) int { return b.Updated.Compare(a.Updated) })
	return out, errors.Join(failures...)
}

// A live reader keeps a shared lease on its port file. A crash releases the
// lock automatically, so discovery never needs to probe an unrelated service.
func (s *Store) Advertise(port int) (*os.File, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	name := "reader-" + strconv.Itoa(port)
	if st, err := s.Root.Lstat(name); err == nil && !st.Mode().IsRegular() {
		return nil, ErrCache
	}
	f, err := s.Root.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_SH); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (s *Store) ReaderURL() string {
	ports := s.readerPorts()
	if len(ports) == 0 {
		return ""
	}
	return "http://127.0.0.1:" + strconv.Itoa(ports[0])
}

func (s *Store) readerPorts() []int {
	unlock, err := s.lock()
	if err != nil {
		return nil
	}
	defer unlock()
	var ports []int
	files, _ := fs.ReadDir(s.Root.FS(), ".")
	for _, f := range files {
		raw, ok := strings.CutPrefix(f.Name(), "reader-")
		port, err := strconv.Atoi(raw)
		if !ok || err != nil || port < 1 || port > 65535 || !f.Type().IsRegular() {
			continue
		}
		lease, err := s.Root.Open(f.Name())
		if err != nil {
			continue
		}
		err = unix.Flock(int(lease.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		lease.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			ports = append(ports, port)
		}
		if err == nil {
			s.Root.Remove(f.Name())
			if st, err := s.Root.Lstat(socketName(port)); err == nil && st.Mode().Type() == fs.ModeSocket {
				s.Root.Remove(socketName(port))
			}
		}
	}
	return ports
}

// Only the long-lived transports need a preview cache. A read-only cache
// must not prevent ordinary PMO operations.
func Start(project string) (*Store, func()) {
	s, err := Open(project)
	if err != nil {
		return nil, func() {}
	}

	sweep := func() {
		if _, err := s.List(); err != nil {
			log.Printf("preview cleanup: %v", err)
		}
	}
	sweep()
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				sweep()
			}
		}
	}()
	return s, func() { close(done); <-stopped; s.Root.Close() }
}

func (p Info) ETag() string { return fmt.Sprintf(`"%s-%d"`, p.ID, p.Revision) }

func (p Info) UpdatedTime() string { return p.Updated.Format(time.RFC3339Nano) }

func (p Info) ExpiryTime() string { return p.Expires.Format(time.RFC3339Nano) }
