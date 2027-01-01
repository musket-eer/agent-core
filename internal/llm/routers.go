// Here we implement the files that map an endpoint to its Bedrock configurations
// For every endpoint, we can grab quick configs and also call Bedrock API here.
package llm

import (
	"agent-core/internal/agentschool"
	"agent-core/internal/llm/utils"
	"agent-core/internal/llm/v2/handlers"
	"agent-core/internal/llm/v2/types"
	"agent-core/internal/materials"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
)

// RegisterHandlers returns a ServeMux with all Bedrock endpoints mapped.

func logRequest(endpoint string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log.Printf("[logRequest] Incoming request: %s %s", r.Method, endpoint)
		// Set CORS headers
		origin := r.Header.Get("Origin")
		switch origin {
		case "http://localhost:3000":
			w.Header().Set("Access-Control-Allow-Origin", origin)
		default:
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Add("Vary", "Origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Idempotency-Key, X-Provider-Connection-Version, X-Learning-Operation-ID, X-Request-ID, X-Admin-Token")
		w.Header().Set("Access-Control-Expose-Headers", "X-Operation-ID, X-Learning-Receipt, X-Lesson-Cache")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		handler(w, r)
	}
}

func recoverPanics(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				// ErrAbortHandler is the documented way to abort a response.
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				log.Printf("[panic] %s %s: %v\n%s", r.Method, r.URL.Path, recovered, debug.Stack())
				utils.WriteJSONError(w, "Internal server error", http.StatusInternalServerError)
			}
		}()
		next(w, r)
	}
}

func RegisterHandlers() http.Handler {
	return registerHandlers(newProviderService())
}

func registerHandlers(providers *providerService) http.Handler {
	mux := http.NewServeMux()
	handle := func(path string, handler http.HandlerFunc) {
		if !strings.HasPrefix(path, "/v2/feature-flags") {
			handler = providers.requireLearner(handler)
		}
		mux.HandleFunc(path, logRequest(path, recoverPanics(handler)))
	}
	agentschool.Register(handle)
	handle("/api/v1/human-school/evaluations", agentschool.Evaluation("human"))
	handle("/api/v1/human-school/evaluations/review", courseReview("human"))
	handle("/course-creation/materials/evidence", agentschool.Evidence("human"))
	handle("/course-creation/materials/import", materials.Import)
	handle("/course-creation/materials/draft", materialsDraft(false))
	if agentschool.Enabled() {
		handle(agentschool.Prefix+"evaluations", agentschool.Evaluation("agent"))
		handle(agentschool.Prefix+"evaluations/review", courseReview("agent"))
		handle(agentschool.Prefix+"materials/evidence", agentschool.Evidence("agent"))
		handle(agentschool.Prefix+"materials/import", materials.Import)
		handle(agentschool.Prefix+"materials/draft", materialsDraft(true))
	}
	handle("/ai/provider", providers.providerHandler)
	handle("/learning/effects", learningEffectsHandler)

	// Existing endpoints
	handle("/generate-lesson", GenerateLessonHandler)
	handle("/generate-course", GenerateCourseHandler)
	handle("/generate-exam", GenerateExamHandler)
	handle("/exam/generate", GenerateExamHandler)
	handle("/mostlearned/generate-exam", GenerateExamHandler)
	handle("/course-exams/launch", GenerateExamHandler)
	handle("/generate-course-exam", GenerateExamHandler)
	handle("/submit-session", SubmitSessionHandler)
	handle("/exam/submit-session", SubmitSessionHandler)
	handle("/mostlearned/submit-session", SubmitSessionHandler)
	handle("/exam/result", GetExamResultHandler)
	handle("/exam/progress", GetExamProgressHandler)
	handle("/generate-course-graph", GenerateCourseGraphHandler)
	handle("/generate-lesson-index-plan", GenerateLessonIndexPlanHandler)
	handle("/generate-notes", GenerateNotesHandler)
	handle("/generate-exams", GenerateExamsHandler)
	handle("/generate-prelesson-ritual", GeneratePrelessonRitualHandler)
	handle("/generate-resources", GenerateResourcesHandler)
	handle("/videos/youtube/search", searchYouTubeVideosHandler)
	handle("/chat", ChatHandler)
	handle("/professor-chat", ProfessorChatHandler)
	handle("/librarian-chat", LibrarianChatHandler)
	handle("/examiner-chat", ExaminerChatHandler)

	// Orchestrator Agent endpoint
	handle("/ai/orchestrator", OrchestratorHandler)

	// Project Generation endpoint (stateless, aligned with frontend)
	handle("/generate-project", GenerateProjectHandler)
	handle("/api/prompts/generate", GenerateProjectPromptHandler)
	handle(learningPromptEndpoint, GenerateLearningPromptHandler)
	handle("/api/prompts/generate-project-prompt", GenerateProjectPromptHandler)
	handle("/api/prompts/generate-from-graph", GenerateProjectPromptHandler)
	handle("/api/prompt-graph", GenerateProjectPromptHandler)

	// Generate Tasks endpoint (for milestone task generation)
	handle("/generate-tasks", GenerateTasksHandler)

	// Prompt-based course creation compatibility route.
	// The supported product flows are:
	// 1. structured form generation via /generate-course
	// 2. one-shot prompt generation via /course-creation/generate
	// The legacy chat path also accepts one-shot generation payloads.
	handle("/course-creation/chat", CourseCreationChatHandler)
	handle("/course-creation/generate", CourseCreationGenerateHandler)

	// Optional: Milestone task refinement endpoint
	handle("/ai/projects/milestone-to-tasks", MilestoneToTasksHandler)

	// Dashboard Agent endpoints
	handle("/dashboard/insights", DashboardInsightsHandler)
	handle("/dashboard/recommendations", DashboardRecommendationsHandler)
	handle("/dashboard/analyze-progress", DashboardAnalyzeProgressHandler)
	handle("/dashboard/chat", DashboardChatHandler)

	// Course Browse Agent endpoints
	handle("/courses/intelligent-search", CourseIntelligentSearchHandler)
	handle("/courses/explain-relevance", CourseExplainRelevanceHandler)
	handle("/courses/compare", CourseCompareHandler)
	handle("/courses/suggest-path", CourseSuggestPathHandler)
	handle("/courses/chat", CourseChatHandler)
	handle("/lessons/animated-knowledge-graph", GenerateAnimatedKnowledgeGraphHandler)
	handle("/lessons/animated-slide-content", GenerateAnimatedSlideContentHandler)
	handle("/lessons/artifacts/execute", lessonArtifactExecutionHandler)
	handle("/lessons/animated-slide-scene-content", GenerateAnimatedSlideSceneContentHandler)
	handle("/animated-video/tree-slide", GenerateAnimatedTreeSlideHandler)
	handle("/animated-video/node-content", GenerateAnimatedNodeContentHandler)

	// Reflection Agent endpoints
	handle("/reflection/generate-prompts", ReflectionGeneratePromptsHandler)
	handle("/reflection/analyze", ReflectionAnalyzeHandler)
	handle("/reflection/learning-insights", ReflectionLearningInsightsHandler)
	handle("/reflection/period-summary", ReflectionPeriodSummaryHandler)
	handle("/reflection/chat", ReflectionChatHandler)
	handle("/reflection/suggest-exercises", ReflectionSuggestExercisesHandler)
	handle("/reflection/generate-task-reflection", GenerateTaskReflectionHandler)
	handle("/reflection/task-prompts", TaskPromptsHandler)
	handle("/reflection/analyze-task", AnalyzeTaskHandler)

	// Tasks Agent endpoints
	handle("/tasks/generate-suggestions", TasksGenerateSuggestionsHandler)
	handle("/tasks/prioritize", TasksPrioritizeHandler)
	handle("/tasks/break-down", TasksBreakDownHandler)
	handle("/tasks/productivity-insights", TasksProductivityInsightsHandler)
	handle("/tasks/generate-schedule", TasksGenerateScheduleHandler)
	handle("/tasks/chat", TasksChatHandler)
	handle("/tasks/motivation", TasksMotivationHandler)

	// Librarian Agent endpoints
	handle("/chat-video", ChatVideoHandler)
	handle("/recommend-videos", RecommendVideosHandler)
	handle("/summarize-video", SummarizeVideoHandler)
	handle("/extract-concepts", ExtractConceptsHandler)
	handle("/generate-quiz", GenerateQuizHandler)
	handle("/find-topic", FindTopicHandler)

	// Project Assistant Agent endpoints
	handle("/projects/chat", ProjectsChatHandler)
	handle("/projects/suggestions", ProjectsSuggestionsHandler)
	handle("/projects/help", ProjectsHelpHandler)
	handle("/projects/break-down", ProjectsBreakDownHandler)
	handle("/projects/resources", ProjectsResourcesHandler)

	// Project AI Agent endpoints (stateless)
	handle("/projects/create", ProjectCreatorHandler)
	handle("/projects/assist", ProjectAssistantHandler)
	handle("/projects/translate-milestones", MilestoneTranslatorHandler)

	// ============================================================================
	// V2 Endpoints - Memory Architecture Integration
	// ============================================================================

	// Tasks Agent V2 endpoints
	handle("/tasks/v2/generate-suggestions", v2Handler[types.V2TasksGenerateSuggestionsRequest, types.V2TasksGenerateSuggestionsResponse]("/tasks/v2/generate-suggestions", "Suggest feasible learning tasks and include estimates in minutes.", true))
	handle("/tasks/v2/prioritize", v2Handler[types.V2TasksPrioritizeRequest, types.V2TasksPrioritizeResponse]("/tasks/v2/prioritize", "Rank the supplied tasks using their existing IDs and explain what fits the available time.", false))
	handle("/tasks/v2/break-down", v2Handler[types.V2TasksBreakDownRequest, types.V2TasksBreakDownResponse]("/tasks/v2/break-down", "Break the task into ordered steps with estimates in minutes and dependency IDs.", false))
	handle("/tasks/v2/insights", v2Handler[types.V2TasksInsightsRequest, types.V2TasksInsightsResponse]("/tasks/v2/insights", "Identify productivity patterns grounded in the supplied history. Flag missing data.", false))
	handle("/tasks/v2/chat", v2Handler[types.V2TasksChatRequest, types.V2TasksChatResponse]("/tasks/v2/chat", "Answer the latest learner message and suggest actionable next steps.", false))

	// Reflection Agent V2 endpoints
	handle("/reflection/v2/generate-questions", v2Handler[types.V2ReflectionGenerateQuestionsRequest, types.V2ReflectionGenerateQuestionsResponse]("/reflection/v2/generate-questions", "Ask reflection questions suited to the activity and requested depth.", false))
	handle("/reflection/v2/generate-journal", v2Handler[types.V2ReflectionGenerateJournalRequest, types.V2ReflectionGenerateJournalResponse]("/reflection/v2/generate-journal", "Write a first-person journal entry grounded in the learner responses.", false))
	handle("/reflection/v2/insights", v2Handler[types.V2ReflectionInsightsRequest, types.V2ReflectionInsightsResponse]("/reflection/v2/insights", "Identify patterns, growth areas, and milestones supported by the reflections.", false))
	handle("/reflection/v2/quick-reflection", v2Handler[types.V2ReflectionQuickReflectionRequest, types.V2ReflectionQuickReflectionResponse]("/reflection/v2/quick-reflection", "Summarize what the learner did, learned, and can try next using their completion data and responses.", false))
	handle("/reflection/v2/chat", v2Handler[types.V2ReflectionChatRequest, types.V2ReflectionChatResponse]("/reflection/v2/chat", "Answer the latest learner message and suggest relevant follow-up questions.", false))

	// Professor Agent V2 endpoints
	handle("/professor/v2/chat", v2Handler[types.ProfessorChatV2Request, types.ProfessorChatV2Response]("/professor/v2/chat", "Answer the student in the context of the current lesson.", true))
	handle("/professor/v2/generate-notes", v2Handler[types.ProfessorGenerateNotesV2Request, types.ProfessorGenerateNotesV2Response]("/professor/v2/generate-notes", "Put the Markdown in the notes field. Choose the structure for the current objective.", true))
	handle("/professor/v2/insights", v2Handler[types.ProfessorInsightsV2Request, types.ProfessorInsightsV2Response]("/professor/v2/insights", "Summarize learning patterns supported by the available context and identify evidence gaps.", true))
	handle("/professor/v2/explain", v2Handler[types.ProfessorExplainV2Request, types.ProfessorExplainV2Response]("/professor/v2/explain", "Explain the concept at the requested difficulty with a concrete example.", true))
	handle("/professor/v2/practice-questions", v2Handler[types.ProfessorPracticeQuestionsV2Request, types.ProfessorPracticeQuestionsV2Response]("/professor/v2/practice-questions", "Write the requested number and type of practice questions with explanations.", true))

	// Feature flags management endpoints
	handle("/v2/feature-flags", handlers.FeatureFlagsHandler)
	handle("/v2/feature-flags/stats", handlers.FeatureFlagsStatsHandler)
	handle("/v2/feature-flags/simulate", handlers.FeatureFlagsSimulateHandler)

	log.Println("[Router] V2 endpoints registered successfully")

	return mux
}
