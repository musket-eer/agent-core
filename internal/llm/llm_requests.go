package llm

import (
	"encoding/json"
	"log"
	"net/http"

	"agent-core/internal/cache"
	"agent-core/internal/llm/utils"
	"agent-core/internal/llm/v2/middleware"
	"agent-core/internal/prompt"
)

func handleLLMRequest(w http.ResponseWriter, r *http.Request, request any, promptKey, endpoint string) []byte {
	basePrompt, err := prompt.GetPrompt(promptKey)
	if err != nil {
		log.Printf("[%s] prompt: %v", endpoint, err)
		utils.WriteJSONError(w, "Failed to load prompt", http.StatusInternalServerError)
		return nil
	}

	var systemPrompt string
	_, hasContext := requestMemoryContext(request)
	if hasContext {
		systemPrompt = middleware.BuildSystemPrompt(basePrompt, middleware.ContextData{})
	} else {
		agentID, persona := ExtractPersona(request)
		systemPrompt = BuildPersonaSystemPrompt(agentID, persona, basePrompt)
	}

	systemPrompt += "\n" + conversationInstruction(endpoint)
	userMessage, err := json.Marshal(request)
	if err != nil {
		utils.WriteJSONError(w, "Invalid request data", http.StatusBadRequest)
		return nil
	}
	key, _ := json.Marshal([]string{endpoint, groundingVersion, systemPrompt, string(userMessage)})
	cacheInstance := cache.Get()
	var cached []byte
	var found bool
	if hasContext {
		cached, found = cacheInstance.CheckMemoryByPayload(learnerCacheKey(r.Context(), string(key)))
	} else {
		cached, found, _ = cacheInstance.CheckByPayload(learnerCacheKey(r.Context(), string(key)))
	}
	if found {
		w.Header().Set("Content-Type", "application/json")
		return cached
	}

	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: string(userMessage)},
	}
	raw, err := queuedModelCall(r.Context(), endpoint, messages)
	if err != nil {
		log.Printf("[%s] provider: %v", endpoint, err)
		utils.WriteJSONError(w, "Failed to call LLM", http.StatusInternalServerError)
		return nil
	}
	response, err := parseGroundedObject(endpoint, raw)
	if err != nil || validateGenericResponse(endpoint, response) != nil {
		utils.WriteJSONError(w, "Invalid LLM response", http.StatusBadGateway)
		return nil
	}
	if endpoint != "/ai/orchestrator" {
		if hasContext {
			cacheInstance.CacheMemoryByPayload(learnerCacheKey(r.Context(), string(key)), response)
		} else {
			_ = cacheInstance.CacheByPayload(learnerCacheKey(r.Context(), string(key)), response)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	return response
}
