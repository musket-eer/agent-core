// Package agentschool provides the instructor API for the isolated school pilot.
package agentschool

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

const Prefix = "/api/v1/agent-school/"

type workspace struct {
	endpoint, key string
	client        *http.Client
}

func Register(handle func(string, http.HandlerFunc)) {
	if !Enabled() {
		return
	}
	handle(Prefix, configured().serve)
}
func Enabled() bool { return os.Getenv("AGENT_SCHOOL_ENABLED") != "false" }
func setting(name string) string {
	if value := os.Getenv("AGENT_SCHOOL_" + name); value != "" {
		return value
	}
	return os.Getenv("MCP_SUPABASE_" + strings.TrimPrefix(name, "SUPABASE_"))
}
func configured() workspace {
	root := strings.TrimRight(setting("SUPABASE_URL"), "/")
	api := workspace{root + "/rest/v1/rpc/agent_school_workspace", setting("ANON_KEY"), &http.Client{
		Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	// Explicit local sandbox only. Never redirect a learner session to an arbitrary HTTP host.
	if os.Getenv("AGENT_SCHOOL_LOCAL") == "true" {
		api.endpoint = "http://127.0.0.1:15431/rpc/agent_school_workspace"
		api.key = "local"
		return api
	}
	u, err := url.Parse(root)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		api.endpoint = ""
	}
	return api
}

func fail(w http.ResponseWriter, code int, reason string) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": reason})
}
func (a workspace) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	if a.endpoint == "" || a.key == "" {
		fail(w, 503, "not_configured")
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, Prefix), "/")
	action := ""
	var target, operation *uuid.UUID
	if len(parts) == 1 && parts[0] == "agents" {
		action = map[string]string{"GET": "agents", "POST": "register"}[r.Method]
	} else if len(parts) == 1 && parts[0] == "assignments" && r.Method == "GET" {
		action = "runs"
	} else if len(parts) == 1 && parts[0] == "courses" {
		action = map[string]string{"GET": "list", "POST": "create"}[r.Method]
	} else if len(parts) == 3 {
		id, err := uuid.Parse(parts[1])
		if err != nil {
			fail(w, 404, "not_found")
			return
		}
		target = &id
		if parts[0] == "agents" && parts[2] == "revoke" && r.Method == "POST" {
			action = "disable"
		} else if parts[0] == "assignments" && parts[2] == "evaluate" && r.Method == "POST" {
			action = "evaluate"
		} else if parts[0] == "courses" && parts[2] == "versions" {
			action = map[string]string{"GET": "versions", "POST": "draft"}[r.Method]
		} else if parts[0] == "versions" && r.Method == "POST" && (parts[2] == "certify" || parts[2] == "revoke") {
			action = parts[2]
		}
	}
	if action == "" {
		fail(w, 404, "not_found")
		return
	}
	body := map[string]json.RawMessage{}
	if r.Method == "POST" {
		id, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
		if err != nil {
			fail(w, 400, "invalid_request")
			return
		}
		operation = &id
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if err != nil || (len(raw) > 0 && json.Unmarshal(raw, &body) != nil) || body == nil {
			fail(w, 400, "invalid_request")
			return
		}
		for key := range body {
			if action == "register" && (key == "name" || key == "scope") || action == "evaluate" && key == "checks" || action == "create" && key == "title" || action == "draft" && (key == "baseRevision" || key == "steps" || key == "rubric") {
				continue
			}
			fail(w, 400, "invalid_request")
			return
		}
	}
	payload, _ := json.Marshal(map[string]any{"action": action, "target": target, "body": body, "operation_id": operation})
	if action == "agents" || action == "register" || action == "disable" || action == "runs" || action == "evaluate" {
		a.endpoint = strings.TrimSuffix(a.endpoint, "workspace") + "management"
	}
	a.forward(w, r, action, payload)
}

func Evidence(school string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		a := configured()
		if a.endpoint == "" || a.key == "" {
			fail(w, 503, "not_configured")
			return
		}
		var body map[string]json.RawMessage
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5600000))
		if r.Method != "POST" || err != nil || json.Unmarshal(raw, &body) != nil || len(body) != 1 || (body["ref"] == nil && body["entries"] == nil && body["prepare"] == nil && body["upload"] == nil && body["download"] == nil) || (len(raw) > 300000 && body["upload"] == nil) {
			fail(w, 400, "invalid_request")
			return
		}
		if body["prepare"] != nil && os.Getenv("AGENT_SCHOOL_LOCAL") == "true" {
			_ = json.NewEncoder(w).Encode(map[string]bool{"localDatabase": true})
			return
		}
		a.endpoint = strings.TrimSuffix(a.endpoint, "agent_school_workspace") + "course_evidence"
		payload, _ := json.Marshal(map[string]any{"school_name": school, "request_body": body})
		a.forward(w, r, "evidence", payload)
	}
}

func (a workspace) forward(w http.ResponseWriter, r *http.Request, action string, payload []byte) {
	req, err := http.NewRequestWithContext(r.Context(), "POST", a.endpoint, bytes.NewReader(payload))
	if err != nil {
		fail(w, 503, "unavailable")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", a.key)
	req.Header.Set("Authorization", r.Header.Get("Authorization"))
	resp, err := a.client.Do(req)
	if err != nil {
		fail(w, 503, "unavailable")
		return
	}
	defer resp.Body.Close()
	log.Printf("[AgentSchool] action=%s upstream_status=%d", action, resp.StatusCode)
	if resp.StatusCode == 401 {
		fail(w, 401, "SIGN_IN_REQUIRED")
		return
	}
	if resp.StatusCode == 403 {
		fail(w, 403, "forbidden")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var result struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err == nil && resp.StatusCode == 404 && json.Unmarshal(raw, &result) == nil && result.Code == "PGRST202" {
		fail(w, 503, "schema_unavailable")
		return
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("[AgentSchool] failed action=%s status=%d code=%.12q", action, resp.StatusCode, result.Code)
		fail(w, 503, "unavailable")
		return
	}
	if result.Error != "" {
		code := map[string]int{"forbidden": 403, "not_found": 404, "version_conflict": 409, "invalid_state": 409, "invalid_request": 400, "revoked": 409}[result.Error]
		if code == 0 {
			fail(w, 503, "unavailable")
			return
		}
		fail(w, code, result.Error)
		return
	}
	_, _ = w.Write(raw)
}

func Evaluation(school string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		a := configured()
		if a.endpoint == "" || a.key == "" {
			fail(w, 503, "not_configured")
			return
		}
		var body map[string]json.RawMessage
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 150000))
		if r.Method != "POST" || err != nil || json.Unmarshal(raw, &body) != nil || body["kind"] == nil {
			fail(w, 400, "invalid_request")
			return
		}
		a.endpoint = strings.TrimSuffix(a.endpoint, "agent_school_workspace") + "school_evaluation"
		payload, _ := json.Marshal(map[string]any{"school_name": school, "request_body": body})
		a.forward(w, r, "evaluation", payload)
	}
}
