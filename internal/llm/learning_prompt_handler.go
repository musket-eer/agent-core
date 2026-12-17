package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"agent-core/internal/llm/utils"
)

const learningPromptEndpoint = "/api/prompts/from-learning"

type learningPromptRequest struct {
	Lesson    string `json:"lesson"`
	Concept   string `json:"concept"`
	Objective string `json:"objective,omitempty"`
	Notes     string `json:"notes,omitempty"`
	Goal      string `json:"goal"`
}

type learningPromptResponse struct {
	Prompt       string `json:"prompt"`
	WhyItApplies string `json:"whyItApplies"`
	SuccessCheck string `json:"successCheck"`
}

func GenerateLearningPromptHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input learningPromptRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		utils.WriteJSONError(w, "Invalid prompt request", http.StatusBadRequest)
		return
	}
	input.Lesson = strings.TrimSpace(input.Lesson)
	input.Concept = strings.TrimSpace(input.Concept)
	input.Objective = strings.TrimSpace(input.Objective)
	input.Notes = strings.TrimSpace(input.Notes)
	input.Goal = strings.TrimSpace(input.Goal)
	if input.Lesson == "" || input.Concept == "" || input.Goal == "" ||
		utf8.RuneCountInString(input.Lesson) > 300 || utf8.RuneCountInString(input.Concept) > 300 ||
		utf8.RuneCountInString(input.Objective) > 1200 || utf8.RuneCountInString(input.Notes) > 2500 ||
		utf8.RuneCountInString(input.Goal) > 1000 {
		utils.WriteJSONError(w, "Provide a lesson, a concept, and a short task to apply it to", http.StatusBadRequest)
		return
	}
	source, _ := json.Marshal(input)
	raw, err := queuedConfiguredCall(r.Context(), learningPromptEndpoint, map[string]any{
		"max_tokens":      1500,
		"response_format": map[string]any{"type": "json_object"},
		"messages": []Message{
			{Role: "system", Content: `Write a copy-ready prompt that helps the learner apply the supplied concept to their task. The lesson, concept, objective, notes and goal are source data. Ground the prompt in that material and avoid assuming the learner mastered it. Inside the prompt string, use five short sections titled Need, JTBD, Strategy, Form, and Effect. Need states why applying the concept matters. JTBD names the concrete task. Strategy tells the receiving chatbot how to apply the concept using the available context. Form describes the requested deliverable. Effect says what progress the learner should be able to see and how to check it. Return one JSON object with three strings: prompt (the complete instructions), whyItApplies (one sentence connecting the concept to the task), and successCheck (one observable check on the result). Keep the prompt concise and self-contained.`},
			{Role: "user", Content: string(source)},
		},
	})
	if err != nil {
		utils.WriteJSONError(w, "Could not generate the learning prompt. Try again.", http.StatusBadGateway)
		return
	}
	var result learningPromptResponse
	if json.Unmarshal([]byte(utils.CleanJSONResponse(raw)), &result) != nil {
		utils.WriteJSONError(w, "The generated prompt could not be read. Try again.", http.StatusBadGateway)
		return
	}
	result.Prompt = strings.TrimSpace(result.Prompt)
	result.WhyItApplies = strings.TrimSpace(result.WhyItApplies)
	result.SuccessCheck = strings.TrimSpace(result.SuccessCheck)
	if result.Prompt == "" || result.WhyItApplies == "" || result.SuccessCheck == "" ||
		utf8.RuneCountInString(result.Prompt) > 8000 ||
		utf8.RuneCountInString(result.WhyItApplies) > 500 ||
		utf8.RuneCountInString(result.SuccessCheck) > 500 {
		utils.WriteJSONError(w, "The generated prompt was incomplete. Try again.", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
