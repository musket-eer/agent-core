package mcprecords

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"

	"agent-core/internal/mcp"
)

type listConfig struct {
	name, description  string
	table, owner, sort string
	course, project    string
	require            string
}

type listArgs struct {
	CourseID  string `json:"course_id"`
	ProjectID string `json:"project_id"`
	Limit     *int   `json:"limit"`
	Offset    int    `json:"offset"`
}

func (s store) listTools() []mcp.Tool {
	configs := []listConfig{
		{name: "list_courses", description: "List the signed-in learner’s courses.", table: courses, owner: "owner_id", sort: "id.asc"},
		{name: "list_course_lessons", description: "List the lessons in one of the learner’s courses in curriculum order.", table: units, course: "course_id", require: "course_id", sort: "position.asc,id.asc"},
		{name: "list_projects", description: "List the learner’s projects, optionally scoped to a course.", table: projects, owner: "user_id", course: "course_id", sort: "created_at.desc,id.asc"},
		{name: "list_project_milestones", description: "List milestones and their checklists in one of the learner’s projects.", table: milestones, project: "project_id", require: "project_id", sort: "order_index.asc,id.asc"},
		{name: "list_tasks", description: "List active learner tasks, optionally scoped to a course or project.", table: tasks, owner: "user_id", course: "associated_course_id", project: "associated_project_id", sort: "created_at.desc,id.asc"},
		{name: "list_reflections", description: "List the learner’s recent reflections.", table: reflections, owner: "user_id", sort: "date.desc,id.asc"},
		{name: "list_prompts", description: "List saved learner prompts, optionally scoped to a course or project.", table: prompts, owner: "user_id", course: "context->>courseId", project: "context->>projectId", sort: "created_at.desc,id.asc"},
		{name: "list_project_prompts", description: "List prompts saved by the older project workflow, optionally scoped to a course or project.", table: oldPrompts, owner: "user_id", course: "course_id", project: "project_id", sort: "created_at.desc,id.asc"},
		{name: "list_saved_videos", description: "List the learner’s saved videos, optionally scoped to a course.", table: videos, owner: "user_id", course: "course_id", sort: "created_at.desc,id.asc"},
	}
	out := make([]mcp.Tool, 0, len(configs))
	for _, config := range configs {
		out = append(out, s.listTool(config))
	}
	return out
}

func (s store) listTool(config listConfig) mcp.Tool {
	props := map[string]any{
		"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
		"offset": map[string]any{"type": "integer", "minimum": 0, "default": 0},
	}
	if config.course != "" {
		props["course_id"] = map[string]any{"type": "string", "format": "uuid"}
	}
	if config.project != "" {
		props["project_id"] = map[string]any{"type": "string", "format": "uuid"}
	}
	var required []string
	if config.require != "" {
		required = []string{config.require}
	}

	return mcp.Tool{
		Name: config.name, Description: config.description, InputSchema: objectSchema(props, required...), ReadOnly: true,
		Call: func(ctx context.Context, learner mcp.Learner, raw json.RawMessage) (any, error) {
			var in listArgs
			if err := arguments(raw, &in); err != nil {
				return nil, err
			}
			limit := 20
			if in.Limit != nil {
				limit = *in.Limit
			}
			if limit < 1 || limit > 50 || in.Offset < 0 || in.Offset > math.MaxInt-limit {
				return nil, errors.New("Choose a limit of 1–50 and a valid nonnegative offset.")
			}
			if (config.require == "course_id" && in.CourseID == "") ||
				(config.require == "project_id" && in.ProjectID == "") {
				return nil, errors.New("Supply the required course or project ID.")
			}
			query := url.Values{
				"select": {"*"}, "order": {config.sort}, "limit": {strconv.Itoa(limit + 1)}, "offset": {strconv.Itoa(in.Offset)},
			}
			if config.owner != "" {
				query.Set(config.owner, "eq."+learner.ID)
			}
			if in.CourseID != "" {
				if config.course == "" || !validID(in.CourseID) {
					return nil, errors.New("This tool needs a valid course ID when filtering by course.")
				}
				if err := s.requireOwned(ctx, learner, courses, "owner_id", in.CourseID); err != nil {
					return nil, err
				}
				query.Set(config.course, "eq."+in.CourseID)
			}
			if in.ProjectID != "" {
				if config.project == "" || !validID(in.ProjectID) {
					return nil, errors.New("This tool needs a valid project ID when filtering by project.")
				}
				if err := s.requireOwned(ctx, learner, projects, "user_id", in.ProjectID); err != nil {
					return nil, err
				}
				query.Set(config.project, "eq."+in.ProjectID)
			}
			if config.table == tasks {
				query.Set("deleted_at", "is.null")
			}
			rows, err := s.rows(ctx, learner, config.table, query)
			if err != nil {
				return nil, err
			}
			result := make(map[string]any, 2)
			if len(rows) > limit {
				rows = rows[:limit]
				result["next_offset"] = in.Offset + limit
			}
			result["records"] = rows
			return result, nil
		},
	}
}
