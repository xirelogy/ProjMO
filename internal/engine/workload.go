package engine

import (
	"errors"
	"fmt"

	"projmo/internal/planning"
)

type WorkloadArgs struct {
	IDs   []string `json:"ids" jsonschema:"Accepted task and batch IDs to combine once across all paths"`
	Limit string   `json:"limit,omitempty" jsonschema:"Temporary duration such as 8h. Never reserves capacity."`
	Basis string   `json:"basis,omitempty" jsonschema:"Compare effort (default), explicit remaining_effort or mixed planning demand"`
}

// Build a lookup once for the request. Only the accepted graph determines
// effort. Observed changes are signalled independently, even on a sub-batch.
type effortIndex struct {
	engine *Engine
	paths  map[string]string
}

func (e *Engine) EffortIndex() *effortIndex {
	index := &effortIndex{e, map[string]string{}}
	for _, d := range e.Accepted {
		if d.ID != "" {
			index.paths[d.ID] = d.Path
		}
	}
	return index
}

func (idx *effortIndex) Summarize(ids []string) (*planning.WorkloadSummary, error) {
	e := idx.engine
	s := &planning.WorkloadSummary{Contributions: []planning.Contribution{}}
	seen := map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if seen[id] {
			return nil
		}
		seen[id] = true
		d, ok := e.Accepted[idx.paths[id]]
		if !ok {
			return fmt.Errorf("unknown accepted record %q", id)
		}
		if e.State(d.Path) != "accepted" {
			s.Pending = append(s.Pending, id)
		}
		def := e.Config.Types[d.Type]
		if def.Batch {
			members, _ := d.Fields["members"].([]any)
			for _, member := range members {
				child, _ := member.(string)
				if err := visit(child); err != nil {
					return err
				}
			}
			return nil
		}
		if !def.Task {
			s.Excluded = append(s.Excluded, id)
			return nil
		}
		v, err := planning.ParseEffort(d, e.rangesEnabled())
		if err != nil {
			return err
		}
		row := planning.Contribution{BatchMember: e.member(d), TaskEffort: v}
		if v.Estimate != nil && v.Spent != nil {
			balance := v.Estimate.Subtract(*v.Spent)
			row.BudgetBalance = &balance
		}
		if v.Remaining != nil && v.Spent != nil {
			forecast := v.Remaining.Add(*v.Spent)
			row.Forecast = &forecast
		}
		for _, pair := range []struct {
			total *planning.Amount
			value *planning.Interval
		}{
			{&s.Estimate, v.Estimate}, {&s.Spent, v.Spent}, {&s.Remaining, v.Remaining}, {&s.Forecast, row.Forecast}, {&s.BudgetBalance, row.BudgetBalance},
		} {
			if err := pair.total.Add(pair.value); err != nil {
				return err
			}
		}
		row.Demand = row.PlanningDemand()
		if err := s.Demand.Add(row); err != nil {
			return err
		}
		s.Contributions = append(s.Contributions, row)
		for _, target := range v.ImplementedBy {
			if err := visit(target); err != nil {
				return err
			}
		}
		return nil
	}
	for _, id := range ids {
		d := e.Accepted[idx.paths[id]]
		if def := e.Config.Types[d.Type]; !def.Task && !def.Batch {
			return nil, fmt.Errorf("expected an accepted task or batch ID, got %q", id)
		}
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (e *Engine) Workload(a WorkloadArgs) (map[string]any, error) {
	if len(a.IDs) == 0 {
		return nil, errors.New("supply at least one task or batch ID")
	}
	s, err := e.EffortIndex().Summarize(a.IDs)
	if err != nil {
		return nil, err
	}
	minutes, provisional := s.Estimate.Minutes, s.Estimate.Unknown > 0
	switch a.Basis {
	case "", "effort":
		a.Basis = "effort"
	case "remaining_effort":
		minutes, provisional = s.Remaining.Minutes, s.Remaining.Unknown > 0
	case "mixed":
		minutes = s.Demand.CombinedMinutes
		provisional = s.Demand.Approximate > 0 || s.Demand.Unknown > 0 || s.Demand.Unclassified > 0
	default:
		return nil, errors.New("basis must be effort, remaining_effort or mixed")
	}
	result := map[string]any{"summary": s, "unit": "minutes", "basis": a.Basis}
	if a.Limit != "" {
		limit, err := e.Config.EffortRules().Minutes(a.Limit, false)
		if err != nil {
			return nil, err
		}
		result["limit_minutes"] = limit
		result["assessment"] = minutes.Assessment(limit)
		if (a.Basis == "mixed" && s.Demand.Known+s.Demand.Approximate == 0) || (a.Basis == "effort" && s.Estimate.Known == 0) || (a.Basis == "remaining_effort" && s.Remaining.Known == 0) {
			result["assessment"] = "unknown"
		}
		result["balance_minutes"] = planning.Exact(limit).Subtract(minutes).Value()
		if a.Basis == "mixed" {
			result["known_balance_minutes"] = planning.Exact(limit).Subtract(s.Demand.KnownMinutes).Value()
		}
		result["provisional"] = provisional || len(s.Excluded) > 0 || len(s.Pending) > 0
	}
	return result, nil
}

func (e *Engine) addWorkload(result map[string]any, path string) error {
	d := e.Accepted[path]
	def := e.Config.Types[d.Type]
	if d.ID == "" || (!def.Batch && !def.Task) || e.Config.Schema() < 5 {
		return nil
	}
	s, err := e.EffortIndex().Summarize([]string{d.ID})
	if err != nil {
		return err
	}
	result["workload"] = s
	return nil
}
