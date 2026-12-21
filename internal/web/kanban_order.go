package web

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"projmo/internal/catalog"
)

const (
	openStage = iota
	flatStage
	unmappedStage
	closedStage
)

type boardStage struct {
	group    int
	batch    bool
	previous []string
	depth    int
}

// Build from the entire catalog, including stages with no visible cards.
// A shared label belongs to open if any workflow still considers it open.
// Explicit groups take precedence over an unclassified list.
func mixedStages(cfg catalog.Config) map[string]*boardStage {
	stages := map[string]*boardStage{}
	keys := slices.Sorted(maps.Keys(cfg.Types))
	// Resolve the group first, then link consecutive stages within it.
	// A label already claimed by an earlier group can't split the chain.
	for _, group := range []int{openStage, closedStage, flatStage} {
		for _, key := range keys {
			def := cfg.Types[key]
			labels := def.Statuses.Flat
			switch group {
			case openStage:
				labels = def.Statuses.Groups["open"]
			case closedStage:
				labels = def.Statuses.Groups["closed"]
			}
			prev := ""
			for _, label := range labels {
				if label == "" {
					continue
				}
				s := stages[label]
				if s == nil {
					s = &boardStage{group: group}
					stages[label] = s
				}
				if s.group != group {
					continue
				}
				s.batch = s.batch || def.Batch
				if prev != "" && prev != label {
					s.previous = append(s.previous, prev)
				}
				prev = label
			}
		}
	}
	return stages
}

func mixedColumnOrder(cfg catalog.Config, preferred []string, cards map[string][]webItem) []string {
	stages := mixedStages(cfg)
	// Depth aligns parallel workflows. Visit in fixed order and ignore
	// back edges when two catalogs disagree about which stage comes first.
	var depth func(string) int
	depth = func(label string) int {
		s := stages[label]
		if s.depth != 0 {
			return s.depth
		}
		s.depth = -1
		level := 1
		for _, prev := range s.previous {
			level = max(level, depth(prev)+1)
		}
		s.depth = level
		return level
	}
	for _, label := range slices.Sorted(maps.Keys(stages)) {
		depth(label)
	}

	rank := map[string]int{}
	for i, label := range preferred {
		rank[label] = i - len(preferred)
	}
	var labels []string
	for label := range cards {
		if label == "" {
			continue
		}
		if stages[label] == nil {
			stages[label] = &boardStage{group: unmappedStage}
		}
		labels = append(labels, label)
	}
	slices.SortFunc(labels, func(a, b string) int {
		x, y := stages[a], stages[b]
		if n := cmp.Or(cmp.Compare(x.group, y.group), cmp.Compare(rank[a], rank[b]), cmp.Compare(x.depth, y.depth)); n != 0 {
			return n
		}
		// At the same step, show batch plans before their work and
		// finished work before the batches it completes.
		if x.batch != y.batch {
			if x.batch == (x.group != closedStage) {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return labels
}
