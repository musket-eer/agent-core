package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-core/internal/llm/v2/middleware"
)

func resetFeatureFlagState(t *testing.T) *middleware.FeatureFlags {
	t.Helper()
	flags := middleware.InitFeatureFlags()
	flags.SetV2Enabled(false)
	flags.SetV2RolloutPercentage(0)
	flags.SetEnabledAgents(nil)
	return flags
}

func flagRequest(method, body, token string) *http.Request {
	req := httptest.NewRequest(method, "/v2/feature-flags", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestFeatureFlagsGetExposesTopLevelFields(t *testing.T) {
	flags := resetFeatureFlagState(t)
	flags.SetV2Enabled(true)
	flags.SetV2RolloutPercentage(25)
	flags.SetEnabledAgents([]string{"tasks"})

	recorder := httptest.NewRecorder()
	FeatureFlagsHandler(recorder, flagRequest(http.MethodGet, "", ""))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["v2Enabled"] != true || body["rolloutPercentage"] != float64(25) {
		t.Fatalf("missing top-level flags: %v", body)
	}
	data, ok := body["data"].(map[string]interface{})
	if !ok || data["v2Enabled"] != true {
		t.Fatalf("missing compatibility envelope: %v", body)
	}
}

func TestFeatureFlagsMutationRequiresAdminToken(t *testing.T) {
	flags := resetFeatureFlagState(t)
	t.Setenv("FEATURE_FLAGS_ADMIN_TOKEN", "test-admin-token")

	recorder := httptest.NewRecorder()
	FeatureFlagsHandler(recorder, flagRequest(http.MethodPost, `{"v2Enabled":true}`, ""))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("unauthorized mutation status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if flags.GetStats()["v2Enabled"] != false {
		t.Fatal("unauthorized request changed feature flags")
	}

	recorder = httptest.NewRecorder()
	FeatureFlagsHandler(recorder, flagRequest(http.MethodPost, `{"v2Enabled":true}`, "test-admin-token"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized mutation status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if flags.GetStats()["v2Enabled"] != true {
		t.Fatal("authorized request did not change feature flags")
	}
}

func TestFeatureFlagsMutationFailsClosedWithoutConfiguration(t *testing.T) {
	flags := resetFeatureFlagState(t)
	t.Setenv("FEATURE_FLAGS_ADMIN_TOKEN", "")

	recorder := httptest.NewRecorder()
	FeatureFlagsHandler(recorder, flagRequest(http.MethodPost, `{"v2Enabled":true}`, ""))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if flags.GetStats()["v2Enabled"] != false {
		t.Fatal("mutation succeeded without an administration token")
	}
}

func TestFeatureFlagsRejectsUnknownRolloutStage(t *testing.T) {
	resetFeatureFlagState(t)
	t.Setenv("FEATURE_FLAGS_ADMIN_TOKEN", "test-admin-token")

	recorder := httptest.NewRecorder()
	FeatureFlagsHandler(recorder, flagRequest(http.MethodPost, `{"quickRolloutStage":"everything"}`, "test-admin-token"))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
}

func TestFeatureFlagsInvalidRequestDoesNotPartiallyApply(t *testing.T) {
	flags := resetFeatureFlagState(t)
	t.Setenv("FEATURE_FLAGS_ADMIN_TOKEN", "test-admin-token")
	flags.SetV2Enabled(true)

	recorder := httptest.NewRecorder()
	FeatureFlagsHandler(recorder, flagRequest(http.MethodPost, `{"v2Enabled":false,"enabledAgents":[""]}`, "test-admin-token"))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if flags.GetStats()["v2Enabled"] != true {
		t.Fatal("invalid request partially applied v2Enabled")
	}
}

func TestFeatureFlagsSimulateRequiresAdminAndCapsUsers(t *testing.T) {
	resetFeatureFlagState(t)
	t.Setenv("FEATURE_FLAGS_ADMIN_TOKEN", "test-admin-token")

	recorder := httptest.NewRecorder()
	FeatureFlagsSimulateHandler(recorder, flagRequest(http.MethodPost, `{"numUsers":10}`, ""))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("unauthorized simulation status = %d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	FeatureFlagsSimulateHandler(recorder, flagRequest(http.MethodPost, `{"numUsers":100001}`, "test-admin-token"))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("oversized simulation status = %d, body = %s", recorder.Code, recorder.Body)
	}
}
