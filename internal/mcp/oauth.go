package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

const (
	OAuthPath         = "/mcp/oauth"
	OAuthMetadataPath = "/.well-known/oauth-protected-resource" + OAuthPath
)

type securityScheme struct {
	Type   string   `json:"type"`
	Scopes []string `json:"scopes"`
}

// NewOAuthConnectionHandler exposes a test of OAuth sign-in without granting
// data access or sending the incoming token to an upstream API.
func NewOAuthConnectionHandler(authenticate Authenticator, resource, issuer string, allowedOrigins ...string) (http.Handler, error) {
	return NewOAuthHandler(authenticate, resource, issuer, nil, allowedOrigins...)
}

// NewOAuthHandler accepts only tools designed for an OAuth subject without bearer forwarding.
func NewOAuthHandler(authenticate Authenticator, resource, issuer string, tools []Tool, allowedOrigins ...string) (http.Handler, error) {
	resourceURL, err := url.Parse(resource)
	if err != nil || resourceURL.Scheme != "https" || resourceURL.Hostname() == "" ||
		resourceURL.User != nil || resourceURL.Path != OAuthPath || resourceURL.RawPath != "" ||
		resourceURL.ForceQuery || resourceURL.RawQuery != "" || resourceURL.Fragment != "" {
		return nil, errors.New("MCP_OAUTH_RESOURCE must be the public HTTPS URL ending in " + OAuthPath)
	}
	metadataURL := fmt.Sprintf("https://%s%s", resourceURL.Host, OAuthMetadataPath)
	scopes := []string{"openid"}
	h := newHandler(authenticate, append([]Tool{{
		Name:        "connection_status",
		Description: "Verify that your MostLearned account is connected.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		ReadOnly:    true,
		Call: func(context.Context, Learner, json.RawMessage) (any, error) {
			return map[string]bool{"connected": true}, nil
		},
	}}, tools...), allowedOrigins)
	h.oauthOnly = true
	h.challenge = fmt.Sprintf(`Bearer resource_metadata=%q, scope="openid"`, metadataURL)
	schemes := []securityScheme{{Type: "oauth2", Scopes: scopes}}
	for i := range h.descriptions {
		h.descriptions[i].SecuritySchemes = schemes
		h.descriptions[i].Meta = map[string]any{"securitySchemes": schemes}
		if hasViewer(h.descriptions[i].Name) {
			h.viewer = true
			h.descriptions[i].Meta["ui"] = map[string]any{"resourceUri": viewerURI}
			h.descriptions[i].Meta["openai/outputTemplate"] = viewerURI
		}
	}

	mux := http.NewServeMux()
	mux.Handle(OAuthPath, h)
	mux.HandleFunc("GET "+OAuthMetadataPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.originAllowed(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Resource             string   `json:"resource"`
			AuthorizationServers []string `json:"authorization_servers"`
			ScopesSupported      []string `json:"scopes_supported"`
			BearerMethods        []string `json:"bearer_methods_supported"`
		}{resource, []string{issuer}, scopes, []string{"header"}})
	})
	return mux, nil
}
