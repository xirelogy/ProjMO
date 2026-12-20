package planning

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"projmo/internal/document"
)

// Rules apply to input conversion only. Accepted minutes never change when
// the project adopts a different engineering day or estimate increment.
type EffortRules struct {
	HoursPerDay     float64 `json:"hours_per_day" yaml:"hours_per_day"`
	RoundingMinutes int     `json:"rounding_minutes" yaml:"rounding_minutes"`
	Rounding        string  `json:"rounding" yaml:"rounding" jsonschema:"up or nearest"`
}

func DefaultEffortRules() EffortRules { return EffortRules{8, 1, "up"} }

func (r EffortRules) Validate() error {
	minutes := r.HoursPerDay * 60
	if !(minutes >= 1 && minutes <= 1440) || math.Abs(minutes-math.Round(minutes)) > 1e-8 {
		return errors.New("hours_per_day must represent 1 to 1440 whole minutes")
	}
	if r.RoundingMinutes < 1 || r.RoundingMinutes > 1440 || (r.Rounding != "up" && r.Rounding != "nearest") {
		return errors.New("use rounding up or nearest and rounding_minutes from 1 to 1440")
	}
	return nil
}

type ConvertEffortArgs struct {
	Value string `json:"value" jsonschema:"Supplied duration such as 1.5d, 1h 30m or 2h–4h"`
	Field string `json:"field,omitempty" jsonschema:"effort (default), remaining_effort or spent_effort"`
}

var durationPart = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([dhm])`)

// Decimal input is exact until the single rounding step. A limit and
// reported time must be whole minutes and are never rounded up.
func (r EffortRules) Minutes(input string, estimate bool) (int64, error) {
	total, err := r.duration(input)
	if err != nil {
		return 0, err
	}
	return r.roundMinutes(total, estimate)
}

func (r EffortRules) duration(input string) (*big.Rat, error) {
	rest := strings.TrimSpace(input)
	if rest == "" || len(input) > 128 {
		return nil, errors.New("supply a duration such as 1.5d or 1h 30m")
	}
	total := new(big.Rat)
	last := -1
	for rest != "" {
		m := durationPart.FindStringSubmatch(rest)
		if m == nil || strings.IndexByte("dhm", m[2][0]) <= last {
			return nil, fmt.Errorf("invalid duration %q, use d, h, m once each in order", input)
		}
		last = strings.IndexByte("dhm", m[2][0])
		unit := []int64{int64(math.Round(r.HoursPerDay * 60)), 60, 1}[last]
		n, ok := new(big.Rat).SetString(m[1])
		if !ok {
			return nil, errors.New("invalid duration")
		}
		total.Add(total, n.Mul(n, big.NewRat(unit, 1)))
		rest = strings.TrimSpace(rest[len(m[0]):])
	}
	return total, nil
}

func (r EffortRules) roundMinutes(total *big.Rat, estimate bool) (int64, error) {
	if !estimate && !total.IsInt() {
		return 0, errors.New("supply whole minutes for spent effort or planning limits")
	}
	step := int64(1)
	if estimate {
		step = int64(r.RoundingMinutes)
	}
	total.Quo(total, big.NewRat(step, 1))
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(total.Num(), total.Denom(), rem)
	if rem.Sign() != 0 && (r.Rounding == "up" || rem.Lsh(rem, 1).Cmp(total.Denom()) >= 0) {
		q.Add(q, big.NewInt(1))
	}
	q.Mul(q, big.NewInt(step))
	if !q.IsInt64() || q.Int64() > maxMinutes {
		return 0, errors.New("duration too large")
	}
	return q.Int64(), nil
}

func Hours(n int64) string {
	s := strconv.FormatFloat(float64(n)/60, 'f', 2, 64)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".") + "h"
}

// Leave room for derived sums and stay within exact JSON integer precision.
const maxMinutes = 1<<52 - 1

type TaskEffort struct {
	Estimate      *Interval `json:"effort"`
	Spent         *Interval `json:"spent_effort"`
	Remaining     *Interval `json:"remaining_effort"`
	ImplementedBy []string  `json:"implemented_by,omitempty"`
}

func HasEffortFields(d document.Doc) bool {
	for _, k := range []string{"effort", "spent_effort", "remaining_effort", "implemented_by"} {
		if _, ok := d.Fields[k]; ok {
			return true
		}
	}
	return false
}

func ParseEffort(d document.Doc, ranges bool) (TaskEffort, error) {
	var out TaskEffort
	for _, f := range []struct {
		key  string
		dest **Interval
	}{{"effort", &out.Estimate}, {"spent_effort", &out.Spent}, {"remaining_effort", &out.Remaining}} {
		if raw, exists := d.Fields[f.key]; exists {
			minutes, err := parseMinutes(raw, f.key != "spent_effort", ranges)
			if err != nil {
				return out, fmt.Errorf("%s: %s: %w", d.Path, f.key, err)
			}
			*f.dest = &minutes
		}
	}
	if raw, exists := d.Fields["implemented_by"]; exists {
		ids, ok := raw.([]any)
		if !ok {
			return out, fmt.Errorf("%s: implemented_by must be a list of task IDs", d.Path)
		}
		seen := map[string]bool{}
		for _, v := range ids {
			id, _ := v.(string)
			if id == "" || seen[id] {
				return out, fmt.Errorf("%s: invalid or duplicate implemented_by ID %v", d.Path, v)
			}
			seen[id] = true
			out.ImplementedBy = append(out.ImplementedBy, id)
		}
	}
	return out, nil
}
