package llm

import (
	"net/http"
	"strings"
	"testing"
)

func TestAnimatedSceneRepairsAndReusesLearnerStageCache(t *testing.T) {
	calls := map[string]int{}
	service := setupJourneyModel(t, func(endpoint string, payload map[string]any) (string, error) {
		calls[endpoint]++
		switch endpoint {
		case animatedTreeSlideEndpoint:
			return `{"lessonId":"scene-1","title":"Network","treeSlides":[{"id":"First Step","title":"Network","type":"concept"}]}`, nil
		case animatedNodeContentEndpoint:
			const prefix = `{"topicId":"first_step","explanation":"A link connects two points.","keyPoints":["Follow the link."],"demoPlan":{"kind":"PEDAGOGICAL_DIAGRAM"},"scene":{"layout":{"mode":"chalkboard"},"animationPlan":[{"step":1,"target":"title","effect":"pulse","durationSec":1}],"timeline":{"maxWaitSec":10}},`
			if calls[endpoint] == 1 {
				return prefix + `"pedagogicalDiagram":{"id":"diagram","kind":"PEDAGOGICAL_DIAGRAM","payload":{"variant":"flow_diagram"}}}`, nil
			}
			input := payload["input"].(map[string]string)
			if calls[endpoint] == 2 && !strings.Contains(input["prompt"], "payload.flowDiagram is required") {
				t.Error("repair did not receive the validator's flow diagram error")
			}
			return prefix + `"pedagogicalDiagram":{"id":"diagram","kind":"PEDAGOGICAL_DIAGRAM","payload":{"variant":"flow_diagram","flowDiagram":{"stages":[{"id":"entry","label":"Entry","xk":0.2,"yk":0.2}],"links":[]}}}}`, nil
		}
		t.Fatalf("unexpected endpoint %s", endpoint)
		return "", nil
	})
	router := registerHandlers(service)
	outline := `{"topic":"Network","presentationMode":"scene"}`
	launch := func(path, request, want string) string {
		t.Helper()
		res := journeyRequest(router, http.MethodPost, path, request)
		if res.Code != 200 || res.Header().Get("X-Lesson-Cache") != want {
			t.Fatalf("%s: status=%d cache=%s body=%s", path, res.Code, res.Header().Get("X-Lesson-Cache"), res.Body)
		}
		return res.Body.String()
	}
	if tree := launch(animatedTreeSlideEndpoint, outline, "MISS"); !strings.Contains(tree, `"id":"first_step"`) {
		t.Fatal("scene outline did not normalize the generated identifier")
	}
	launch(animatedTreeSlideEndpoint, outline, "HIT")
	detail := `{"lessonId":"scene-1","lessonObjective":"Explain one link","currentTopic":{"id":"first_step","title":"Network","type":"concept"},"presentationMode":"scene","scenePolicy":{"requireScene":true,"requireTimeline":true,"requireAnimationPlan":true}}`
	first := launch(animatedNodeContentEndpoint, detail, "MISS")
	if !strings.Contains(first, `"effect":"highlight"`) || !strings.Contains(first, `"mode":"split"`) {
		t.Fatal("scene repair did not render the supported animation values")
	}
	if second := launch(animatedNodeContentEndpoint, detail, "HIT"); first != second || calls[animatedNodeContentEndpoint] != 2 || calls[animatedTreeSlideEndpoint] != 1 {
		t.Fatal("repeating the same request should return cached material without additional provider calls")
	}
	launch(animatedNodeContentEndpoint, strings.Replace(detail, "Explain one link", "Compare two links", 1), "MISS")
}
