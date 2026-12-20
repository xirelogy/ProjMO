package engine

import (
	"errors"

	"projmo/internal/planning"
)

func (e *Engine) ConvertEffort(a planning.ConvertEffortArgs) (map[string]any, error) {
	if a.Field == "" {
		a.Field = "effort"
	}
	if a.Field != "effort" && a.Field != "spent_effort" && a.Field != "remaining_effort" {
		return nil, errors.New("unknown effort field")
	}
	rules := e.Config.EffortRules()
	n, err := rules.Convert(a.Value, a.Field != "spent_effort")
	if err != nil {
		return nil, err
	}
	return map[string]any{"field": a.Field, "minutes": n.Value(), "display": n.Hours(), "rules": rules}, nil
}
