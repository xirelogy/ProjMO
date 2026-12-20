package planning

import (
	"errors"
)

type Contribution struct {
	Demand taskDemand `json:"planning_demand"`
	BatchMember
	TaskEffort
	BudgetBalance *Interval `json:"budget_balance"`
	Forecast      *Interval `json:"forecast_total"`
}

type Amount struct {
	Known   int      `json:"known"`
	Minutes Interval `json:"minutes"`
	Unknown int      `json:"unknown"`
}

func (a *Amount) Add(n *Interval) error {
	if n == nil {
		a.Unknown++
		return nil
	}
	a.Known++
	a.Minutes = a.Minutes.Add(*n)
	if a.Minutes.Max > 2*maxMinutes || a.Minutes.Min < -2*maxMinutes {
		return errors.New("combined effort exceeds exact minute range")
	}
	return nil
}

type WorkloadSummary struct {
	Demand        PlanningDemand `json:"planning_demand"`
	Estimate      Amount         `json:"effort"`
	Spent         Amount         `json:"spent_effort"`
	Remaining     Amount         `json:"remaining_effort"`
	Forecast      Amount         `json:"forecast_total"`
	BudgetBalance Amount         `json:"budget_balance"`
	Contributions []Contribution `json:"contributions"`
	Excluded      []string       `json:"excluded_ids,omitempty"`
	Pending       []string       `json:"pending_ids,omitempty"`
}
