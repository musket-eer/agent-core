package chatgpt

import (
	"agent-core/internal/lessonharness"
	"encoding/json"
	"math"
)

type experiment struct {
	Label   string                     `json:"label"`
	Value   float64                    `json:"value"`
	Plan    *lessonharness.DisplayPlan `json:"displayPlan"`
	Metrics []lessonharness.Metric     `json:"metrics,omitempty"`
}

// Change one parameter at a time. The same bounded harness computes all samples
// and validates every label, including the alternatives shown only in the app.
func experiments(base lessonharness.Result) []experiment {
	var params map[string]any
	if len(base.Controls) == 0 || json.Unmarshal(base.Request.Params, &params) != nil {
		return nil
	}
	var variants []experiment
	for _, control := range base.Controls {
		original, ok := params[control.Key].(float64)
		if !ok {
			continue
		}
		delta := math.Max(control.Step*10, math.Abs(original)*.25)
		for _, sign := range []float64{-1, 1} {
			value := math.Round(math.Max(control.Min, math.Min(control.Max, original+sign*delta))*1000) / 1000
			if value == original {
				continue
			}
			params[control.Key] = value
			req := base.Request
			req.Params, _ = json.Marshal(params)
			raw, _ := json.Marshal(req)
			sample, err := lessonharness.Execute(raw)
			if err == nil {
				variants = append(variants, experiment{control.Label, value, sample.DisplayPlan, sample.Metrics})
			}
		}
		params[control.Key] = original
	}
	return variants
}
