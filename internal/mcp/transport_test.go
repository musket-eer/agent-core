package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatelessToolLifecycle(t *testing.T) {
	var calls int
	tool := Tool{
		Name: "list_courses", Description: "List available courses",
		InputSchema: map[string]any{"type": "object"}, ReadOnly: true,
		Call: func(_ context.Context, learner Learner, args json.RawMessage) (any, error) {
			calls++
			if learner.ID != "learner-a" || learner.AccessToken != "signed-token" || string(args) != `{"limit":2}` {
				t.Errorf("tool received unexpected context or arguments: %q %s", learner.ID, args)
			}
			return map[string]any{"courses": []string{"Algebra"}}, nil
		},
	}
	h := NewHandler(testAuthenticator, []Tool{tool})
	initialize := post(h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, "")
	requireStatus(t, initialize, http.StatusOK)
	if !strings.Contains(initialize.Body.String(), `"protocolVersion":"2025-06-18"`) || initialize.Header().Get("MCP-Session-Id") != "" {
		t.Fatalf("initialization did not negotiate a stateless connection: %s", initialize.Body)
	}

	notification := post(h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, "")
	requireStatus(t, notification, http.StatusAccepted)
	if notification.Body.Len() != 0 {
		t.Fatal("notification received a response body")
	}

	list := post(h, `{"jsonrpc":"2.0","id":"tools","method":"tools/list"}`, "")
	requireStatus(t, list, http.StatusOK)
	if !strings.Contains(list.Body.String(), `"name":"list_courses"`) || !strings.Contains(list.Body.String(), `"readOnlyHint":true`) {
		t.Fatalf("missing tool metadata: %s", list.Body)
	}

	callWithoutID := post(h, `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"list_courses"}}`, "")
	requireStatus(t, callWithoutID, http.StatusAccepted)
	if calls != 0 {
		t.Fatal("notification ran a tool")
	}

	call := post(h, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_courses","arguments":{"limit":2}}}`, "")
	requireStatus(t, call, http.StatusOK)
	var result struct {
		ID     int        `json:"id"`
		Result toolResult `json:"result"`
	}
	if err := json.Unmarshal(call.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || result.ID != 2 || len(result.Result.Content) != 1 || result.Result.Content[0].Text != `{"courses":["Algebra"]}` {
		t.Fatalf("unexpected tool result: %s", call.Body)
	}
}

func TestTransportRejectsUnauthorizedAndMalformedRequests(t *testing.T) {
	h := NewHandler(testAuthenticator, nil, "https://example.test")
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, tc := range []struct {
		name, method, token, origin, version, body string
		status                                     int
	}{
		{"no token", "POST", "", "", "", body, http.StatusUnauthorized},
		{"invalid token", "POST", "wrong", "", "", body, http.StatusUnauthorized},
		{"untrusted origin", "POST", "signed-token", "https://evil.test", "", body, http.StatusForbidden},
		{"version mismatch", "POST", "signed-token", "", "2099-01-01", body, http.StatusBadRequest},
		{"array request", "POST", "signed-token", "", "", `[` + body + `]`, http.StatusBadRequest},
		{"null request ID", "POST", "signed-token", "", "", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, http.StatusBadRequest},
		{"missing stream", "GET", "signed-token", "", "", "", http.StatusMethodNotAllowed},
		{"allowed origin", "POST", "signed-token", "https://example.test", "2025-11-25", body, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, Path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+tc.token)
			req.Header.Set("MCP-Protocol-Version", tc.version)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			res := httptest.NewRecorder()
			h.ServeHTTP(res, req)
			requireStatus(t, res, tc.status)
			if tc.status == http.StatusOK && res.Header().Get("Access-Control-Allow-Origin") != tc.origin {
				t.Fatal("allowed browser origin missing from response")
			}
		})
	}
}

func testAuthenticator(_ context.Context, token string) (string, error) {
	if token == "signed-token" {
		return "learner-a", nil
	}
	return "", errors.New("invalid token")
}

func post(h http.Handler, body, version string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer signed-token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", version)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func requireStatus(t *testing.T, res *httptest.ResponseRecorder, status int) {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status %d, want %d: %s", res.Code, status, res.Body)
	}
}
