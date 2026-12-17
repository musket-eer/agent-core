// Package mcprecords exposes a fixed set of MostLearned actions to learner-authenticated MCP clients.
package mcprecords

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"agent-core/internal/mcp"

	"github.com/google/uuid"
)

type Config struct {
	SupabaseURL     string
	SupabaseAnonKey string
	AgentCoreURL    string
}

type store struct {
	supabase  *url.URL
	agentCore *url.URL
	anonKey   string
	http      *http.Client
}

const (
	courses     = "ml_courses_staging"
	units       = "ml_units_staging"
	projects    = "ml_projects_staging"
	milestones  = "ml_project_milestones"
	tasks       = "ml_tasks_staging"
	reflections = "ml_learning_reflections_staging"
	prompts     = "ml_generated_prompts"
	oldPrompts  = "ml_project_generated_prompts"
	videos      = "ml_video_library_staging"

	maxResponseBytes = 4 << 20
)

var errUnavailable = errors.New("MostLearned records couldn’t load. Try again.")

// Tools builds the catalogue once. Every call supplies its own learner context.
func Tools(config Config) ([]mcp.Tool, error) {
	s, err := newStore(config)
	if err != nil {
		return nil, err
	}
	return s.tools(), nil
}

func newStore(config Config) (*store, error) {
	supabase, err := endpoint(config.SupabaseURL)
	if err != nil {
		return nil, fmt.Errorf("SUPABASE_URL: %w", err)
	}
	if supabase.Scheme != "https" && supabase.Hostname() != "localhost" && supabase.Hostname() != "127.0.0.1" && supabase.Hostname() != "::1" {
		return nil, errors.New("SUPABASE_URL must use HTTPS outside localhost")
	}
	// Supabase's public keys can use either the publishable prefix or a legacy
	// anon JWT. Do not let a misconfigured server elevate database access.
	anonKey := strings.TrimSpace(config.SupabaseAnonKey)
	if !isPublicKey(anonKey) {
		return nil, errors.New("SUPABASE_ANON_KEY must be a publishable or legacy anon key")
	}
	s := store{
		supabase: supabase,
		anonKey:  anonKey,
		http: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	if config.AgentCoreURL != "" {
		s.agentCore, err = endpoint(config.AgentCoreURL)
		if err != nil {
			return nil, fmt.Errorf("AGENT_CORE_URL: %w", err)
		}
	}
	return &s, nil
}

func (s store) tools() []mcp.Tool {
	tools := s.listTools()
	if s.agentCore != nil {
		tools = append(tools, s.searchYouTubeTool())
	}
	return append(tools, s.saveVideoTool(), s.setTaskStatusTool())
}

func endpoint(value string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" ||
		u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("provide an HTTP or HTTPS origin")
	}
	return u, nil
}

func isPublicKey(key string) bool {
	if suffix, ok := strings.CutPrefix(key, "sb_publishable_"); ok {
		return suffix != ""
	}
	parts := strings.Split(key, ".")
	if len(parts) != 3 {
		return false
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	var role struct {
		Role string `json:"role"`
	}
	return err == nil && json.Unmarshal(claims, &role) == nil && role.Role == "anon"
}

func (s store) request(
	ctx context.Context,
	learner mcp.Learner,
	method string,
	target *url.URL,
	query url.Values,
	prefer string,
	payload any,
) (json.RawMessage, int, error) {
	if learner.ID == "" || learner.AccessToken == "" {
		return nil, 0, errors.New("Sign in to access your MostLearned records.")
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, errUnavailable
		}
		body = bytes.NewReader(encoded)
	}
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, 0, errUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+learner.AccessToken)
	req.Header.Set("Accept", "application/json")
	if target.Host == s.supabase.Host && target.Scheme == s.supabase.Scheme {
		req.Header.Set("apikey", s.anonKey)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if prefer != "" {
		req.Header.Set("Prefer", prefer)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, 0, errUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, errUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes || !json.Valid(raw) {
		return nil, resp.StatusCode, errUnavailable
	}
	return json.RawMessage(raw), resp.StatusCode, nil
}

func (s store) rows(
	ctx context.Context,
	learner mcp.Learner,
	table string,
	query url.Values,
) ([]json.RawMessage, error) {
	raw, _, err := s.request(ctx, learner, http.MethodGet, s.supabase.JoinPath("rest", "v1", table), query, "", nil)
	if err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil || rows == nil {
		return nil, errUnavailable
	}
	return rows, nil
}

// requireOwned also protects tables whose ownership comes from a parent row.
func (s store) requireOwned(ctx context.Context, learner mcp.Learner, table, ownerColumn, id string) error {
	rows, err := s.rows(ctx, learner, table, url.Values{
		"select": {"id"}, "limit": {"1"}, "id": {"eq." + id}, ownerColumn: {"eq." + learner.ID},
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errors.New("This course or project wasn’t found in your MostLearned records.")
	}
	return nil
}

func validID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && strings.EqualFold(id.String(), value)
}

func arguments(raw json.RawMessage, out any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if raw[0] != '{' {
		return errors.New("Provide a JSON object containing the tool arguments.")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return errors.New("The tool arguments don’t match the expected fields.")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return errors.New("Provide only one tool argument object.")
	}
	return nil
}

func objectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type": "object", "properties": properties, "additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}
