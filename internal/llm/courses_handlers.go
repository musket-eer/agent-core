package llm

import (
	"encoding/json"
	"log"
	"net/http"

	"agent-core/internal/llm/utils"
)

// CourseIntelligentSearchHandler - POST /courses/intelligent-search
func CourseIntelligentSearchHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[CourseIntelligentSearchHandler] Incoming request: %s %s", r.Method, r.URL.Path)
	var req CourseIntelligentSearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[CourseIntelligentSearchHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	response := handleLLMRequest(w, r, req, "courseSearchPrompt", "/courses/intelligent-search")
	if response != nil {
		var searchResp CourseIntelligentSearchResponse
		if err := json.Unmarshal(response, &searchResp); err != nil {
			searchResp = CourseIntelligentSearchResponse{
				Results:        []SearchResult{},
				SearchInsights: SearchInsights{InterpretedQuery: req.Query, SuggestedRefinements: []string{}},
			}
		}
		finalBytes, _ := json.Marshal(searchResp)
		w.Write(finalBytes)
	}
}

// CourseExplainRelevanceHandler - POST /courses/explain-relevance
func CourseExplainRelevanceHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[CourseExplainRelevanceHandler] Incoming request: %s %s", r.Method, r.URL.Path)
	var req CourseExplainRelevanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[CourseExplainRelevanceHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	response := handleLLMRequest(w, r, req, "courseRelevancePrompt", "/courses/explain-relevance")
	if response != nil {
		var explainResp CourseExplainRelevanceResponse
		if err := json.Unmarshal(response, &explainResp); err != nil {
			explainResp = CourseExplainRelevanceResponse{Explanation: string(response)}
		}
		finalBytes, _ := json.Marshal(explainResp)
		w.Write(finalBytes)
	}
}

// CourseCompareHandler - POST /courses/compare
func CourseCompareHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[CourseCompareHandler] Incoming request: %s %s", r.Method, r.URL.Path)
	var req CourseCompareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[CourseCompareHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	response := handleLLMRequest(w, r, req, "courseComparePrompt", "/courses/compare")
	if response != nil {
		var compareResp CourseCompareResponse
		if err := json.Unmarshal(response, &compareResp); err != nil {
			compareResp = CourseCompareResponse{
				Comparison: CourseComparison{
					Summary:         string(response),
					Recommendations: "",
					ComparisonTable: []ComparisonAspect{},
					BestFor:         BestForCategories{},
				},
			}
		}
		finalBytes, _ := json.Marshal(compareResp)
		w.Write(finalBytes)
	}
}

// CourseSuggestPathHandler - POST /courses/suggest-path
func CourseSuggestPathHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[CourseSuggestPathHandler] Incoming request: %s %s", r.Method, r.URL.Path)
	var req CourseSuggestPathRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[CourseSuggestPathHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	response := handleLLMRequest(w, r, req, "courseSuggestPathPrompt", "/courses/suggest-path")
	if response != nil {
		var pathResp CourseSuggestPathResponse
		if err := json.Unmarshal(response, &pathResp); err != nil {
			pathResp = CourseSuggestPathResponse{
				LearningPath: LearningPath{
					Title:             "Learning Path",
					Description:       string(response),
					EstimatedDuration: 0,
					Phases:            []LearningPhase{},
					Milestones:        []string{},
					Reasoning:         "",
				},
			}
		}
		finalBytes, _ := json.Marshal(pathResp)
		w.Write(finalBytes)
	}
}

// CourseChatHandler - POST /courses/chat
func CourseChatHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[CourseChatHandler] Incoming request: %s %s", r.Method, r.URL.Path)
	var req CourseChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[CourseChatHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	response := handleLLMRequest(w, r, req, "courseChatPrompt", "/courses/chat")
	if response != nil {
		var chatResp CourseChatResponse
		if err := json.Unmarshal(response, &chatResp); err != nil {
			chatResp = CourseChatResponse{
				Response:         string(response),
				SuggestedCourses: []string{},
				SuggestedFilters: []FilterSuggestion{},
			}
		}
		finalBytes, _ := json.Marshal(chatResp)
		w.Write(finalBytes)
	}
}
