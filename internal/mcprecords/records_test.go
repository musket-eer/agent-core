package mcprecords

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-core/internal/mcp"
)

const (
	learnerID = "de10c52e-8e46-4d63-9b44-9c954de36547"
	courseID  = "28f06921-aeca-44eb-969a-8f5845bda339"
	anonKey   = "sb_publishable_test"
)

func toolNamed(t *testing.T, tools []mcp.Tool, name string) mcp.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("missing tool %s", name)
	return mcp.Tool{}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func stubbedTools(t *testing.T, handler http.Handler) []mcp.Tool {
	t.Helper()
	s, err := newStore(Config{SupabaseURL: "https://project.example", SupabaseAnonKey: anonKey})
	if err != nil {
		t.Fatal(err)
	}
	s.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, r)
		return recorder.Result(), nil
	})
	return s.tools()
}

func TestCourseLessonsUseLearnerTokenAndParentOwnership(t *testing.T) {
	allowed := false
	sawUnits := false
	tools := stubbedTools(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer learner-session" || r.Header.Get("apikey") != anonKey {
			t.Error("missing learner token or public application key")
		}
		switch r.URL.Path {
		case "/rest/v1/ml_courses_staging":
			if r.URL.Query().Get("owner_id") != "eq."+learnerID || r.URL.Query().Get("id") != "eq."+courseID {
				t.Errorf("unexpected parent filter: %s", r.URL.RawQuery)
			}
			if allowed {
				io.WriteString(w, `[{"id":"`+courseID+`"}]`)
			} else {
				io.WriteString(w, "[]")
			}
		case "/rest/v1/ml_units_staging":
			sawUnits = true
			if r.URL.Query().Get("course_id") != "eq."+courseID {
				t.Errorf("unexpected lessons filter: %s", r.URL.RawQuery)
			}
			io.WriteString(w, `[{"title":"First lesson"},{"title":"Second lesson"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	list := toolNamed(t, tools, "list_course_lessons")
	learner := mcp.Learner{ID: learnerID, AccessToken: "learner-session"}
	args := json.RawMessage(`{"course_id":"` + courseID + `","limit":1}`)
	if _, err := list.Call(context.Background(), learner, args); err == nil || sawUnits {
		t.Fatalf("unauthorized course returned lessons: err=%v, fetched=%t", err, sawUnits)
	}

	allowed = true
	result, err := list.Call(context.Background(), learner, args)
	if err != nil || !sawUnits {
		t.Fatalf("owned course failed: err=%v, fetched=%t", err, sawUnits)
	}
	rows := result.(map[string]any)
	if len(rows["records"].([]json.RawMessage)) != 1 || rows["next_offset"] != 1 {
		t.Fatalf("unexpected page %v", result)
	}
}

func TestMCPKeyRejectsServiceRole(t *testing.T) {
	serviceRole := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"role":"service_role"}`)) + ".signature"
	for _, key := range []string{serviceRole, "sb_secret_test"} {
		if _, err := Tools(Config{SupabaseURL: "https://project.example", SupabaseAnonKey: key}); err == nil {
			t.Fatalf("privileged configuration was accepted")
		}
	}
}

func TestSaveVideoIsIdempotent(t *testing.T) {
	const id = "abcdefghijk"
	var saved json.RawMessage
	numberOfWrites := 0
	tools := stubbedTools(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/v1/ml_courses_staging":
			io.WriteString(w, `[{"id":"`+courseID+`"}]`)
		case "/rest/v1/ml_video_library_staging":
			if r.Method == http.MethodGet {
				if r.URL.Query().Get("user_id") != "eq."+learnerID {
					t.Error("saved videos are not scoped to the learner")
				}
				if saved == nil {
					io.WriteString(w, "[]")
					return
				}
				io.WriteString(w, "["+string(saved)+"]")
				return
			}
			numberOfWrites++
			if r.URL.Query().Get("on_conflict") != "id" || !strings.Contains(r.Header.Get("Prefer"), "ignore-duplicates") {
				t.Error("video insert can duplicate a concurrent save")
			}
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			var row struct {
				ID       string `json:"id"`
				Owner    string `json:"user_id"`
				VideoURL string `json:"video_url"`
			}
			if err := json.Unmarshal(saved, &row); err != nil ||
				row.ID != courseVideoID(learnerID, courseID, id) || row.Owner != learnerID ||
				row.VideoURL != "https://www.youtube.com/watch?v="+id {
				t.Errorf("invalid save request: %+v, %v", row, err)
			}
			io.WriteString(w, "["+string(saved)+"]")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	save := toolNamed(t, tools, "save_course_video")
	learner := mcp.Learner{ID: learnerID, AccessToken: "learner-session"}
	args := json.RawMessage(`{"course_id":"` + courseID + `","video_id":"` + id + `","title":"A video"}`)
	for range 2 {
		if _, err := save.Call(context.Background(), learner, args); err != nil {
			t.Fatal(err)
		}
	}
	if numberOfWrites != 1 {
		t.Fatalf("wanted one write; got %d", numberOfWrites)
	}
}

func TestSetTaskStatusScopesUpdateAndPreservesCompletedTimestampOnRetry(t *testing.T) {
	const (
		taskID      = "28f06921-aeca-44eb-969a-8f5845bda339"
		completeRow = `{"status":"done","completed_at":"2026-12-16T00:00:00Z"}`
	)
	alreadyDone := false
	updates := 0
	tools := stubbedTools(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/rest/v1/ml_tasks_staging" || q.Get("id") != "eq."+taskID ||
			q.Get("user_id") != "eq."+learnerID || q.Get("deleted_at") != "is.null" {
			t.Errorf("update or lookup missing active ownership filter: %s", r.URL)
		}
		if r.Method == http.MethodGet {
			if q.Get("or") != "" {
				t.Error("retry lookup kept the write condition")
			}
			io.WriteString(w, "["+completeRow+"]")
			return
		}
		if r.Method != http.MethodPatch || !strings.Contains(q.Get("or"), "status.neq.done") ||
			!strings.Contains(q.Get("or"), "completed_at.is.null") {
			t.Error("write did not condition on completion fields needing a change")
		}
		var update struct {
			Status      string `json:"status"`
			Completed   bool   `json:"completed"`
			CompletedAt string `json:"completed_at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&update); err != nil || update.Status != "done" ||
			!update.Completed || update.CompletedAt == "" {
			t.Errorf("invalid completion payload: %+v, %v", update, err)
		}
		if alreadyDone {
			io.WriteString(w, "[]")
			return
		}
		alreadyDone = true
		updates++
		io.WriteString(w, "["+completeRow+"]")
	}))
	setStatus := toolNamed(t, tools, "set_task_status")
	learner := mcp.Learner{ID: learnerID, AccessToken: "learner-session"}
	args := json.RawMessage(`{"task_id":"` + taskID + `","status":"done"}`)
	for range 2 {
		result, err := setStatus.Call(context.Background(), learner, args)
		if err != nil || string(result.(json.RawMessage)) != completeRow {
			t.Fatalf("couldn’t confirm task completion: %v, %v", result, err)
		}
	}
	if updates != 1 {
		t.Fatalf("wanted one actual write; got %d", updates)
	}
}
