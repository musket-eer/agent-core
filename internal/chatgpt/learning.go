package chatgpt

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"agent-core/internal/lessonharness"
	"agent-core/internal/mcp"
)

func text(max int) map[string]any {
	return map[string]any{"type": "string", "minLength": 1, "maxLength": max}
}
func write(name, desc string, fields map[string]any, required ...string) spec {
	fields["operation_id"] = id()
	return spec{name, desc + " Ask for confirmation before saving. Use a fresh operation_id UUID and reuse it only for identical retries.", true, fields, append(required, "operation_id")}
}
func learning() []spec {
	unit := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"title": text(150), "objective": text(2000), "assessment": text(1000)}, "required": []string{"title", "objective", "assessment"}}
	visual := map[string]any{"type": "object", "properties": map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"diagram", "function_plot", "projectile", "calculation", "map"}}, "title": text(120), "params": map[string]any{"type": "object"}}, "required": []string{"kind", "title", "params"}, "additionalProperties": false}
	return []spec{
		write("create_course", "Design and save a Human School course with ordered lessons. Show the proposed outline first.", map[string]any{"title": text(150), "description": text(2000), "units": map[string]any{"type": "array", "items": unit, "minItems": 1, "maxItems": 30}}, "title", "description", "units"),
		{"generate_lesson", "Read an owned lesson and build a tutorial from your explanation and worked example. Supply a visual where useful: function_plot params {a,b,c,xMin,xMax}, projectile {speed,angle,gravity}, diagram {nodes:[{id,label}],edges:[{from,to}]}. For calculation use {operation,a,b} with add, subtract, multiply, divide, power or sqrt. For map use {nodes:[{id,label,lat,lon}],edges:[{from,to}]}. The viewer animates validated plans and offers parameter comparisons.", false, map[string]any{"lesson_id": id(), "explanation": text(4000), "example": text(2000), "visual": visual}, []string{"lesson_id", "explanation", "example"}},
		write("update_course", "Edit my course title or description. Supply at least one changed field.", map[string]any{"course_id": id(), "title": text(150), "description": text(2000)}, "course_id"),
		write("create_task", "Create a task, optionally linked to my course or project. Use RFC3339 for deadline.", map[string]any{"title": text(240), "course_id": id(), "project_id": id(), "deadline": map[string]any{"type": "string", "format": "date-time"}}, "title"),
		write("complete_lesson", "Record my completion in lesson order and sync progress. This does not grant certification.", map[string]any{"lesson_id": id()}, "lesson_id"),
		write("record_reflection", "Save the learner's approved reflection for today.", map[string]any{"entry": text(5000)}, "entry"),
		write("set_task_status", "Update one active task.", map[string]any{"task_id": id(), "status": map[string]any{"type": "string", "enum": []string{"todo", "in_progress", "done"}}}, "task_id", "status"),
		write("start_practice", "Start objective recognition practice using different objectives from the same course. Present choices numbered from 1.", map[string]any{"lesson_id": id()}, "lesson_id"),
		write("submit_practice", "Grade the learner's chosen 1-based option once. Practice does not confer certification.", map[string]any{"attempt_id": id(), "choice": map[string]any{"type": "integer", "minimum": 1, "maximum": 4}}, "attempt_id", "choice"),
	}
}

func validField(schema map[string]any, v any) bool {
	switch schema["type"] {
	case "string":
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return false
		}
		if schema["format"] == "date-time" {
			_, err := time.Parse(time.RFC3339, s)
			return err == nil
		}
		if max, ok := schema["maxLength"].(int); ok && utf8.RuneCountInString(s) > max {
			return false
		}
		if choices, ok := schema["enum"].([]string); ok {
			for _, x := range choices {
				if s == x {
					return true
				}
			}
			return false
		}
	case "integer":
		n, ok := v.(float64)
		return ok && n == float64(int(n)) && n >= float64(schema["minimum"].(int)) && n <= float64(schema["maximum"].(int))
	case "array":
		a, ok := v.([]any)
		if !ok || len(a) < schema["minItems"].(int) || len(a) > schema["maxItems"].(int) {
			return false
		}
		for _, x := range a {
			if !validField(schema["items"].(map[string]any), x) {
				return false
			}
		}
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			return false
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			for _, key := range schema["required"].([]string) {
				if obj[key] == nil {
					return false
				}
			}
			for k, x := range obj {
				f, ok := props[k].(map[string]any)
				if !ok || !validField(f, x) {
					return false
				}
			}
		}
	}
	return true
}
func tutorial(data json.RawMessage, args map[string]any) (any, error) {
	lesson := map[string]any{"curriculum": data, "explanation": args["explanation"], "worked_example": args["example"]}
	if v := args["visual"]; v != nil {
		raw, _ := json.Marshal(v)
		plan, err := lessonharness.Execute(raw)
		if err != nil {
			return nil, errors.New("Invalid visual parameters. Check dimensions, ranges and node IDs.")
		}
		lesson["visual"] = plan
		if plan.Kind == "function_plot" || plan.Kind == "projectile" || plan.Kind == "diagram" {
			picture, err := preview(plan)
			if err != nil {
				return nil, errors.New("Unable to draw lesson preview.")
			}
			return mcp.Illustrated{Lesson: lesson, PNG: picture, Experiments: experiments(plan)}, nil
		}
		if plan.Kind == "calculation" {
			return mcp.Illustrated{Lesson: lesson, Experiments: experiments(plan)}, nil
		}
	}
	return lesson, nil
}
