package llm

import (
	"agent-core/internal/llm/utils"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

// OrchestratorHandler - POST /ai/orchestrator
func OrchestratorHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[OrchestratorHandler] Incoming request: %s %s", r.Method, r.URL.Path)

	var req OrchestratorRequest
	if r.Method != http.MethodPost {
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		log.Printf("[OrchestratorHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Validate required fields
	if learner := requestLearner(r.Context()); learner != nil {
		req.UserID = learner.userID
	}
	if req.UserID == "" || req.Message == "" {
		log.Printf("[OrchestratorHandler] Missing required fields")
		utils.WriteJSONError(w, "userId and message are required", http.StatusBadRequest)
		return
	}

	// Call LLM to get orchestrator response
	response := handleLLMRequest(w, r, req, "orchestratorPrompt", "/ai/orchestrator")
	if response == nil {
		return
	}

	// Parse LLM response
	var llmResponse struct {
		Reply      string                `json:"reply"`
		Commands   []OrchestratorCommand `json:"commands"`
		SessionID  string                `json:"sessionId,omitempty"`
		UsedAgents []string              `json:"usedAgents,omitempty"`
	}

	if err := json.Unmarshal(response, &llmResponse); err != nil {
		log.Printf("[OrchestratorHandler] Failed to parse LLM response: %v", err)
		// Fallback: treat entire response as reply
		llmResponse.Reply = string(response)
		llmResponse.Commands = []OrchestratorCommand{}
	}

	// Validate and sanitize commands
	validatedCommands := validateCommands(llmResponse.Commands, req.AppContext)
	if len(validatedCommands) != len(llmResponse.Commands) {
		validatedCommands = []OrchestratorCommand{}
		llmResponse.Reply = "I could not verify the requested action against your current tasks or workspace. Please clarify which item you mean."
	}

	// Build response
	orchestratorResponse := OrchestratorResponse{
		Reply:    llmResponse.Reply,
		Commands: validatedCommands,
		Meta: OrchestratorMeta{
			SessionID:  llmResponse.SessionID,
			UsedAgents: llmResponse.UsedAgents,
		},
	}

	// If no session ID from LLM, use the one from request or generate placeholder
	if orchestratorResponse.Meta.SessionID == "" {
		if req.SessionID != "" {
			orchestratorResponse.Meta.SessionID = req.SessionID
		} else {
			orchestratorResponse.Meta.SessionID = "orchestrator-session"
		}
	}

	finalBytes, _ := json.Marshal(orchestratorResponse)
	w.Header().Set("Content-Type", "application/json")
	w.Write(finalBytes)

	log.Printf("[OrchestratorHandler] Successfully processed request with %d commands", len(validatedCommands))
}

// Context IDs are candidate references, not authorization. The frontend must
// resolve ownership against the signed-in learner before any side effect.
func contextIDs(context map[string]interface{}, direct []string, lists []string, idField string) map[string]bool {
	ids := map[string]bool{}
	for _, key := range direct {
		if id, ok := context[key].(string); ok && id != "" {
			ids[id] = true
		}
	}
	for _, key := range lists {
		if entries, ok := context[key].([]interface{}); ok {
			for _, entry := range entries {
				if item, ok := entry.(map[string]interface{}); ok {
					for _, field := range []string{"id", idField} {
						if id, ok := item[field].(string); ok && id != "" {
							ids[id] = true
							break
						}
					}
				}
			}
		}
	}
	return ids
}

func validateCommands(commands []OrchestratorCommand, context map[string]interface{}) []OrchestratorCommand {
	if len(commands) > 12 {
		return []OrchestratorCommand{}
	}
	tasks := contextIDs(context, []string{"selectedTaskId", "currentTaskId"}, []string{"recentTasks", "tasks"}, "taskId")
	projects := contextIDs(context, []string{"projectId", "currentProjectId", "selectedProjectId"}, []string{"projects", "recentProjects"}, "projectId")
	courses := contextIDs(context, []string{"courseId", "currentCourseId", "selectedCourseId"}, []string{"courses", "recentCourses"}, "courseId")
	valid := []OrchestratorCommand{}
	for _, cmd := range commands {
		cmd.Type = strings.ToLower(strings.TrimSpace(cmd.Type))
		fields := map[string]bool{}
		required := map[string]int{}
		switch cmd.Type {
		case CommandCreateTask:
			fields = map[string]bool{"title": true, "when": true, "priority": true, "projectId": true, "courseId": true, "description": true}
			required["title"] = 300
			if p, ok := cmd.Payload["priority"]; ok && p != nil {
				v, ok := p.(string)
				if !ok || !map[string]bool{"low": true, "medium": true, "high": true, "critical": true}[v] {
					return []OrchestratorCommand{}
				}
			}
			if date, ok := cmd.Payload["when"]; ok && date != nil {
				v, ok := date.(string)
				if !ok {
					return []OrchestratorCommand{}
				}
				if v != "" {
					if _, err := time.Parse(time.RFC3339, v); err != nil {
						return []OrchestratorCommand{}
					}
				}
			}
			for key, ids := range map[string]map[string]bool{"projectId": projects, "courseId": courses} {
				if ref, ok := cmd.Payload[key]; ok && ref != nil {
					id, ok := ref.(string)
					if !ok || (id != "" && !ids[id]) {
						return []OrchestratorCommand{}
					}
				}
			}
		case CommandCompleteTask, CommandFocusTask:
			fields["taskId"] = true
			required["taskId"] = 160
		case CommandUpdateTaskNotes:
			fields["taskId"] = true
			fields["notes"] = true
			required["taskId"] = 160
			required["notes"] = 8000
		case CommandGenerateTaskReflection:
			fields["taskId"] = true
			fields["userReflection"] = true
			required["taskId"] = 160
		case CommandNavigate:
			fields["view"] = true
			required["view"] = 40
			v, ok := cmd.Payload["view"].(string)
			if !ok || !map[string]bool{"tasks": true, "completed_tasks": true, "courses": true, "dashboard": true}[v] {
				return []OrchestratorCommand{}
			}
		default:
			return []OrchestratorCommand{}
		}
		for key, value := range cmd.Payload {
			if !fields[key] {
				return []OrchestratorCommand{}
			}
			if value != nil {
				v, ok := value.(string)
				if !ok || len(v) > 8000 {
					return []OrchestratorCommand{}
				}
			}
		}
		for key, limit := range required {
			v, ok := cmd.Payload[key].(string)
			if !ok || strings.TrimSpace(v) == "" || len(v) > limit {
				return []OrchestratorCommand{}
			}
		}
		if id, ok := cmd.Payload["taskId"].(string); ok && !tasks[id] {
			return []OrchestratorCommand{}
		}
		valid = append(valid, cmd)
	}
	return valid
}
