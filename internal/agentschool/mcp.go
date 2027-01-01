package agentschool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"agent-core/internal/mcp"
)

const MCPPath = "/mcp/agent-school"

var credentialPattern = regexp.MustCompile("^mlas_[0-9a-f]{64}$")

func MCP(origins ...string) http.Handler { return configured().handler(origins...) }

func (a workspace) invoke(ctx context.Context, token, action string, args json.RawMessage) (map[string]any, error) {
	unavailable := errors.New("Agent School unavailable")
	if a.endpoint == "" || a.key == "" {
		return nil, unavailable
	}
	data, err := json.Marshal(map[string]any{"credential": token, "action": action, "args": args})
	if err != nil {
		return nil, errors.New("invalid_request")
	}
	endpoint := strings.TrimSuffix(a.endpoint, "workspace") + "runtime"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", a.key)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer resp.Body.Close()
	var result map[string]any
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&result) != nil || result == nil {
		return nil, unavailable
	}
	if reason, ok := result["error"]; ok {
		switch reason {
		case "forbidden", "not_found", "invalid_state", "revoked", "invalid_request", "version_conflict":
			return nil, errors.New(reason.(string))
		}
		return nil, unavailable
	}
	return result, nil
}

func (a workspace) handler(origins ...string) http.Handler {
	auth := func(ctx context.Context, token string) (string, error) {
		if !credentialPattern.MatchString(token) {
			return "", errors.New("agent credential required")
		}
		result, err := a.invoke(ctx, token, "identity", json.RawMessage("{}"))
		if err != nil {
			return "", err
		}
		id, _ := result["id"].(string)
		scope, _ := result["scope"].(string)
		if id == "" || (scope != "read" && scope != "run") {
			return "", errors.New("forbidden")
		}
		return scope + ":" + id, nil
	}
	var tools []mcp.Tool
	for _, spec := range []struct {
		name, description string
		run, write        bool
		fields            []string
	}{
		{"discover_courses", "List certified curriculum versions in this workspace.", false, false, []string{}},
		{"get_course_version", "Read the steps and rubric of a certified version.", false, false, []string{"versionId"}},
		{"start_assignment", "Pin a certified version. Use a new operationId UUID per attempt and reuse it for retries.", true, true, []string{"versionId", "operationId"}},
		{"submit_execution_evidence", "Submit an external execution ID and redacted text evidence for instructor review. Reuse operationId for retries.", true, true, []string{"runId", "operationId", "executionId", "artifact"}},
		{"get_evaluation_result", "Read your own instructor evaluation and revocation status.", true, false, []string{"runId"}},
	} {
		props := map[string]any{}
		for _, field := range spec.fields {
			schema := map[string]any{"type": "string", "minLength": 1}
			switch field {
			case "artifact":
				schema["maxLength"] = 8000
			case "executionId":
				schema["maxLength"] = 128
			default:
				schema["format"] = "uuid"
			}
			props[field] = schema
		}
		tools = append(tools, mcp.Tool{Name: spec.name, Description: spec.description, ReadOnly: !spec.write,
			InputSchema: map[string]any{"type": "object", "properties": props, "required": spec.fields, "additionalProperties": false},
			Allowed:     func(l mcp.Learner) bool { return !spec.run || strings.HasPrefix(l.ID, "run:") },
			Call: func(ctx context.Context, l mcp.Learner, args json.RawMessage) (any, error) {
				var values map[string]string
				if json.Unmarshal(args, &values) != nil || len(values) != len(spec.fields) {
					return nil, errors.New("invalid_request")
				}
				for _, field := range spec.fields {
					if strings.TrimSpace(values[field]) == "" {
						return nil, errors.New("invalid_request")
					}
				}
				return a.invoke(ctx, l.AccessToken, spec.name, args)
			}})
	}
	return mcp.NewHandler(auth, tools, origins...)
}
