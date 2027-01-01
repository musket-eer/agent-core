package llm

import (
	"net/http/httptest"
	"testing"
)

func TestAgentSchoolGate(t *testing.T) {
	for flag, want := range map[string]int{"": 401, "false": 404, "true": 401} {
		t.Setenv("AGENT_SCHOOL_ENABLED", flag)
		h := registerHandlers(&providerService{})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/agent-school/courses", nil))
		if w.Code != want {
			t.Fatalf("flag %s: got %d", flag, w.Code)
		}
	}
}
