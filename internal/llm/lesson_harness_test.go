package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-core/internal/lessonharness"
)

func TestLessonArtifactExecutionHandler(t *testing.T) {
	body := `{"kind":"calculation","title":"Multiply","params":{"operation":"multiply","a":6,"b":7}}`
	req := httptest.NewRequest(http.MethodPost, "/lessons/artifacts/execute", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	lessonArtifactExecutionHandler(res, req)
	var result lessonharness.Result
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &result) != nil || len(result.Metrics) != 1 || result.Metrics[0].Value != 42 {
		t.Fatalf("unexpected execution: %d %s", res.Code, res.Body.String())
	}
}

func TestAnimatedSlideExecutesModelPlan(t *testing.T) {
	raw := `{"topicId":"test_topic","explanation":"Multiply the two values.","keyPoints":["Use multiplication."],"examples":[],"bridgeFromPrevious":"","bridgeToNext":"","demoPlan":{"kind":"NONE"},"execution":{"kind":"calculation","title":"Multiply","params":{"operation":"multiply","a":6,"b":7}}}`
	resp, violations, err, _ := parseAndValidateAnimatedSlideOutput(raw, "test_topic", slideValidationPolicy{})
	if err != nil || len(violations) != 0 || resp.ExecutedArtifact == nil || resp.ExecutedArtifact.Metrics[0].Value != 42 {
		t.Fatalf("unexpected slide: %+v %v %v", resp, violations, err)
	}
	_, violations, err, _ = parseAndValidateAnimatedSlideOutput(strings.Replace(raw, `"multiply","a":6,"b":7`, `"divide","a":6,"b":0`, 1), "test_topic", slideValidationPolicy{})
	if err != nil || len(violations) == 0 {
		t.Fatal("invalid execution plan accepted")
	}
}
