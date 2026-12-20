package storage

import (
	"errors"
	"strings"

	"projmo/internal/catalog"
	"projmo/internal/document"
)

type Log struct {
	Events   []Event
	Accepted map[string]document.Doc
	refs     map[string]RecordRef
	Tip      string
}

// CatalogChange is the durable transition. Mapping applies simultaneously:
// a destination ID can also be the source of another row in this batch.
type CatalogChange struct {
	Sources  map[string]catalog.Definition `json:"sources,omitempty"`
	Action   string                        `json:"action"`
	Kind     string                        `json:"kind"`
	Key      string                        `json:"key"`
	Target   string                        `json:"target,omitempty"`
	Mapping  map[string]string             `json:"mapping,omitempty"`
	Previous catalog.Definition            `json:"previous"`
}

type Reservation struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Token    string `json:"reservation"`
	Corrects string `json:"corrects,omitempty"`
}

type Event struct {
	CatalogChange *CatalogChange    `json:"catalog_change,omitempty"`
	Import        string            `json:"import_id,omitempty"`
	Moves         map[string]string `json:"moves,omitempty"`
	Request       string            `json:"request_id"`
	Digest        string            `json:"digest"`
	Time          string            `json:"time"`
	Reason        string            `json:"reason,omitempty"`
	Reservation   *Reservation      `json:"reservation,omitempty"`
	Before        []document.Doc    `json:"before,omitempty"`
	After         []document.Doc    `json:"after,omitempty"`
	Claims        []string          `json:"claims,omitempty"`
	Receipt       map[string]any    `json:"receipt"`
}

func (e *Log) Apply(ev Event) {
	if e.refs == nil {
		e.refs = map[string]RecordRef{}
	}
	for _, d := range ev.Before {
		delete(e.refs, d.Path)
		delete(e.Accepted, d.Path)
	}
	for i, d := range ev.After {
		e.refs[d.Path] = RecordRef{len(e.Events) + 1, i + 1}
		e.Accepted[d.Path] = d
	}
	e.Events = append(e.Events, ev)
}

func (e *Log) Retry(id, digest string) (map[string]any, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("request_id required for safe retries")
	}
	for _, ev := range e.Events {
		if ev.Request == id {
			if ev.Digest != digest {
				return nil, errors.New("request_id reused for a different request")
			}
			return ev.Receipt, nil
		}
	}
	return nil, nil
}
