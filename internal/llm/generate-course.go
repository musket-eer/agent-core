package llm

import (
	"agent-core/internal/cache"
	"agent-core/internal/llm/utils"
	"agent-core/internal/prompt"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// add another type called course desinger instruction
type RawCourseUnit struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Objective   string `json:"objective"`
	Assessment  string `json:"assessment"`
}

type RawCourse struct {
	Title          string          `json:"title"`
	Description    string          `json:"description"`
	Units          []RawCourseUnit `json:"units"`
	ReferenceBooks []string        `json:"referenceBooks"`
}

type CourseUnit struct {
	ID          string `json:"id"`
	Title       string `json:"lessonTitle"`
	Description string `json:"description"`
	Objective   string `json:"objective"`
	Assessment  string `json:"assessment"`
}

type CourseResponse struct {
	ID                 string       `json:"id"`
	Title              string       `json:"title"`
	Description        string       `json:"description"`
	Difficulty         string       `json:"difficultyLevel"`
	WeeklyHours        int          `json:"weeklyHours"`
	PriorKnowledge     []string     `json:"priorKnowledge"`
	Units              []CourseUnit `json:"units"`
	CreatedAt          string       `json:"createdAt"`
	UpdatedAt          string       `json:"updatedAt"`
	Progress           int          `json:"progress"`
	CurrentLessonIndex int          `json:"currentLessonIndex"`
	Lessons            int          `json:"lessons"`
	ReferenceBooks     []string     `json:"referenceBooks"`
}

func GenerateCourseHandler(w http.ResponseWriter, r *http.Request) {
	log.Printf("[GenerateCourseHandler] Incoming request: %s %s", r.Method, r.URL.Path)
	if r.Method != http.MethodPost {
		log.Printf("[GenerateCourseHandler] Invalid method: %s", r.Method)
		utils.WriteJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract payload from frontend (goals, profile, etc.)
	type Course struct {
		Title              string   `json:"title"`
		Description        string   `json:"description"`
		Difficulty         string   `json:"difficultyLevel"`
		WeeklyHours        int      `json:"weeklyHours"`
		PriorKnowledge     []string `json:"priorKnowledge"`
		LearningObjectives []string `json:"objectives"`
		ReferenceBooks     []string `json:"referenceBooks"`
		Lessons            int      `json:"lessons"`
	}
	type ProfileData struct {
		Name           string   `json:"name"`
		EducationLevel string   `json:"educationLevel"`
		Interests      []string `json:"interests"`
		CareerGoals    []string `json:"careerGoals"`
	}
	type CoursePayLoad struct {
		Course      Course      `json:"course"`
		ProfileData ProfileData `json:"profileData"`
	}

	var req CoursePayLoad
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[GenerateCourseHandler] Failed to decode request: %v", err)
		utils.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	systemPrompt, err := prompt.GetPrompt("courseGenerationPrompt")
	if err != nil {
		log.Printf("[GenerateCourseHandler] Failed to load prompt: %v", err)
		utils.WriteJSONError(w, "Failed to load prompt", http.StatusInternalServerError)
		return
	}
	log.Printf("[GenerateCourseHandler] Loaded system prompt")

	// --- Combine input
	userMessage := map[string]interface{}{
		"course":      req.Course,
		"profileData": req.ProfileData,
	}
	userMessageJson, _ := json.Marshal(userMessage)
	fullMessages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: string(userMessageJson)},
	}

	// Include the endpoint and prompt in the cache identity.
	combinedBytes, _ := json.Marshal(fullMessages)

	// Check cache
	payloadStr := learnerCacheKey(r.Context(), "/generate-course:"+r.Header.Get("Idempotency-Key")+":"+string(combinedBytes))
	cacheInstance := cache.Get()
	for {
		if cached, found, _ := cacheInstance.CheckByPayload(payloadStr); found {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(cached)
			return
		}
		leader, release := beginQueuedRequest(r.Context(), payloadStr)
		if leader {
			defer release()
			// A completed request may have populated the cache while we acquired the slot.
			if cached, found, _ := cacheInstance.CheckByPayload(payloadStr); found {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(cached)
				return
			}
			break
		}
		if r.Context().Err() != nil {
			return
		}
	}
	log.Printf("[GenerateCourseHandler] Cache miss, calling LLM")
	response, err := queuedModelCall(r.Context(), "/generate-course", fullMessages)
	if err != nil {
		log.Printf("[GenerateCourseHandler] LLM call failed: %v", err)
		utils.WriteJSONError(w, "LLM call failed", http.StatusInternalServerError)
		return
	}
	log.Printf("[GenerateCourseHandler] Received LLM response")

	// Clean up JSON response
	cleaned := utils.CleanJSONResponse(response)
	// Parse the raw structure from LLM
	var raw RawCourse
	if err := json.Unmarshal([]byte(cleaned), &raw); err != nil {
		log.Printf("[GenerateCourseHandler] Failed to unmarshal LLM response: %v", err)
		utils.WriteJSONError(w, "LLM response unmarshal failed", http.StatusBadRequest)
		return
	}
	outline := CourseGraphCourse{
		Title: raw.Title, Description: raw.Description, ReferenceBooks: raw.ReferenceBooks,
		Objectives: req.Course.LearningObjectives, PriorKnowledge: req.Course.PriorKnowledge,
		DifficultyLevel: req.Course.Difficulty, WeeklyHours: req.Course.WeeklyHours,
	}
	for _, unit := range raw.Units {
		outline.Units = append(outline.Units, CourseGraphUnit{
			Title: unit.Title, Objective: unit.Objective, Assessment: unit.Assessment,
		})
	}
	if err := validateCourseOutline(outline); err != nil {
		log.Printf("[GenerateCourseHandler] Invalid outline: %v", err)
		utils.WriteJSONError(w, "Invalid generated course outline", http.StatusBadGateway)
		return
	}

	// Enrich into full structure
	now := time.Now().Format(time.RFC3339)
	courseID := uuid.New().String()

	var enrichedUnits []CourseUnit
	for i, unit := range outline.Units {
		enrichedUnits = append(enrichedUnits, CourseUnit{
			ID:          uuid.New().String(),
			Title:       unit.Title,
			Description: raw.Units[i].Description,
			Objective:   unit.Objective,
			Assessment:  unit.Assessment,
		})
	}

	parsed := CourseResponse{
		ID:                 courseID,
		Title:              outline.Title,
		Description:        outline.Description,
		Difficulty:         outline.DifficultyLevel,
		WeeklyHours:        outline.WeeklyHours,
		PriorKnowledge:     outline.PriorKnowledge,
		Units:              enrichedUnits,
		CreatedAt:          now,
		UpdatedAt:          now,
		Progress:           0,
		CurrentLessonIndex: 0,
		Lessons:            len(enrichedUnits),
		ReferenceBooks:     outline.ReferenceBooks,
	}

	finalBytes, err := json.Marshal(parsed)
	if err != nil {
		log.Printf("[GenerateCourseHandler] Failed to serialize response: %v", err)
		utils.WriteJSONError(w, "Failed to serialize response", http.StatusInternalServerError)
		return
	}
	// Store response in cache
	_ = cache.Get().CacheByPayload(payloadStr, finalBytes)
	log.Printf("[GenerateCourseHandler] Successfully generated course, cached response")
	w.Header().Set("Content-Type", "application/json")
	w.Write(finalBytes)
}
