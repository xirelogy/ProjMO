package planning

import "testing"

func TestEffortConversion(t *testing.T) {
	rules := DefaultEffortRules()
	for text, want := range map[string]int64{"0m": 0, "0.01m": 1, "0.1h": 6, "0.001h 0.1m": 1, "1.5d": 720, "1d 1h30m": 570, "1.01h": 61} {
		if got, err := rules.Minutes(text, true); err != nil || got != want {
			t.Errorf("%s: %d, %v", text, got, err)
		}
	}
	for _, bad := range []string{"", "8", "-5m", "2m 3m", "2m 1h", "1h30", "1e12d", "100000000000000000000000d", "NaNh", "2hours"} {
		if _, err := rules.Minutes(bad, true); err == nil {
			t.Error(bad)
		}
	}
	for _, bad := range []EffortRules{{HoursPerDay: 0, RoundingMinutes: 1, Rounding: "up"}, {HoursPerDay: 25, RoundingMinutes: 1, Rounding: "up"}, {HoursPerDay: 1.111, RoundingMinutes: 5, Rounding: "up"}, {HoursPerDay: 7, RoundingMinutes: 0, Rounding: "nearest"}, {HoursPerDay: 8, RoundingMinutes: 5, Rounding: "down"}} {
		if bad.Validate() == nil {
			t.Error(bad)
		}
	}
	rules = EffortRules{HoursPerDay: 7.5, RoundingMinutes: 5, Rounding: "up"}
	for _, tc := range []struct {
		input    string
		estimate bool
		want     int64
	}{{"1.5d", true, 675}, {"3m", true, 5}, {"3m", false, 3}, {"1.01h 2m", true, 65}} {
		if got, err := rules.Minutes(tc.input, tc.estimate); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := rules.Minutes("1.2m", false); err == nil {
		t.Fatal("inflated exact time")
	}
	rules.Rounding = "nearest"
	if n, _ := rules.Minutes("2.5m", true); n != 5 {
		t.Fatal(n)
	}
}

func TestEffortIntervals(t *testing.T) {
	r := EffortRules{HoursPerDay: 7.5, RoundingMinutes: 5, Rounding: "up"}
	for text, want := range map[string]Interval{"1m–6m": {5, 10}, "0m - 1d": {0, 450}, "12m–12m": Exact(15), "0m": Exact(0)} {
		if got, err := r.Convert(text, true); err != nil || got != want {
			t.Errorf("%s = %v, %v", text, got, err)
		}
	}
	for _, bad := range []string{"3m-2m", "1m-", "-1m", "1m–2m–3m", "0m–99999999999999999h"} {
		if _, err := r.Convert(bad, true); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := r.Convert("1m–3m", false); err == nil {
		t.Fatal("accepted spent range")
	}
	for _, raw := range []any{[]any{}, []any{1.0}, []any{1.0, 2.0, 3.0}, []any{-1.0, 0.0}, []any{1.0, 2.5}, []any{3.0, 2.0}, []any{0.0, float64(maxMinutes + 1)}, []any{0.0, "60"}} {
		if _, err := parseMinutes(raw, true, true); err == nil {
			t.Fatal(raw)
		}
	}
	pair := []any{0.0, 3.0}
	if _, err := parseMinutes(pair, false, true); err == nil {
		t.Fatal("spent range")
	}
	if _, err := parseMinutes(pair, true, false); err == nil {
		t.Fatal("legacy range")
	}
	a := Amount{Minutes: Exact(maxMinutes * 2)}
	one := Interval{0, 1}
	if a.Add(&one) == nil {
		t.Fatal("overflow")
	}
}
