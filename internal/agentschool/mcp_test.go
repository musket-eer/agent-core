package agentschool

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScopedAgentTools(t *testing.T) {
	read := "mlas_" + strings.Repeat("1", 64)
	run := "mlas_" + strings.Repeat("2", 64)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Action, Credential string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
		}
		if r.Header.Get("Authorization") != "" || r.URL.Path != "/runtime" {
			t.Error("wrong gateway")
		}
		switch in.Credential {
		case read:
			if in.Action != "identity" {
				t.Error("read-only call escaped dispatch")
			}
			w.Write([]byte(`{"id":"reader","scope":"read"}`))
		case run:
			if in.Action == "identity" {
				w.Write([]byte(`{"id":"worker","scope":"run"}`))
			} else {
				w.Write([]byte(`{"runId":"pinned"}`))
			}
		default:
			w.Write([]byte(`{"error":"forbidden"}`))
		}
	}))
	defer stub.Close()
	h := workspace{stub.URL + "/workspace", "anon", stub.Client()}.handler()
	call := func(token, method string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", MCPPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"name":"start_assignment","arguments":{"operationId":"00000000-0000-4000-8000-000000000001","versionId":"00000000-0000-4000-8000-000000000002"}}}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, token := range []string{"learner-token", "mlas_" + strings.Repeat("3", 64)} {
		if call(token, "tools/list").Code != 401 {
			t.Error("invalid credential accepted")
		}
	}
	list := call(read, "tools/list").Body.String()
	if !strings.Contains(list, "discover_courses") || strings.Contains(list, "start_assignment") {
		t.Fatal(list)
	}
	if !strings.Contains(call(read, "tools/call").Body.String(), "Unknown tool") {
		t.Fatal("hidden tool accessible")
	}
	if !strings.Contains(call(run, "tools/call").Body.String(), "pinned") {
		t.Fatal("agent cannot start")
	}
}
