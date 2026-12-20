package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"projmo/internal/catalog"
	"projmo/internal/document"
	"projmo/internal/storage"
)

type UpgradeAdvice struct {
	FromSchema int    `json:"from_schema"`
	ToSchema   int    `json:"to_schema"`
	Benefit    string `json:"benefit"`
	Steps      string `json:"steps"`
}

// Only recommend conversions implemented by Upgrade. Supporting a new
// catalog feature alone does not imply that an older PMO needs migration.
func upgradeAdvice(schema int) *UpgradeAdvice {
	if schema == catalog.PortableSchema {
		return &UpgradeAdvice{
			FromSchema: schema, ToSchema: catalog.RangeSchema,
			Benefit: "Schema 7 allows lower and upper estimates for effort and remaining forecasts. Single values stay valid.",
			Steps:   "Get owner approval and ensure every client supports schema 7. Stop clients and readers, back up the full PMO outside the project and run projmo check --root <PMO> before and after projmo upgrade --effort-ranges --root <PMO>. Compare findings before restarting clients.",
		}
	}
	if schema < 1 || schema >= catalog.PortableSchema {
		return nil
	}
	return &UpgradeAdvice{
		FromSchema: schema, ToSchema: catalog.PortableSchema,
		Benefit: "The upgrade compacts event history and removes verified per-document JSON indexes. ProjMO rebuilds local query data automatically under .projmo/.live/.",
		Steps:   "Get owner approval before migrating. Older clients that lack support for the target schema cannot reopen the PMO. Stop clients and readers and back up the full PMO including .projmo outside the project. Using this build, run projmo check --root <PMO> before and after projmo upgrade --root <PMO>. Compare findings before restarting compatible clients.",
	}
}

// StartupUpgrade reads only catalog metadata. A normal operation will report
// configuration or recovery errors, and recheck the schema under the PMO lock.
func (e *Engine) StartupUpgrade() *UpgradeAdvice {
	if _, err := e.Root.Lstat(PendingCatalog); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	file, err := catalog.Load(e.Root)
	if err != nil {
		return nil
	}
	return upgradeAdvice(file.Schema)
}

// Decoding a receipt can reorder the keys of originally typed values.
// Compare JSON values, while still rejecting unrecognized legacy data.
func EquivalentJSON(raw []byte, v any) bool {
	normalize := func(b []byte) []byte {
		var obj any
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		if !json.Valid(b) || dec.Decode(&obj) != nil {
			return nil
		}
		return document.Encode(obj)
	}
	return bytes.Equal(normalize(raw), normalize(document.Encode(v)))
}

// EnableEffortRanges only changes the catalog selector. In particular,
// existing event bytes, document versions and the query index stay valid.
func (e *Engine) EnableEffortRanges() (map[string]any, error) {
	if !e.Portable {
		return nil, errors.New("upgrade to schema 6 first, then enable effort ranges")
	}
	if !e.rangesEnabled() {
		if err := e.MetadataPath(catalog.ConfigFile); err != nil {
			return nil, err
		}
		b, err := catalog.Encode(e.Config, true, true)
		if err != nil {
			return nil, err
		}
		if err = e.Write(catalog.ConfigFile, b); err != nil {
			return nil, err
		}
		e.schema = catalog.RangeSchema
	}
	return map[string]any{"schema": e.schema, "events": len(e.Events)}, nil
}

// Stage immutable siblings while legacy files remain authoritative. The
// atomic catalog rename selects the new log. Retrying on either side of
// that boundary is safe; never remove unrecognized or mismatched data.
func (e *Engine) Upgrade() (map[string]any, error) {
	if !e.Managed {
		return nil, errors.New("upgrade requires a managed PMO")
	}
	if err := e.MetadataPath(".projmo/events"); err != nil {
		return nil, err
	}
	if err := e.MetadataPath(storage.IndexRoot); err != nil {
		return nil, err
	}
	if !e.Portable {
		if err := e.MetadataPath(catalog.ConfigFile); err != nil {
			return nil, err
		}
		dst := &Engine{Store: storage.Store{Portable: true, Files: e.Files, Log: storage.Log{Accepted: map[string]document.Doc{}}}}
		for i, ev := range e.Events {
			p := fmt.Sprintf(".projmo/events/%012d.jsonl", i+1)
			if err := e.MetadataPath(p); err != nil {
				return nil, err
			}
			legacy, err := e.Root.ReadFile(strings.TrimSuffix(p, "l"))
			if err != nil {
				return nil, err
			}
			if !EquivalentJSON(legacy, ev) {
				return nil, fmt.Errorf("unrecognized data in legacy event %d", i+1)
			}
			b, err := dst.LogBytes(ev)
			if err != nil {
				return nil, err
			}
			old, err := e.Root.ReadFile(p)
			if errors.Is(err, fs.ErrNotExist) {
				err = e.Write(p, b)
			} else if err == nil && !bytes.Equal(old, b) {
				return nil, fmt.Errorf("conflicting staged file %s", p)
			}
			if err != nil {
				return nil, err
			}
			dst.Tip = document.Hash(b)
			dst.Apply(ev)
		}
		verify := &storage.Store{Portable: true, Files: e.Files}
		if err := verify.LoadEvents(false); err != nil {
			return nil, err
		}
		if !bytes.Equal(document.Encode(verify.Events), document.Encode(e.Events)) || !bytes.Equal(document.Encode(verify.Accepted), document.Encode(e.Accepted)) {
			return nil, errors.New("upgrade replay differs from original history")
		}
		if err := e.formatImports(); err != nil {
			return nil, err
		}
		if err := dst.SaveConfig(e.Config); err != nil {
			return nil, err
		}
		e.Portable = true
		e.schema = dst.schema
		e.Tip = dst.Tip
	}
	if err := e.ensureIgnore(); err != nil {
		return nil, err
	}
	removed := 0
	for i, ev := range e.Events {
		p := fmt.Sprintf(".projmo/events/%012d.json", i+1)
		if err := e.MetadataPath(p); err != nil {
			return nil, err
		}
		old, err := e.Root.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !EquivalentJSON(old, ev) {
			return nil, fmt.Errorf("verify obsolete event %s before removal", p)
		}
		if err = e.Root.Remove(p); err != nil {
			return nil, err
		}
	}
	for _, ev := range e.Events {
		for _, d := range ev.After {
			p := d.IndexPath()
			if err := e.MetadataPath(p); err != nil {
				return nil, err
			}
			b, err := e.Root.ReadFile(p)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if bytes.Equal(b, append(document.Encode(d), '\n')) {
				if err = e.Root.Remove(p); err != nil {
					return nil, err
				}
				removed++
			}
		}
	}
	if err := e.PruneTree(); err != nil {
		return nil, err
	}
	if _, err := e.PruneDir(storage.IndexRoot); err != nil {
		return nil, err
	}
	if err := e.refreshCache(); err != nil {
		return nil, err
	}
	if err := e.Scan(true); err != nil {
		return nil, err
	}
	return map[string]any{"in_memory": e.Memory, "schema": e.schema, "events": len(e.Events), "removed_indexes": removed}, nil
}

// Keep the original import filenames and data, including outstanding tasks.
// The legacy reader also accepts these files during an interrupted upgrade.
func (e *Engine) formatImports() error {
	for _, p := range []string{SessionPath, ".projmo/imports/task.json"} {
		if err := e.MetadataPath(p); err != nil {
			return err
		}
		raw, err := e.Root.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err = json.Indent(&b, bytes.TrimSpace(raw), "", "  "); err != nil {
			return fmt.Errorf("format %s: %w", p, err)
		}
		if err = e.Write(p, append(b.Bytes(), '\n')); err != nil {
			return err
		}
	}
	return nil
}
