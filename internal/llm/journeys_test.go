package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-core/internal/cache"

	"github.com/redis/go-redis/v9"
)

type journeyModel func(string, map[string]any) (string, error)

func setupJourneyModel(t *testing.T, model journeyModel) *providerService {
	t.Helper()
	service := syntheticProvider(t)
	service.invoke = func(_ context.Context, _, _, _, endpoint string, payload map[string]any) (string, error) {
		if endpoint == "connection-verification" {
			return "OK", nil
		}
		return model(endpoint, payload)
	}
	connectSynthetic(t, registerHandlers(service), "learner-one", "openai", "journey-synthetic-key")
	return service
}

func journeyRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	return learnerHTTP(handler, method, path, "learner-one", body, nil)
}

func TestCourseCreationEntryPoints(t *testing.T) {
	service := setupJourneyModel(t, func(endpoint string, _ map[string]any) (string, error) {
		switch endpoint {
		case "/generate-course":
			return `{"title":"Algebra","units":[{"title":"Linear equations","description":"Solve for x"}]}`, nil
		case "/course-creation/generate":
			return `{"course":{"title":"Algebra","units":[{"title":"Linear equations"}]}}`, nil
		default:
			return "", fmt.Errorf("unexpected endpoint %s", endpoint)
		}
	})
	router := registerHandlers(service)
	for _, test := range []struct{ route, body, want string }{
		{"/generate-course", `{"course":{"title":"Algebra"}}`, `"lessonTitle":"Linear equations"`},
		{"/course-creation/generate", `{"prompt":"Teach me algebra"}`, `"title":"Linear equations"`},
		{"/course-creation/chat", `{"prompt":"Teach me algebra"}`, `"title":"Linear equations"`},
	} {
		res := journeyRequest(router, http.MethodPost, test.route, test.body)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), test.want) {
			t.Fatalf("%s returned %d %s", test.route, res.Code, res.Body)
		}
	}
}

func TestV2ProfessorUsesLessonAndMemory(t *testing.T) {
	service := setupJourneyModel(t, func(endpoint string, payload map[string]any) (string, error) {
		messages, ok := payload["messages"].([]map[string]any)
		if !ok || len(messages) != 2 ||
			strings.Contains(fmt.Sprint(messages[0]["content"]), "Prefers diagrams") ||
			!strings.Contains(fmt.Sprint(messages[1]["content"]), "Prefers diagrams") ||
			!strings.Contains(fmt.Sprint(messages[1]["content"]), "Linear equations") ||
			!strings.Contains(fmt.Sprint(messages[1]["content"]), "What is x?") {
			return "", fmt.Errorf("missing lesson or learner context")
		}
		return `{"response":"x is the unknown value","relevance":"relevant"}`, nil
	})
	router := registerHandlers(service)
	body := `{"agentId":"professor","userId":"learner-one","context":{"userMemory":"Prefers diagrams"},"lessonTitle":"Linear equations","studentMessage":"What is x?"}`
	for _, hit := range []bool{false, true} {
		res := journeyRequest(router, http.MethodPost, "/professor/v2/chat", body)
		var result struct {
			Data     struct{ Response string }
			Metadata struct{ CacheHit bool }
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &result) != nil ||
			result.Data.Response != "x is the unknown value" || result.Metadata.CacheHit != hit {
			t.Fatalf("professor returned %d %s", res.Code, res.Body)
		}
	}
}

func TestExamJourneyAcrossCacheChange(t *testing.T) {
	if os.Getenv("RUN_REDIS_TESTS") != "1" {
		t.Skip("set RUN_REDIS_TESTS=1 to use a local redis-server")
	}
	store := localExamStore(t)
	previousStore := secretStore
	InitExamStore(store)
	t.Cleanup(func() { InitExamStore(previousStore) })
	service := setupJourneyModel(t, func(_ string, _ map[string]any) (string, error) {
		return `TITLE: Algebra
INSTRUCTIONS: Answer the question.
QUESTION_START
ID: q_1
TYPE: single_choice
PROMPT: What is x when x + 2 = 4?
POINTS: 1
REQUIRED: true
DIFFICULTY: easy
OPTIONS: Two | Four
ANSWER_KEY: Two
QUESTION_END`, nil
	})
	router := registerHandlers(service)
	launch := func() *httptest.ResponseRecorder {
		return journeyRequest(router, http.MethodPost, "/generate-exam", `{"sessionId":"test-session","topic":"Algebra","questionCount":1}`)
	}
	res := launch()
	var exam GenerateExamContractResponse
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &exam) != nil || exam.ExamID == "" ||
		strings.Contains(strings.ToLower(res.Body.String()), "answerkey") {
		t.Fatalf("launch returned %d %s", res.Code, res.Body)
	}

	cache.InitGlobal(cache.NewCache(nil))
	router = registerHandlers(service)
	body := fmt.Sprintf(`{"sessionId":"test-session","examId":%q,"userId":"learner-one","answers":{"q_1":"Two"}}`, exam.ExamID)
	var attempts sync.WaitGroup
	for i := 0; i < 4; i++ {
		attempts.Add(1)
		go func() {
			defer attempts.Done()
			res := journeyRequest(router, http.MethodPost, "/submit-session", body)
			if res.Code != http.StatusOK && (res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "GRADING_IN_PROGRESS")) {
				t.Errorf("submit returned %d %s", res.Code, res.Body)
			}
		}()
	}
	attempts.Wait()

	res = launch()
	var restarted GenerateExamContractResponse
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &restarted) != nil || restarted.ExamID != exam.ExamID {
		t.Fatalf("launch retry returned %d %s", res.Code, res.Body)
	}
	res = journeyRequest(router, http.MethodGet, "/exam/result?sessionId=test-session", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"scorePct":100`) {
		t.Fatalf("result returned %d %s", res.Code, res.Body)
	}
	res = journeyRequest(router, http.MethodGet, "/exam/progress?userId=learner-one", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"attempts":1`) {
		t.Fatalf("progress returned %d %s", res.Code, res.Body)
	}
}

func localExamStore(t *testing.T) *cache.UpstashClient {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ml-redis-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "redis.sock")
	server := exec.Command("redis-server", "--port", "0", "--unixsocket", socket, "--save", "", "--appendonly", "no", "--locale-collate", "C")
	server.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	var output bytes.Buffer
	server.Stdout, server.Stderr = &output, &output
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	})
	redisClient := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, MaxRetries: -1})
	t.Cleanup(func() { _ = redisClient.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for redisClient.Ping(ctx).Err() != nil && ctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
	}
	if err := ctx.Err(); err != nil {
		_ = server.Process.Kill()
		_ = server.Wait()
		t.Fatalf("local Redis failed to start: %v\n%s", err, output.String())
	}

	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var args []any
		if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
			http.Error(w, "invalid command", http.StatusBadRequest)
			return
		}
		value, err := redisClient.Do(r.Context(), args...).Result()
		if err != nil && err != redis.Nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": value})
	}))
	t.Cleanup(httpServer.Close)
	return cache.NewUpstashClient(httpServer.URL, "test-token")
}
