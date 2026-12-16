package handlers

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"os"
	"strings"

	"agent-core/internal/llm/utils"
	"agent-core/internal/llm/v2/middleware"
)

const maxFeatureFlagSimulationUsers = 100000

var validRolloutStages = map[string]struct{}{
	"testing": {},
	"pilot":   {},
	"beta":    {},
	"full":    {},
	"off":     {},
}

// featureFlagAdminAuthorized checks the deployment-level administration token.
// Flag mutations are global, so a learner session is not sufficient.
func featureFlagAdminAuthorized(r *http.Request) bool {
	expected := strings.TrimSpace(os.Getenv("FEATURE_FLAGS_ADMIN_TOKEN"))
	if expected == "" {
		return false
	}
	supplied := strings.TrimSpace(r.Header.Get("X-Admin-Token"))
	if supplied == "" {
		fields := strings.Fields(r.Header.Get("Authorization"))
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			supplied = fields[1]
		}
	}
	return subtle.ConstantTimeCompare([]byte(supplied), []byte(expected)) == 1
}

func requireFeatureFlagAdmin(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(os.Getenv("FEATURE_FLAGS_ADMIN_TOKEN")) == "" {
		utils.WriteJSONError(w, "Feature flag administration is not configured", http.StatusForbidden)
		return false
	}
	if !featureFlagAdminAuthorized(r) {
		utils.WriteJSONError(w, "Forbidden", http.StatusForbidden)
		return false
	}
	return true
}

// writeFeatureFlags keeps the historical success/data envelope while also
// exposing the fields at the top level. The frontend reads v2Enabled directly
// from the GET response, so both shapes are required for compatibility.
func writeFeatureFlags(w http.ResponseWriter, stats map[string]interface{}, message string) {
	payload := make(map[string]interface{}, len(stats)+3)
	for key, value := range stats {
		payload[key] = value
	}
	payload["success"] = true
	payload["data"] = stats
	if message != "" {
		payload["message"] = message
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// FeatureFlagsHandler manages V2 feature flag settings.
func FeatureFlagsHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[FeatureFlags] Request received: %s", r.Method)

	if r.Method == http.MethodGet {
		writeFeatureFlags(w, middleware.GetFeatureFlags().GetStats(), "")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !requireFeatureFlagAdmin(w, r) {
		return
	}

	var req struct {
		V2Enabled         *bool    `json:"v2Enabled"`
		RolloutPercentage *float64 `json:"rolloutPercentage"`
		EnabledAgents     []string `json:"enabledAgents"`
		QuickRolloutStage string   `json:"quickRolloutStage"`
		UserOverride      *struct {
			UserID string `json:"userId"`
			UseV2  bool   `json:"useV2"`
		} `json:"userOverride"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := decoder.Decode(&req); err != nil {
		log.Printf("[FeatureFlags] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	featureFlags := middleware.GetFeatureFlags()
	if req.QuickRolloutStage != "" {
		if _, ok := validRolloutStages[req.QuickRolloutStage]; !ok {
			utils.WriteJSONError(w, "Unknown rollout stage", http.StatusBadRequest)
			return
		}
		featureFlags.QuickRollout(req.QuickRolloutStage)
	} else {
		// Validate every supplied field before applying any of them so a bad
		// request cannot leave the global flags partially updated.
		if req.RolloutPercentage != nil {
			percentage := *req.RolloutPercentage
			if math.IsNaN(percentage) || math.IsInf(percentage, 0) {
				utils.WriteJSONError(w, "rolloutPercentage must be a finite number", http.StatusBadRequest)
				return
			}
		}
		if req.EnabledAgents != nil {
			if len(req.EnabledAgents) > 50 {
				utils.WriteJSONError(w, "Too many enabled agents", http.StatusBadRequest)
				return
			}
			for _, agent := range req.EnabledAgents {
				if strings.TrimSpace(agent) == "" {
					utils.WriteJSONError(w, "Agent IDs cannot be empty", http.StatusBadRequest)
					return
				}
			}
		}
		userID := ""
		if req.UserOverride != nil {
			userID = strings.TrimSpace(req.UserOverride.UserID)
			if userID == "" {
				utils.WriteJSONError(w, "userOverride.userId is required", http.StatusBadRequest)
				return
			}
		}

		if req.V2Enabled != nil {
			featureFlags.SetV2Enabled(*req.V2Enabled)
		}
		if req.RolloutPercentage != nil {
			featureFlags.SetV2RolloutPercentage(*req.RolloutPercentage)
		}
		if req.EnabledAgents != nil {
			featureFlags.SetEnabledAgents(req.EnabledAgents)
		}
		if req.UserOverride != nil {
			featureFlags.SetUserOverride(userID, req.UserOverride.UseV2)
		}
	}

	writeFeatureFlags(w, featureFlags.GetStats(), "Feature flags updated")
}

// FeatureFlagsStatsHandler returns current feature flag statistics.
func FeatureFlagsStatsHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[FeatureFlagsStats] Request received: %s", r.Method)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, OPTIONS")
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeFeatureFlags(w, middleware.GetFeatureFlags().GetStats(), "")
}

// FeatureFlagsSimulateHandler simulates rollout distribution for testing.
func FeatureFlagsSimulateHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[FeatureFlagsSimulate] Request received: %s", r.Method)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !requireFeatureFlagAdmin(w, r) {
		return
	}

	var req struct {
		NumUsers int `json:"numUsers"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if req.NumUsers <= 0 {
		req.NumUsers = 1000
	}
	if req.NumUsers > maxFeatureFlagSimulationUsers {
		utils.WriteJSONError(w, "numUsers is too large", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"data":    middleware.GetFeatureFlags().SimulateRollout(req.NumUsers),
	})
}
