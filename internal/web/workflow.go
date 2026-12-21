package web

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"projmo/internal/catalog"
)

// Bucket placement and badge color are presentation only. The configured
// category remains authoritative for filtering, effort and completion.
type statusKey struct{ kind, status string }
type cardStyle struct{ Bucket, Tone string }
type statusStyles map[statusKey]cardStyle

// Labels suggest colors even in flat workflows and Markdown tables. The
// suggested bucket applies only when the record's category permits it.
var defaultStyles = map[string]cardStyle{
	"draft":        {"backlog", "slate"},
	"backlog":      {"backlog", "slate"},
	"new":          {"backlog", "slate"},
	"proposed":     {"backlog", "slate"},
	"open":         {"ready", "blue"},
	"ready":        {"ready", "blue"},
	"planned":      {"ready", "blue"},
	"approved":     {"ready", "blue"},
	"pending":      {"ready", "blue"},
	"active":       {"progress", "purple"},
	"in progress":  {"progress", "purple"},
	"in-progress":  {"progress", "purple"},
	"in_progress":  {"progress", "purple"},
	"working":      {"progress", "purple"},
	"implementing": {"progress", "purple"},
	"developing":   {"progress", "purple"},
	"blocked":      {"progress", "red"},
	"failed":       {"progress", "red"},
	"review":       {"verification", "orange"},
	"in review":    {"verification", "orange"},
	"verification": {"verification", "orange"},
	"testing":      {"verification", "orange"},
	"qa":           {"verification", "orange"},
	"deferred":     {"deferred", "yellow"},
	"on hold":      {"deferred", "yellow"},
	"paused":       {"deferred", "yellow"},
	"done":         {"done", "green"},
	"closed":       {"done", "green"},
	"completed":    {"done", "green"},
	"resolved":     {"done", "green"},
	"cancelled":    {"cancelled", "gray"},
	"canceled":     {"cancelled", "gray"},
	"rejected":     {"cancelled", "gray"},
	"abandoned":    {"cancelled", "gray"},
}

var workflow = []struct {
	key, label, tone string
	fixed            bool
}{
	{"backlog", "Backlog", "slate", true},
	{"ready", "Ready", "blue", true},
	{"progress", "In Progress", "purple", true},
	{"verification", "Verification", "orange", true},
	{"done", "Done", "green", true},
	{"deferred", "Deferred", "yellow", false},
	{"cancelled", "Cancelled", "slate", false},
	{"unmapped", "Unmapped", "slate", false},
	{"", "No status", "slate", false},
}

func workflowColumns(items []webItem) []kanbanColumn {
	rows := make(map[string][]webItem)
	for _, item := range items {
		key := item.Bucket
		rows[key] = append(rows[key], item)
	}
	var columns []kanbanColumn
	for _, b := range workflow {
		if b.fixed || len(rows[b.key]) != 0 {
			columns = append(columns, kanbanColumn{Bucket: b.key, Label: b.label, Tone: b.tone, Cards: rows[b.key], NoStatus: b.key == ""})
		}
	}
	return columns
}

func statusLabel(status string) string {
	return strings.ToLower(strings.TrimSpace(status))
}

func (styles statusStyles) Badge(kind, status, category string) statusBadge {
	badge := statusBadge{Status: status, Category: category}
	if status == "" {
		return badge
	}
	if style, ok := styles[statusKey{kind, status}]; ok {
		badge.cardStyle = style
		return badge
	}
	style, ok := defaultStyles[statusLabel(status)]
	if !ok {
		style = cardStyle{"unmapped", "gray"}
	}
	switch {
	case category == "closed":
		if style.Bucket != "cancelled" {
			style.Bucket = "done"
		}
	case category == "" || style.Bucket == "done" || style.Bucket == "cancelled":
		style.Bucket = "unmapped"
	}
	badge.cardStyle = style
	return badge
}

// Markdown cells lack a record type. Compare all configured uses of each
// label, including types that kept the default and case-only variants.
func (styles statusStyles) tableTones(cfg catalog.Config) (string, error) {
	tones := make(map[string]string)
	if len(styles) != 0 {
		for kind, def := range cfg.Types {
			for _, status := range def.Statuses.Labels() {
				key := statusLabel(status)
				tone := styles.Badge(kind, status, "").Tone
				if prev, ok := tones[key]; ok && prev != tone {
					tone = "gray"
				}
				tones[key] = tone
			}
		}
	}
	for label, style := range defaultStyles {
		if _, ok := tones[label]; !ok {
			tones[label] = style.Tone
		}
	}
	data, err := json.Marshal(tones)
	return string(data), err
}

func parseKanbanMap(cfg catalog.Config, mappings []string) (statusStyles, error) {
	styles := make(statusStyles)
	for _, mapping := range mappings {
		key, value, _ := strings.Cut(mapping, "=")
		kind, status, _ := strings.Cut(key, ":")
		bucket, tone, _ := strings.Cut(value, ",")
		k := statusKey{kind, status}
		if _, duplicate := styles[k]; duplicate || status == "" || !slices.Contains(cfg.Types[kind].Statuses.Labels(), status) {
			return nil, fmt.Errorf("--kanban-map: expected a unique configured TYPE:STATUS, got %q", key)
		}
		validBucket := false
		for _, b := range workflow {
			if b.key == bucket && bucket != "" {
				validBucket = true
			}
		}
		if !validBucket || !slices.Contains([]string{"slate", "blue", "purple", "orange", "green", "yellow", "red", "teal", "indigo", "gray"}, tone) {
			return nil, fmt.Errorf("--kanban-map: unknown bucket or color in %q", value)
		}
		styles[k] = cardStyle{bucket, tone}
	}
	return styles, nil
}
