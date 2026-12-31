package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"agent-core/internal/cache"
	"agent-core/internal/llm/utils"
	"agent-core/internal/prompt"
)

// Both historical courseUnit and the actual classroom courseDetails contract
// are supported. Keep structured notes and history as data, never as system roles.
type ChatAgentRequest struct {
	Title           string          `json:"lessonTitle"`
	Objective       string          `json:"objective"`
	LessonObjective string          `json:"lessonObjective,omitempty"`
	Difficulty      string          `json:"difficulty"`
	EducationLevel  string          `json:"education_level"`
	AgentRole       string          `json:"agent_role"`
	ActivityId      string          `json:"activityId"`
	StudentMessage  string          `json:"studentMessage"`
	StudentProfile  UserProfile     `json:"studentProfile"`
	CourseUnit      CourseUnit      `json:"courseUnit"`
	CourseDetails   json.RawMessage `json:"courseDetails,omitempty"`
	Notes           interface{}     `json:"notes"`
	ChatHistory     []interface{}   `json:"chatHistory"`
	LeaderRole      string          `json:"leader"`
	Persona         *Persona        `json:"persona,omitempty"`
	CurrentQuestion json.RawMessage `json:"currentQuestion,omitempty"`
	ExamContext     json.RawMessage `json:"examContext,omitempty"`
	QuestionPhase   string          `json:"questionPhase,omitempty"`
}

func decodeChatRequest(raw []byte, role string) (ChatAgentRequest, error) {
	var req ChatAgentRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return req, err
	}
	// Old examiner clients sent a JSON user message nested inside messages.
	// Only parse its data; the client-provided system message is never forwarded.
	var legacy struct {
		Question string    `json:"question"`
		Messages []Message `json:"messages"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return req, err
	}
	if role == string(ExaminerAgent) && strings.TrimSpace(req.StudentMessage) == "" && legacy.Question == "" {
		for i := len(legacy.Messages) - 1; i >= 0; i-- {
			if legacy.Messages[i].Role != "user" {
				continue
			}
			var nested ChatAgentRequest
			var question struct {
				Question string `json:"question"`
			}
			content := []byte(legacy.Messages[i].Content)
			if json.Unmarshal(content, &nested) != nil || json.Unmarshal(content, &question) != nil {
				return req, fmt.Errorf("invalid examiner message")
			}
			nested.Persona = req.Persona
			req = nested
			legacy.Question = question.Question
			break
		}
	}
	if strings.TrimSpace(req.StudentMessage) == "" {
		req.StudentMessage = legacy.Question
	}
	req.StudentMessage = strings.TrimSpace(req.StudentMessage)
	req.AgentRole = role
	if req.Objective == "" {
		req.Objective = req.LessonObjective
	}
	if req.Objective == "" {
		req.Objective = req.CourseUnit.Objective
	}
	if req.Title == "" {
		req.Title = req.CourseUnit.Title
	}
	if len(req.ChatHistory) > 20 {
		req.ChatHistory = req.ChatHistory[len(req.ChatHistory)-20:]
	}
	if req.StudentMessage == "" {
		return req, fmt.Errorf("studentMessage is required")
	}
	return req, nil
}

func assessmentActive(req ChatAgentRequest) bool {
	if strings.EqualFold(req.QuestionPhase, "during_exam") {
		return true
	}
	var context struct {
		IsExamActive bool `json:"isExamActive"`
	}
	_ = json.Unmarshal(req.ExamContext, &context)
	return context.IsExamActive
}

func chatHandlerWithRole(promptKey, agentRole, endpoint string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
			return
		}
		req, err := decodeChatRequest(raw, agentRole)
		if err != nil {
			utils.WriteJSONError(w, "Provide a valid student question", http.StatusBadRequest)
			return
		}
		// During an active assessment the tutor must not supply an answer or hint.
		// Do not send the question or any possible answer material to the model.
		if agentRole == string(ExaminerAgent) && assessmentActive(req) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"response": "During the assessment, I can remind you to read the question carefully and manage your remaining time. I can explain the answer and reasoning after you submit."})
			return
		}
		if agentRole == string(ProfessorAgent) && strings.TrimSpace(req.Title) == "" && strings.TrimSpace(req.Objective) == "" && (len(req.CourseDetails) == 0 || string(req.CourseDetails) == "null" || string(req.CourseDetails) == "{}") && (req.Notes == nil || req.Notes == "") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"response": "Which lesson or learning objective are you working on?"})
			return
		}
		base, err := prompt.GetPrompt(promptKey)
		if err != nil {
			utils.WriteJSONError(w, "Failed to load chat prompt", http.StatusInternalServerError)
			return
		}
		system := base + "\n" + groundingPolicy + "\n" + conversationInstruction(endpoint) + "\nReturn one JSON object with response and relevance strings. No other fields."
		source, err := json.Marshal(req)
		if err != nil {
			utils.WriteJSONError(w, "Invalid request data", http.StatusBadRequest)
			return
		}
		keyData, _ := json.Marshal([]string{endpoint, system, string(source)})
		key := learnerCacheKey(r.Context(), string(keyData))
		if cached, found, _ := cache.Get().CheckByPayload(key); found {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(cached)
			return
		}
		model, err := queuedModelCall(r.Context(), endpoint, []Message{{Role: "system", Content: system}, {Role: "user", Content: string(source)}})
		if err != nil {
			utils.WriteJSONError(w, "Failed to generate chat response", http.StatusBadGateway)
			return
		}
		validated, err := parseGroundedObject(endpoint, model)
		if err != nil {
			utils.WriteJSONError(w, "Invalid tutor response. Try again.", http.StatusBadGateway)
			return
		}
		var result struct {
			Response string `json:"response"`
		}
		if json.Unmarshal(validated, &result) != nil {
			utils.WriteJSONError(w, "Invalid tutor response", http.StatusBadGateway)
			return
		}
		response, _ := json.Marshal(result)
		_ = cache.Get().CacheByPayload(key, response)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response)
	}
}

var ProfessorChatHandler = chatHandlerWithRole("professorChatPrompt", string(ProfessorAgent), "/professor-chat")
var LibrarianChatHandler = chatHandlerWithRole("librarianChatPrompt", string(LibrarianAgent), "/librarian-chat")
var ExaminerChatHandler = chatHandlerWithRole("examinerChatPrompt", string(ExaminerAgent), "/examiner-chat")
var ChatHandler = chatHandlerWithRole("professorChatPrompt", string(ProfessorAgent), "/chat")
