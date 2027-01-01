package llm

import (
	"encoding/json"
	"net/http"

	"agent-core/internal/llm/utils"
)

// Dashboard uses the same context, cache, and typed response validation as other
// domain agents; malformed provider text is no longer treated as a valid insight.
func dashboardHandler[Request, Response any](w http.ResponseWriter, r *http.Request, promptKey, endpoint string) {
	if r.Method != http.MethodPost {
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req Request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil {
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	raw := handleLLMRequest(w, r, req, promptKey, endpoint)
	if raw == nil {
		return
	}
	var result Response
	if json.Unmarshal(raw, &result) != nil {
		utils.WriteJSONError(w, "Invalid dashboard response", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func DashboardInsightsHandler(w http.ResponseWriter, r *http.Request) {
	dashboardHandler[DashboardInsightsRequest, DashboardInsightsResponse](w, r, "dashboardInsightsPrompt", "/dashboard/insights")
}
func DashboardRecommendationsHandler(w http.ResponseWriter, r *http.Request) {
	dashboardHandler[DashboardRecommendationsRequest, DashboardRecommendationsResponse](w, r, "dashboardRecommendationsPrompt", "/dashboard/recommendations")
}
func DashboardAnalyzeProgressHandler(w http.ResponseWriter, r *http.Request) {
	dashboardHandler[DashboardAnalyzeProgressRequest, DashboardAnalyzeProgressResponse](w, r, "dashboardAnalyzeProgressPrompt", "/dashboard/analyze-progress")
}
func DashboardChatHandler(w http.ResponseWriter, r *http.Request) {
	dashboardHandler[DashboardChatRequest, DashboardChatResponse](w, r, "dashboardChatPrompt", "/dashboard/chat")
}
