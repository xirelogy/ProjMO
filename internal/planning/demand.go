package planning

import (
	"errors"
)

// Demand is a read-only interpretation of a single accepted contribution.
// Keep the source even for zeroes so clients can distinguish an explicit
// zero, work outside the open scope and an exhausted estimate.
type taskDemand struct {
	Class   string    `json:"class"`
	Source  string    `json:"source"`
	Minutes *Interval `json:"minutes"`
}

func (row Contribution) PlanningDemand() taskDemand {
	switch {
	case row.Category == "closed":
		return taskDemand{"excluded", "closed", nil}
	case row.Remaining != nil:
		return taskDemand{"known", "remaining_effort", row.Remaining}
	case row.Estimate == nil:
		return taskDemand{"unknown", "missing_estimate", nil}
	case row.Spent == nil || row.Spent.Max == 0:
		return taskDemand{"known", "effort", row.Estimate}
	case row.BudgetBalance.Max <= 0:
		return taskDemand{"unknown", "estimate_exhausted", nil}
	default:
		remaining := *row.BudgetBalance
		remaining.Min = max(0, remaining.Min)
		return taskDemand{"approximate", "effort_minus_spent", &remaining}
	}
}

type PlanningDemand struct {
	Exhausted          int      `json:"exhausted"`
	Unclassified       int      `json:"unclassified"`
	Known              int      `json:"known"`
	Approximate        int      `json:"approximate"`
	Unknown            int      `json:"unknown"`
	Closed             int      `json:"closed"`
	KnownMinutes       Interval `json:"known_minutes"`
	ApproximateMinutes Interval `json:"approximate_minutes"`
	CombinedMinutes    Interval `json:"combined_minutes"`
}

func (d *PlanningDemand) Add(row Contribution) error {
	v := row.Demand
	if row.Category == "" {
		d.Unclassified++
	}
	switch v.Class {
	case "known":
		d.Known++
		d.KnownMinutes = d.KnownMinutes.Add(*v.Minutes)
	case "approximate":
		d.Approximate++
		d.ApproximateMinutes = d.ApproximateMinutes.Add(*v.Minutes)
	case "unknown":
		d.Unknown++
		if v.Source == "estimate_exhausted" {
			d.Exhausted++
		}
	case "excluded":
		d.Closed++
	}
	d.CombinedMinutes = d.KnownMinutes.Add(d.ApproximateMinutes)
	if d.CombinedMinutes.Max > 2*maxMinutes {
		return errors.New("combined demand exceeds exact minute range")
	}
	return nil
}
