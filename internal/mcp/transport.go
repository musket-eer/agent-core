// Package mcp serves the stateless Streamable HTTP JSON-RPC transport.
package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
)

const (
	Path          = "/mcp"
	latestVersion = "2025-11-25"
	maxBodyBytes  = 128 << 10
)

type Learner struct {
	ID          string
	AccessToken string
}

type Tool struct {
	Allowed     func(Learner) bool
	Name        string
	Description string
	InputSchema map[string]any
	ReadOnly    bool
	// Call receives an authenticated learner. Errors must be safe to expose to clients.
	Call func(context.Context, Learner, json.RawMessage) (any, error)
}

type Authenticator func(context.Context, string) (string, error)

type request struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolDescription struct {
	Name            string           `json:"name"`
	Description     string           `json:"description"`
	InputSchema     map[string]any   `json:"inputSchema"`
	Annotations     toolAnnotations  `json:"annotations"`
	SecuritySchemes []securityScheme `json:"securitySchemes,omitempty"`
	Meta            map[string]any   `json:"_meta,omitempty"`
}

type toolAnnotations struct {
	ReadOnlyHint bool `json:"readOnlyHint"`
}

type Illustrated struct {
	Lesson      any
	PNG         []byte
	Experiments any
}

type textContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
}

type toolResult struct {
	Structured map[string]any `json:"structuredContent,omitempty"`
	Meta       map[string]any `json:"_meta,omitempty"`
	Content    []textContent  `json:"content"`
	IsError    bool           `json:"isError,omitempty"`
}

type handler struct {
	authenticate Authenticator
	origins      map[string]bool
	tools        map[string]Tool
	descriptions []toolDescription
	challenge    string
	oauthOnly    bool
	viewer       bool
}

func NewHandler(authenticate Authenticator, tools []Tool, allowedOrigins ...string) http.Handler {
	return newHandler(authenticate, tools, allowedOrigins)
}

func newHandler(authenticate Authenticator, tools []Tool, allowedOrigins []string) *handler {
	h := &handler{
		challenge:    `Bearer realm="MostLearned MCP"`,
		authenticate: authenticate,
		origins:      make(map[string]bool, len(allowedOrigins)),
		tools:        make(map[string]Tool, len(tools)),
		descriptions: make([]toolDescription, 0, len(tools)),
	}
	for _, origin := range allowedOrigins {
		if origin = strings.TrimSpace(origin); origin != "" && origin != "*" && origin != "null" {
			h.origins[origin] = true
		}
	}
	for _, tool := range tools {
		h.tools[tool.Name] = tool
		h.descriptions = append(h.descriptions, toolDescription{
			Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema,
			Annotations: toolAnnotations{ReadOnlyHint: tool.ReadOnly},
		})
	}
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.originAllowed(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	learner, ok := h.authorize(w, r)
	if !ok {
		return
	}
	if version := r.Header.Get("MCP-Protocol-Version"); version != "" && !supportedVersion(version) {
		writeError(w, http.StatusBadRequest, nil, -32602, "Unsupported MCP protocol version")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, nil, -32600, "Content-Type must be application/json")
		return
	}
	defer r.Body.Close()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, nil, -32700, "Could not read request body")
		return
	}
	var req request
	if !json.Valid(body) {
		writeError(w, http.StatusBadRequest, nil, -32700, "Invalid JSON")
		return
	}
	if err := json.Unmarshal(body, &req); err != nil || req.Version != "2.0" || req.Method == "" || !validID(req.ID) {
		writeError(w, http.StatusBadRequest, nil, -32600, "Invalid JSON-RPC request")
		return
	}
	if len(req.ID) == 0 {
		// A notification has no response and must never run a tool.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	h.dispatch(w, r.Context(), learner, req)
}

func (h *handler) originAllowed(w http.ResponseWriter, r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	if len(origins) != 1 || !h.origins[origins[0]] {
		http.Error(w, "Origin is not allowed", http.StatusForbidden)
		return false
	}
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Origin", origins[0])
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "POST")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

func (h *handler) authorize(w http.ResponseWriter, r *http.Request) (Learner, bool) {
	authorization := r.Header.Values("Authorization")
	if len(authorization) == 1 && h.authenticate != nil {
		fields := strings.Fields(authorization[0])
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			if id, err := h.authenticate(r.Context(), fields[1]); err == nil && id != "" {
				learner := Learner{ID: id}
				if !h.oauthOnly {
					learner.AccessToken = fields[1]
				}
				return learner, true
			}
		}
	}
	w.Header().Set("WWW-Authenticate", h.challenge)
	http.Error(w, "A valid learner access token is required", http.StatusUnauthorized)
	return Learner{}, false
}

func (h *handler) dispatch(w http.ResponseWriter, ctx context.Context, learner Learner, req request) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.ProtocolVersion == "" {
			writeError(w, http.StatusOK, req.ID, -32602, "A protocol version is required")
			return
		}
		version := latestVersion
		if supportedVersion(params.ProtocolVersion) {
			version = params.ProtocolVersion
		}
		capabilities := map[string]any{"tools": map[string]bool{"listChanged": false}}
		if h.viewer {
			capabilities["resources"] = map[string]bool{"listChanged": false, "subscribe": false}
		}
		writeResult(w, req.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    capabilities,
			"serverInfo":      map[string]string{"name": "mostlearned", "version": "0.1.0"},
		})
	case "ping":
		writeResult(w, req.ID, map[string]any{})
	case "resources/list", "resources/read", "resources/templates/list":
		h.resource(w, req)
	case "tools/list":
		visible := make([]toolDescription, 0, len(h.descriptions))
		for _, d := range h.descriptions {
			if canUse := h.tools[d.Name].Allowed; canUse == nil || canUse(learner) {
				visible = append(visible, d)
			}
		}
		writeResult(w, req.ID, map[string]any{"tools": visible})
	case "tools/call":
		h.callTool(w, ctx, learner, req)
	default:
		writeError(w, http.StatusOK, req.ID, -32601, "Method not found")
	}
}

func (h *handler) callTool(w http.ResponseWriter, ctx context.Context, learner Learner, req request) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
		writeError(w, http.StatusOK, req.ID, -32602, "A tool name is required")
		return
	}
	tool, found := h.tools[params.Name]
	if !found || (tool.Allowed != nil && !tool.Allowed(learner)) {
		writeError(w, http.StatusOK, req.ID, -32602, "Unknown tool")
		return
	}
	args := params.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if !strings.HasPrefix(strings.TrimSpace(string(args)), "{") {
		writeError(w, http.StatusOK, req.ID, -32602, "Tool arguments must be an object")
		return
	}
	value, err := tool.Call(ctx, learner, args)
	if err != nil {
		writeResult(w, req.ID, toolResult{
			Content: []textContent{{Type: "text", Text: err.Error()}},
			IsError: true,
		})
		return
	}
	var picture []byte
	var experiments any
	if illustrated, ok := value.(Illustrated); ok {
		value = illustrated.Lesson
		picture = illustrated.PNG
		experiments = illustrated.Experiments
	}
	data, err := json.Marshal(value)
	if err != nil {
		writeError(w, http.StatusOK, req.ID, -32603, "Could not encode tool result")
		return
	}
	content := []textContent{{Type: "text", Text: string(data)}}
	if len(picture) > 0 {
		content = append(content, textContent{Type: "image", MIMEType: "image/png", Data: base64.StdEncoding.EncodeToString(picture)})
	}
	result := toolResult{Content: content}
	if h.viewer && hasViewer(params.Name) {
		result.Structured = map[string]any{"view": params.Name, "data": json.RawMessage(data)}
		if experiments != nil {
			result.Meta = map[string]any{"experiments": experiments}
		}
	}
	writeResult(w, req.ID, result)
}

func supportedVersion(version string) bool {
	switch version {
	case latestVersion, "2025-06-18", "2025-03-26":
		return true
	default:
		return false
	}
}

func validID(id json.RawMessage) bool {
	if len(id) == 0 {
		return true
	}
	switch id[0] {
	case '"':
		return true
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return !strings.ContainsAny(string(id), ".eE")
	default:
		return false
	}
}

func writeResult(w http.ResponseWriter, id json.RawMessage, result any) {
	writeResponse(w, http.StatusOK, response{Version: "2.0", ID: id, Result: result})
}

func writeError(w http.ResponseWriter, status int, id json.RawMessage, code int, message string) {
	writeResponse(w, status, response{Version: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
}

func writeResponse(w http.ResponseWriter, status int, payload response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
