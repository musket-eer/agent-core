package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOAuthConnectionDiscoveryAndTool(t *testing.T) {
	const resource = "https://api.example.com/mcp/oauth"
	handler, err := NewOAuthConnectionHandler(func(context.Context, string) (string, error) {
		return "learner", nil
	}, resource, "https://auth.example.com/auth/v1")
	if err != nil {
		t.Fatal(err)
	}
	metadata := httptest.NewRecorder()
	handler.ServeHTTP(metadata, httptest.NewRequest(http.MethodGet, OAuthMetadataPath, nil))
	if metadata.Code != http.StatusOK || !strings.Contains(metadata.Body.String(), resource) {
		t.Fatalf("incorrect metadata: %d %s", metadata.Code, metadata.Body)
	}

	for _, test := range []struct {
		method  string
		payload string
		token   bool
		status  int
		content string
	}{
		{"anonymous", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, false, 401, ""},
		{"tools", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, true, 200, "securitySchemes"},
		{"connection", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"connection_status"}}`, true, 200, "connected"},
		{"data tool unavailable", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_courses"}}`, true, 200, "Unknown tool"},
	} {
		t.Run(test.method, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, OAuthPath, strings.NewReader(test.payload))
			req.Header.Set("Content-Type", "application/json")
			if test.token {
				req.Header.Set("Authorization", "Bearer test-token")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.content) {
				t.Fatalf("unexpected response: %d %s", response.Code, response.Body)
			}
			if !test.token && !strings.Contains(response.Header().Get("WWW-Authenticate"), OAuthMetadataPath) {
				t.Fatal("missing discovery challenge")
			}
		})
	}
}

func TestDiscoveryBeforeRegistrationRejectsAllTokens(t *testing.T) {
	h, err := NewOAuthConnectionHandler(nil, "https://api.example.com/mcp/oauth", "https://auth.example.com/auth/v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, header := range []string{"", "Bearer ordinary-session"} {
		r := httptest.NewRequest(http.MethodPost, OAuthPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), OAuthMetadataPath) {
			t.Fatalf("missing challenge for unconfigured client: %d", w.Code)
		}
	}
}
