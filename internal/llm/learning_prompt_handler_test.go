package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestGenerateLearningPromptUsesLearnerConnection(t *testing.T) {
	calls := 0
	service := setupJourneyModel(t, func(endpoint string, payload map[string]any) (string, error) {
		calls++
		if endpoint != learningPromptEndpoint || !strings.Contains(fmt.Sprint(payload["messages"]), "Compare apartment options") {
			t.Error("generation did not receive the selected learning and task")
		}
		return `{"prompt":"Compare apartment options using a weighted decision matrix.","whyItApplies":"The matrix applies the lesson's method for comparing tradeoffs.","successCheck":"Show each criterion, weight, and final score."}`, nil
	})
	router := registerHandlers(service)
	const seed = `{"lesson":"Decision making","concept":"Weighted criteria","notes":"Separate criteria from weights","goal":"Compare apartment options"}`
	if response := learnerHTTP(router, http.MethodPost, learningPromptEndpoint, "", seed, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous generation status = %d", response.Code)
	}
	if response := journeyRequest(router, http.MethodPost, learningPromptEndpoint, `{"lesson":"Decision making","concept":"Weighted criteria","goal":" "}`); response.Code != http.StatusBadRequest {
		t.Fatalf("empty goal status = %d", response.Code)
	}
	response := journeyRequest(router, http.MethodPost, learningPromptEndpoint, seed)
	var generated learningPromptResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &generated) != nil ||
		generated.Prompt == "" || generated.WhyItApplies == "" || generated.SuccessCheck == "" || calls != 1 {
		t.Fatalf("unexpected learning prompt response: %d %s", response.Code, response.Body)
	}
}
