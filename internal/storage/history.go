package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"projmo/internal/document"
)

// Store joins the durable event sequence to a single PMO root.
type Store struct {
	Files
	Log
	Portable bool
}

func (e *Store) LoadEvents(force bool) error {
	if force && e.Portable && len(e.Events) > 0 {
		// Verify even the previously cached prefix without accepting a truncated chain.
		verified := &Store{Files: e.Files, Portable: true}
		if err := verified.readEvents(len(e.Events), e.Tip); err != nil {
			return err
		}
		if len(verified.Events) < len(e.Events) {
			return ErrLog
		}
		e.Log = verified.Log
	} else if err := e.readEvents(0, ""); err != nil {
		return err
	}
	return nil
}

// For a full refresh the caller can pin the tip of its known prefix.
func (e *Store) readEvents(pin int, expected string) error {
	if err := e.MetadataPath(".projmo/events"); err != nil {
		return err
	}
	files, err := fs.ReadDir(e.Root.FS(), ".projmo/events")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if e.Accepted == nil {
		e.Accepted = map[string]document.Doc{}
	}
	ext := ".json"
	if e.Portable {
		ext = ".jsonl"
	}
	count := 0
	legacyTail := 0
	for _, f := range files {
		if e.Portable && strings.HasSuffix(f.Name(), ".json") {
			if n, err := strconv.Atoi(strings.TrimSuffix(f.Name(), ".json")); err == nil {
				legacyTail = max(n, legacyTail)
			}
		}
		if !strings.HasSuffix(f.Name(), ext) {
			continue
		}
		count++
		if !f.Type().IsRegular() || f.Name() != fmt.Sprintf("%012d%s", count, ext) {
			return fmt.Errorf("event sequence damaged at %d", count)
		}
		if count < len(e.Events) || count == len(e.Events) && !e.Portable {
			continue
		}
		b, err := e.Root.ReadFile(".projmo/events/" + f.Name())
		if err != nil {
			return err
		}
		var ev Event
		if e.Portable {
			b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
			if count == len(e.Events) {
				if document.Hash(b) != e.Tip {
					return ErrLog
				}
				continue
			}
			if count == pin && document.Hash(b) != expected {
				return ErrLog
			}
			ev, err = e.DecodeLog(b)
			if err != nil {
				return fmt.Errorf("event %d: %w", count, err)
			}
		} else {
			err = json.Unmarshal(b, &ev)
		}
		if err != nil || ev.Request == "" {
			return fmt.Errorf("invalid event %s", f.Name())
		}
		for _, d := range ev.After {
			if !document.Source(d.Path) || !fs.ValidPath(d.IndexPath()) || !strings.HasPrefix(d.IndexPath(), ".projmo/index/") {
				return fmt.Errorf("invalid path in event %d", count)
			}
		}
		if e.Portable {
			e.Tip = document.Hash(b)
		}
		e.Apply(ev)
	}
	if count < len(e.Events) || count < legacyTail {
		return errors.New("event log shortened, restore history")
	}
	return nil
}

func (e *Store) AppendEvent(ev Event) error {
	ev.Time = time.Now().UTC().Format(time.RFC3339Nano)
	p := fmt.Sprintf(".projmo/events/%012d.json", len(e.Events)+1)
	var data []byte
	if e.Portable {
		p += "l"
		var err error
		data, err = e.LogBytes(ev)
		if err != nil {
			return err
		}
	} else {
		data = append(document.Encode(ev), '\n')
	}
	if _, err := e.Root.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot append event at %s", p)
	}
	if err := e.Write(p, data); err != nil {
		return err
	}
	if e.Portable {
		e.Tip = document.Hash(data)
	}
	e.Apply(ev)
	return nil
}
