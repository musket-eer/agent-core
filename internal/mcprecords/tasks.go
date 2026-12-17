package mcprecords

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"agent-core/internal/mcp"
)

func (s store) setTaskStatusTool() mcp.Tool {
	return mcp.Tool{
		Name: "set_task_status", Description: "Set an existing task to todo, in progress, or done after the learner approves. Updating to the same status can be repeated safely.",
		InputSchema: objectSchema(map[string]any{
			"task_id": map[string]any{"type": "string", "format": "uuid"},
			"status":  map[string]any{"type": "string", "enum": []string{"todo", "in_progress", "done"}},
		}, "task_id", "status"),
		Call: func(ctx context.Context, learner mcp.Learner, raw json.RawMessage) (any, error) {
			var in struct {
				TaskID string `json:"task_id"`
				Status string `json:"status"`
			}
			if err := arguments(raw, &in); err != nil {
				return nil, err
			}
			if !validID(in.TaskID) || (in.Status != "todo" && in.Status != "in_progress" && in.Status != "done") {
				return nil, errors.New("Choose a valid task ID and one of todo, in_progress, or done.")
			}

			scope := url.Values{
				"id": {"eq." + in.TaskID}, "user_id": {"eq." + learner.ID}, "deleted_at": {"is.null"},
			}
			complete := in.Status == "done"
			payload := map[string]any{"status": in.Status, "completed": complete, "completed_at": nil}
			// Write only when the stored status or completion fields need to
			// change. A retry must preserve an existing completion timestamp.
			stale := "status.is.null,status.neq." + in.Status
			if complete {
				payload["completed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
				stale += ",completed.eq.false,completed_at.is.null"
			} else {
				stale += ",completed.eq.true,completed_at.not.is.null"
			}
			scope.Set("or", "("+stale+")")
			result, _, err := s.request(ctx, learner, http.MethodPatch, s.supabase.JoinPath("rest", "v1", tasks),
				scope, "return=representation", payload)
			if err != nil {
				return nil, errors.New("Couldn’t change the task status. You can retry safely.")
			}
			var updated []json.RawMessage
			if err := json.Unmarshal(result, &updated); err != nil || updated == nil {
				return nil, errUnavailable
			}
			if len(updated) > 0 {
				return updated[0], nil
			}

			scope.Del("or")
			scope.Set("limit", "1")
			saved, err := s.rows(ctx, learner, tasks, scope)
			if err != nil {
				return nil, err
			}
			if len(saved) == 0 {
				return nil, errors.New("This task wasn’t found in your active tasks.")
			}
			var state struct {
				Status string `json:"status"`
			}
			if err := json.Unmarshal(saved[0], &state); err != nil || state.Status != in.Status {
				return nil, errors.New("The task status couldn’t be confirmed. Try again.")
			}
			return saved[0], nil
		},
	}
}
