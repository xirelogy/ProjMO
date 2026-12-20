package planning

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// Interval represents inclusive bounds in whole minutes. Exact quantities
// retain the existing scalar wire format, including an explicit zero.
type Interval struct{ Min, Max int64 }

func Exact(n int64) Interval { return Interval{n, n} }

func (i Interval) Value() any {
	if i.Min == i.Max {
		return i.Min
	}
	return [2]int64{i.Min, i.Max}
}

func (i Interval) MarshalJSON() ([]byte, error) { return json.Marshal(i.Value()) }

func (i Interval) Hours() string {
	if i.Min == i.Max {
		return Hours(i.Min)
	}
	return Hours(i.Min) + "–" + Hours(i.Max)
}

func (i Interval) Add(j Interval) Interval { return Interval{i.Min + j.Min, i.Max + j.Max} }

// Subtract reverses the bounds of the subtrahend.
func (i Interval) Subtract(j Interval) Interval { return Interval{i.Min - j.Max, i.Max - j.Min} }

func (i Interval) Assessment(limit int64) string {
	if i.Max <= limit {
		return "fits"
	}
	if i.Min > limit {
		return "exceeds"
	}
	return "may_fit"
}

func parseMinutes(raw any, estimate, ranges bool) (Interval, error) {
	values := []any{raw}
	if pair, ok := raw.([]any); ok {
		if !estimate {
			return Interval{}, errors.New("actual time must be a single value")
		}
		if !ranges {
			return Interval{}, errors.New("effort ranges require PMO schema 7 (upgrade --effort-ranges)")
		}
		if len(pair) != 2 {
			return Interval{}, errors.New("expected [minimum, maximum]")
		}
		values = pair
	}
	var out Interval
	for i, value := range values {
		n, ok := value.(float64)
		if !ok || n < 0 || n > maxMinutes || math.Trunc(n) != n {
			return Interval{}, errors.New("expected nonnegative whole engineering minutes")
		}
		if i == 0 {
			out.Min = int64(n)
		}
		out.Max = int64(n)
	}
	if out.Min > out.Max {
		return Interval{}, errors.New("minimum exceeds maximum")
	}
	return out, nil
}

// Convert compares the exact inputs before rounding either endpoint.
func (r EffortRules) Convert(input string, estimate bool) (Interval, error) {
	left, right, pair := strings.Cut(strings.ReplaceAll(input, "–", "-"), "-")
	if !pair {
		n, err := r.Minutes(input, estimate)
		return Exact(n), err
	}
	if !estimate {
		return Interval{}, errors.New("actual time must be a single duration")
	}
	lo, err := r.duration(left)
	if err != nil {
		return Interval{}, err
	}
	hi, err := r.duration(right)
	if err != nil {
		return Interval{}, err
	}
	if lo.Cmp(hi) > 0 {
		return Interval{}, errors.New("minimum exceeds maximum")
	}
	a, err := r.roundMinutes(lo, true)
	if err != nil {
		return Interval{}, err
	}
	b, err := r.roundMinutes(hi, true)
	return Interval{a, b}, err
}
