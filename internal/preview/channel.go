package preview

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A separate Unix socket in the private preview directory keeps agent
// operations off the browser listener. Only the reader holds the exchange.
type Summary struct {
	Info
	Progress
	// Sent over the local socket for browser links. Keep it out of MCP lists.
	Token string `json:"token,omitempty"`
}

// Link opens question previews on the reader that holds the answers. Earlier
// readers can supply counts but require the original link to reopen a preview.
func (p Summary) Link() string {
	path := "/previews/" + p.ID
	if p.Total == 0 {
		return path
	}
	parts := QuestionID.FindStringSubmatch(p.ID)
	if p.Token == "" || parts == nil {
		return ""
	}
	return "http://127.0.0.1:" + parts[1] + path + "#" + p.Token
}

// Active merges cached previews and live questions for the browser and MCP.
// Keep List separate so cache cleanup never needs to contact other readers.
func (s *Store) Active() ([]Summary, error) {
	cached, err := s.List()
	if err != nil {
		return nil, err
	}
	live, err := s.Questions(Request{Action: "list"})
	items := live.Items
	for _, p := range cached {
		items = append(items, Summary{Info: p})
	}
	slices.SortStableFunc(items, func(a, b Summary) int { return b.Updated.Compare(a.Updated) })
	return items, err
}

type Request struct {
	Action   string
	ID       string
	Revision int
	Content  PreviewContent
}

type Result struct {
	Items    []Summary
	Token    string
	Feedback *Feedback
	Error    string
}

var errReader = errors.New("question preview reader unavailable. Run a compatible projmo serve for this root and keep it running")

func socketName(port int) string { return fmt.Sprintf("questions-%d.sock", port) }

// Keep the directory pinned while using its descriptor. This also avoids
// Linux's Unix socket path limit for long PMO and cache paths.
func socketPath(dir *os.File, port int) string {
	base := dir.Name()
	if runtime.GOOS == "linux" {
		base = "/proc/self/fd/" + strconv.Itoa(int(dir.Fd()))
	}
	return filepath.Join(base, socketName(port))
}

func (s *Store) ListenQuestions(q *Sessions) (func(), error) {
	if s == nil {
		return nil, ErrCache
	}
	dir, err := s.Root.Open(".")
	if err != nil {
		return nil, err
	}
	name := socketName(q.port)
	// The caller has already bound this loopback port. A socket left by
	// the previous reader on that port can no longer own its lease.
	if st, err := s.Root.Lstat(name); err == nil && st.Mode().Type() == fs.ModeSocket {
		if err = s.Root.Remove(name); err != nil {
			dir.Close()
			return nil, err
		}
	}
	ln, err := net.Listen("unix", socketPath(dir, q.port))
	if err != nil {
		dir.Close()
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go q.handle(conn)
		}
	}()
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				q.mu.Lock()
				q.sweep(q.now())
				q.mu.Unlock()
			}
		}
	}()
	return func() { close(done); ln.Close(); dir.Close() }, nil
}

func (s *Sessions) handle(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	var req Request
	if json.NewDecoder(io.LimitReader(c, 16<<20)).Decode(&req) != nil {
		return
	}
	var result Result
	var err error
	switch req.Action {
	case "publish":
		var p Session
		p, err = s.publish(req.ID, req.Revision, req.Content)
		result.Items = []Summary{{Info: p.Info, Progress: p.Progress}}
		result.Token = p.Token
	case "answers":
		var p Session
		p, err = s.load(req.ID)
		result.Feedback = &p.Feedback
	case "list":
		result.Items = s.list()
	case "remove":
		s.mu.Lock()
		delete(s.items, req.ID)
		s.mu.Unlock()
	default:
		return
	}
	if err != nil {
		result = Result{Error: err.Error()}
	}
	json.NewEncoder(c).Encode(result)
}

func (s *Store) call(port int, req Request) (Result, error) {
	var r Result
	dir, err := s.Root.Open(".")
	if err != nil {
		return r, err
	}
	defer dir.Close()
	c, err := net.DialTimeout("unix", socketPath(dir, port), 2*time.Second)
	if err != nil {
		return r, errReader
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if err = json.NewEncoder(c).Encode(req); err != nil {
		return r, err
	}
	if err = json.NewDecoder(io.LimitReader(c, 8<<20)).Decode(&r); err != nil {
		return r, err
	}
	if r.Error != "" {
		return r, errors.New(r.Error)
	}
	// Do not interpret an incomplete or incompatible reply as a valid preview.
	if req.Action == "publish" && (len(r.Items) != 1 || r.Token == "") ||
		req.Action == "answers" && (r.Feedback == nil || r.Feedback.ID != req.ID) {
		return Result{}, errReader
	}
	for _, item := range r.Items {
		if !QuestionID.MatchString(item.ID) || !strings.HasPrefix(item.ID, fmt.Sprintf("q-%d-", port)) {
			return Result{}, errReader
		}
	}
	return r, nil
}

// For creation choose the first compatible live reader. Route subsequent
// calls only to the original port and let that reader check the full random ID.
func (s *Store) Questions(req Request) (Result, error) {
	if req.Action == "publish" {
		// Check the shape before omitempty can turn an empty options array
		// into an absent field. The reader validates again at the boundary.
		if err := req.Content.validateQuestions(); err != nil {
			return Result{}, err
		}
	}
	target := 0
	if req.ID != "" {
		parts := QuestionID.FindStringSubmatch(req.ID)
		if parts == nil {
			return Result{}, ErrGone
		}
		target, _ = strconv.Atoi(parts[1])
	}
	var all Result
	var listErr error
	for _, port := range s.readerPorts() {
		if target != 0 && port != target {
			continue
		}
		st, err := s.Root.Lstat(socketName(port))
		if err != nil || st.Mode().Type() != fs.ModeSocket {
			continue
		}
		result, err := s.call(port, req)
		if err != nil {
			if req.Action == "list" {
				listErr = err
				continue
			}
			return Result{}, err
		}
		if req.Action != "list" {
			return result, nil
		}
		all.Items = append(all.Items, result.Items...)
	}
	if req.Action == "list" {
		return all, listErr
	}
	return Result{}, errReader
}
