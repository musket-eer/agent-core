package agentschool

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkspace(t *testing.T) {
	t.Setenv("AGENT_SCHOOL_ENABLED", "false")
	Register(func(string, http.HandlerFunc) { t.Fatal("flag off") })
	calls := 0
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req map[string]any
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["action"] != "draft" || r.Header.Get("Authorization") != "Bearer learner" || r.Header.Get("apikey") != "anon" {
			t.Error("invalid request")
		}
		w.Write([]byte(`{"error":"version_conflict"}`))
	}))
	defer stub.Close()
	a := workspace{stub.URL, "anon", stub.Client()}
	id := "00000000-0000-4000-8000-000000000001"
	for _, tt := range []struct {
		key, body string
		code      int
	}{{"", "{}", 400}, {id, `{"tenant":"fake"}`, 400}, {id, `{"role":"admin"}`, 400}, {id, `{"baseRevision":1}`, 409}} {
		r := httptest.NewRequest("POST", Prefix+"courses/"+id+"/versions", strings.NewReader(tt.body))
		r.Header.Set("Authorization", "Bearer learner")
		r.Header.Set("Idempotency-Key", tt.key)
		w := httptest.NewRecorder()
		a.serve(w, r)
		if w.Code != tt.code {
			t.Fatal(w.Code)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestMissingSchema(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"code":"PGRST202","message":"internal function details"}`))
	}))
	defer stub.Close()
	a := workspace{stub.URL, "anon", stub.Client()}
	w := httptest.NewRecorder()
	a.serve(w, httptest.NewRequest("GET", Prefix+"courses", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "schema_unavailable") || strings.Contains(w.Body.String(), "internal") {
		t.Fatal(w.Body.String())
	}
}
