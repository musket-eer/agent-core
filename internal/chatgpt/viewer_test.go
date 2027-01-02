package chatgpt

import (
	"agent-core/internal/mcp"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestViewerResourceAndScenes(t *testing.T) {
	tools := catalogue(func(_ context.Context, id, action string, args json.RawMessage) (json.RawMessage, error) {
		if action == "generate_lesson" {
			return json.RawMessage(`{"title":"Motion and models","objective":"Compare two outcomes.","practice":"What changes?"}`), nil
		}
		if action == "list_course_lessons" {
			return json.RawMessage(`{"items":[{"title":"An introduction","content":"Explain the relationship."}]}`), nil
		}
		return json.RawMessage(`{"items":[{"title":"<img src=x onerror=alert(1)>","progress":50,"current_lesson_index":1,"lessons":2},{"title":"Physics","progress":100,"lessons":6}]}`), nil
	})
	h, err := mcp.NewOAuthHandler(func(context.Context, string) (string, error) { return actor, nil }, "https://example.org/mcp/oauth", "https://issuer.example", tools)
	if err != nil {
		t.Fatal(err)
	}
	post := func(method, params string, auth bool) json.RawMessage {
		t.Helper()
		r := httptest.NewRequest("POST", "/mcp/oauth", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		r.Header.Set("Content-Type", "application/json")
		if auth {
			r.Header.Set("Authorization", "Bearer secret")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !auth {
			if w.Code != 401 {
				t.Fatal("resource auth")
			}
			return nil
		}
		var body struct {
			Result json.RawMessage
			Error  *struct{ Code int }
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal("bad response")
		}
		if body.Error != nil {
			if body.Error.Code != -32002 {
				t.Fatalf("unexpected RPC error %v", body.Error)
			}
			return nil
		}
		return body.Result
	}
	post("resources/list", "{}", false)
	if !strings.Contains(string(post("initialize", `{"protocolVersion":"2025-11-25"}`, true)), "resources") {
		t.Fatal("missing resources capability")
	}
	var res struct {
		Resources []struct{ URI, MimeType string }
	}
	if json.Unmarshal(post("resources/list", "{}", true), &res) != nil || len(res.Resources) != 1 || res.Resources[0].MimeType != "text/html;profile=mcp-app" {
		t.Fatal("resource list")
	}
	uri := res.Resources[0].URI
	catalog := string(post("tools/list", "{}", true))
	if strings.Count(catalog, uri) != 8 || !strings.HasPrefix(uri, "ui://mostlearned/") {
		t.Fatal("unexpected viewer bindings")
	}
	if post("resources/read", `{"uri":"ui://invalid/unknown"}`, true) != nil {
		t.Fatal("accepted unknown URI")
	}
	var file struct{ Contents []struct{ Text string } }
	if json.Unmarshal(post("resources/read", `{"uri":"`+uri+`"}`, true), &file) != nil || len(file.Contents) != 1 || !strings.Contains(file.Contents[0].Text, "ui/initialize") || strings.Contains(file.Contents[0].Text, actor) {
		t.Fatal("viewer template")
	}
	samples := map[string]json.RawMessage{}
	for _, name := range []string{"list_courses", "get_learning_progress", "list_course_lessons"} {
		args := "{}"
		if name == "list_course_lessons" {
			args = `{"course_id":"` + actor + `"}`
		}
		samples[name] = post("tools/call", `{"name":"`+name+`","arguments":`+args+`}`, true)
		if !strings.Contains(string(samples[name]), "structuredContent") {
			t.Fatal(name)
		}
	}
	for kind, params := range map[string]string{
		"projectile":    `{"speed":20,"angle":45,"gravity":9.81}`,
		"function_plot": `{"a":1,"b":0,"c":0,"xMin":-4,"xMax":4}`,
		"diagram":       `{"nodes":[{"id":"a","label":"Source"},{"id":"b","label":"Receiver"}],"edges":[{"from":"a","to":"b","label":"Signal"}]}`,
		"calculation":   `{"operation":"multiply","a":6,"b":7}`,
		"map":           `{"nodes":[{"id":"a","label":"City","lat":1,"lon":2}]}`,
	} {
		reply := post("tools/call", `{"name":"generate_lesson","arguments":{"lesson_id":"`+actor+`","explanation":"Observe the model.","example":"A worked example","visual":{"kind":"`+kind+`","title":"Explore `+kind+`","params":`+params+`}}}`, true)
		var out struct {
			StructuredContent struct{ View string }
			Meta              struct{ Experiments []experiment } `json:"_meta"`
			Content           []struct{ Text string }
		}
		if json.Unmarshal(reply, &out) != nil || out.StructuredContent.View != "generate_lesson" || len(out.Content) == 0 || strings.Contains(out.Content[0].Text, "experiments") {
			t.Fatal(kind, "invalid result")
		}
		if kind == "projectile" || kind == "function_plot" || kind == "calculation" {
			if len(out.Meta.Experiments) < 2 || out.Meta.Experiments[0].Plan == nil {
				t.Fatal(kind, "missing alternatives")
			}
		}
		samples[kind] = reply
	}
	if path := os.Getenv("MCP_VIEWER_FIXTURE"); path != "" {
		data, err := json.Marshal(map[string]any{"html": file.Contents[0].Text, "samples": samples})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
