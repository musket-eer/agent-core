package mcp

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
)

//go:embed viewer.html
var viewerHTML string

// Keep resource caches immutable across releases. No learner data is embedded.
var viewerURI = fmt.Sprintf("ui://mostlearned/learning-%.8x.html", sha256.Sum256([]byte(viewerHTML)))

const viewerMIME = "text/html;profile=mcp-app"

func hasViewer(name string) bool {
	switch name {
	case "list_courses", "get_learning_progress", "list_course_lessons", "generate_lesson":
		return true
	}
	return false
}

func (h *handler) resource(w http.ResponseWriter, req request) {
	if !h.viewer {
		writeError(w, http.StatusOK, req.ID, -32601, "Method not found")
		return
	}
	item := map[string]any{"uri": viewerURI, "mimeType": viewerMIME}
	switch req.Method {
	case "resources/list":
		item["name"] = "MostLearned lesson viewer"
		writeResult(w, req.ID, map[string]any{"resources": []any{item}})
	case "resources/templates/list":
		writeResult(w, req.ID, map[string]any{"resourceTemplates": []any{}})
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if json.Unmarshal(req.Params, &p) != nil || p.URI != viewerURI {
			writeError(w, http.StatusOK, req.ID, -32002, "Resource unavailable")
			return
		}
		item["text"] = viewerHTML
		item["_meta"] = map[string]any{"ui": map[string]any{"prefersBorder": true, "csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}}, "openai/widgetDescription": "Browse a MostLearned course or explore a lesson using a timeline and guided experiments."}
		writeResult(w, req.ID, map[string]any{"contents": []any{item}})
	}
}
