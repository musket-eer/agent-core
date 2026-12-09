package llm

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"strings"
	"time"

	"agent-core/internal/cache"
	"agent-core/internal/llm/utils"
	"agent-core/internal/llm/v2/middleware"
	"agent-core/internal/llm/v2/types"
	"agent-core/internal/prompt"
)

func v2Handler[Request, Response any, RequestPtr interface {
	*Request
	Base() *types.V2BaseRequest
}](endpoint, promptKey, instruction string, gated bool) http.HandlerFunc {
	responseType := reflect.TypeFor[Response]()
	example, _ := json.Marshal(responseExample(responseType))
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if r.Method != http.MethodPost {
			utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
			return
		}
		base := RequestPtr(&request).Base()
		if learner := requestLearner(r.Context()); learner != nil {
			base.UserID = learner.userID
		}
		if gated && !middleware.GetFeatureFlags().ShouldUseV2(base.UserID, base.AgentID) {
			utils.WriteJSONError(w, "V2 not enabled for this user", http.StatusForbidden)
			return
		}

		rolePrompt, err := prompt.GetPrompt(promptKey)
		if err != nil {
			log.Printf("[%s] prompt: %v", endpoint, err)
			utils.WriteJSONError(w, "Failed to load prompt", http.StatusInternalServerError)
			return
		}
		contextData := middleware.ContextData(base.Context)
		systemPrompt := middleware.BuildSystemPrompt(rolePrompt, contextData)
		systemPrompt += "\n\n" + instruction + "\nReturn one JSON object using this response shape. Follow this shape even if an earlier section gives another format. Example values indicate types: " + string(example)

		// The typed request holds activity data and conversation messages. Context
		// is sent once as part of the system prompt. Identifiers are cache scope.
		cacheScope := base.UserID
		base.Context = types.V2Context{}
		base.UserID = ""
		base.SessionID = ""
		payload, err := json.Marshal(request)
		if err != nil {
			utils.WriteJSONError(w, "Invalid request data", http.StatusBadRequest)
			return
		}
		messages := []Message{{Role: "system", Content: systemPrompt}, {Role: "user", Content: string(payload)}}
		keyBytes, _ := json.Marshal([]string{"v2", endpoint, cacheScope, systemPrompt, string(payload)})
		key := learnerCacheKey(r.Context(), string(keyBytes))
		var response []byte
		hit := false
		if cacheScope != "" {
			response, hit = cache.Get().CheckMemoryByPayload(key)
		}
		if !hit {
			raw, err := queuedModelCall(r.Context(), endpoint, messages)
			if err != nil {
				log.Printf("[%s] provider: %v", endpoint, err)
				utils.WriteJSONError(w, "Failed to call LLM", http.StatusBadGateway)
				return
			}
			response = []byte(utils.CleanJSONResponse(raw))
			var typed Response
			var fields map[string]json.RawMessage
			if json.Unmarshal(response, &typed) != nil || json.Unmarshal(response, &fields) != nil || !requiredResponseFields(responseType, fields) {
				utils.WriteJSONError(w, "Invalid LLM response", http.StatusBadGateway)
				return
			}
			// Learner memory and replies stay in the process-local response cache.
			if cacheScope != "" {
				cache.Get().CacheMemoryByPayload(key, response)
			}
		}
		if writer, ok := w.(*learnerResponse); ok && endpoint == "/professor/v2/practice-questions" {
			var practice types.ProfessorPracticeQuestionsV2Response
			if json.Unmarshal(response, &practice) == nil && len(practice.Questions) == 1 {
				question := practice.Questions[0]
				for index, option := range question.Options {
					if option == question.CorrectAnswer {
						writer.practice = &practiceEvidence{Options: len(question.Options), CorrectIndex: index}
						break
					}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(types.V2BaseResponse{
			Success: true,
			Data:    json.RawMessage(response),
			Metadata: types.V2ResponseMetadata{
				ProcessingTime: time.Since(start).Seconds(),
				TokensUsed:     middleware.EstimateTokens(string(response)),
				CacheHit:       hit,
				ContextSources: middleware.GetContextSources(contextData),
			},
		})
	}
}

func responseExample(fieldType reflect.Type) any {
	switch fieldType.Kind() {
	case reflect.Struct:
		example := make(map[string]any)
		for i := 0; i < fieldType.NumField(); i++ {
			field := fieldType.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name != "metadata" {
				example[name] = responseExample(field.Type)
			}
		}
		return example
	case reflect.Slice:
		return []any{responseExample(fieldType.Elem())}
	case reflect.String:
		return "text"
	case reflect.Int, reflect.Float64:
		return 0
	default:
		panic(fmt.Sprintf("unsupported V2 response field: %s", fieldType))
	}
}

func requiredResponseFields(responseType reflect.Type, fields map[string]json.RawMessage) bool {
	for i := 0; i < responseType.NumField(); i++ {
		name, options, _ := strings.Cut(responseType.Field(i).Tag.Get("json"), ",")
		if name != "metadata" && options != "omitempty" && (len(fields[name]) == 0 || string(fields[name]) == "null") {
			return false
		}
	}
	return true
}
