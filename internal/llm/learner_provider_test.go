package llm

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"agent-core/internal/cache"
	"agent-core/internal/llm/v2/middleware"
)

type providerTestStore struct {
	mu   sync.Mutex
	rows map[string][]byte
}

func (s *providerTestStore) Retrieve(key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.rows[key]), nil
}

func (s *providerTestStore) Store(key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[key] = bytes.Clone(value)
	return nil
}

func (s *providerTestStore) Replace(key, expected string, value []byte) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prior providerConnection
	if raw := s.rows[key]; raw != nil {
		if err := json.Unmarshal(raw, &prior); err != nil {
			return false, err
		}
	}
	if prior.Version != expected {
		return false, nil
	}
	s.rows[key] = bytes.Clone(value)
	return true, nil
}

func syntheticProvider(t *testing.T) *providerService {
	t.Helper()
	t.Setenv("PROMPT_DIR", "../../configs/prompts")
	previousCache := cache.Global
	cache.InitGlobal(cache.NewCache(nil))
	t.Cleanup(func() { cache.Global = previousCache })
	flags := middleware.InitFeatureFlags()
	flags.SetV2Enabled(true)
	flags.SetV2RolloutPercentage(100)
	block, err := aes.NewCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	seal, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return &providerService{
		authenticate: func(_ context.Context, token string) (string, error) {
			switch token {
			case "learner-one", "learner-two":
				return token, nil
			default:
				return "", connectionError("SIGN_IN_REQUIRED", "Sign in again", 401)
			}
		},
		store:  &providerTestStore{rows: make(map[string][]byte)},
		seal:   seal,
		models: map[string]string{"openai": "synthetic-openai", "anthropic": "synthetic-anthropic"},
	}
}

func learnerHTTP(router http.Handler, method, path, user, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+user)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func connectSynthetic(t *testing.T, router http.Handler, user, provider, key string) providerConnection {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"provider": provider, "apiKey": key})
	w := learnerHTTP(router, "PUT", "/ai/provider", user, string(raw), nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), key) {
		t.Fatalf("connection response = %d %s", w.Code, w.Body)
	}
	var body struct {
		Version string `json:"connectionVersion"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Version == "" {
		t.Fatalf("missing connection version: %s", w.Body)
	}
	return providerConnection{Version: body.Version}
}

func TestTeachingProviderIsolationAndRevocation(t *testing.T) {
	service := syntheticProvider(t)
	var mu sync.Mutex
	var calls []string
	service.invoke = func(_ context.Context, provider, model, key, endpoint string, payload map[string]any) (string, error) {
		if endpoint == "connection-verification" {
			if key == "rejected" {
				return "", connectionError("PROVIDER_KEY_INVALID", "Replace the provider credential", 422)
			}
			return "OK", nil
		}
		mu.Lock()
		calls = append(calls, provider+":"+model+":"+key)
		mu.Unlock()
		return `{"explanation":"A worked example."}`, nil
	}
	router := registerHandlers(service)
	path := "/professor/v2/explain"
	req := `{"agentId":"professor","concept":"linear equations"}`
	for _, tc := range []struct {
		user, body string
		status     int
	}{
		{"", req, 401}, {"learner-one", req, 412}, {"learner-one", `{"agentId":"professor","userId":"learner-two","concept":"linear equations"}`, 403},
	} {
		if r := learnerHTTP(router, "POST", path, tc.user, tc.body, nil); r.Code != tc.status {
			t.Fatalf("%s: status=%d body=%s", tc.user, r.Code, r.Body)
		}
	}
	if len(calls) != 0 {
		t.Fatal("unauthorized requests reached the provider")
	}
	one := connectSynthetic(t, router, "learner-one", "openai", "synthetic-key-one")
	connectSynthetic(t, router, "learner-two", "anthropic", "synthetic-key-two")
	stored, err := service.store.Retrieve(providerKey("learner-one"))
	if err != nil || bytes.Contains(stored, []byte("synthetic-key-one")) {
		t.Fatal("stored credential was not sealed")
	}
	var group sync.WaitGroup
	for _, user := range []string{"learner-one", "learner-two"} {
		group.Add(1)
		go func() {
			defer group.Done()
			r := learnerHTTP(router, "POST", path, user, req, nil)
			receipt := r.Header().Get("X-Learning-Receipt")
			if r.Code != 200 || receipt == "" {
				t.Errorf("generation failed: %d %s", r.Code, r.Body)
			}
			wrong := user + "-different"
			if _, ok := (&learnerRequest{service: service, userID: wrong}).readLearningReceipt(receipt); ok {
				t.Error("receipt crossed learner boundary")
			}
		}()
	}
	group.Wait()
	observed := strings.Join(calls, ",")
	if len(calls) != 2 || !strings.Contains(observed, "openai:synthetic-openai:synthetic-key-one") ||
		!strings.Contains(observed, "anthropic:synthetic-anthropic:synthetic-key-two") {
		t.Fatalf("wrong synthetic dispatches: %v", calls)
	}
	if r := learnerHTTP(router, "PUT", "/ai/provider", "learner-one", `{"provider":"anthropic","apiKey":"rejected"}`, nil); r.Code != 422 {
		t.Fatalf("bad replacement accepted: %d", r.Code)
	}
	if current, err := service.load("learner-one"); err != nil || current.Version != one.Version {
		t.Fatal("failed replacement changed connection")
	}
	if r := learnerHTTP(router, "DELETE", "/ai/provider", "learner-one", "", nil); r.Code != 200 {
		t.Fatalf("disconnect: %d", r.Code)
	}
	r := learnerHTTP(router, "POST", path, "learner-one", `{"agentId":"professor","concept":"new concept"}`,
		map[string]string{"X-Provider-Connection-Version": one.Version})
	if r.Code != 409 || len(calls) != 2 || !strings.Contains(r.Body.String(), "PROVIDER_CHANGED") {
		t.Fatalf("stale request reached provider: %d %s", r.Code, r.Body)
	}
	if r := learnerHTTP(router, "POST", path, "learner-one", req, nil); r.Code != 200 || len(calls) != 2 {
		t.Fatalf("saved response depended on connection: %d %s", r.Code, r.Body)
	}
}

func TestModelDispatchRequiresAuthorizedRequest(t *testing.T) {
	_, err := queuedModelCall(context.Background(), "/professor/v2/explain", nil)
	var failure *providerFailure
	if !errors.As(err, &failure) || failure.code != "SIGN_IN_REQUIRED" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExamProviderFailureKeepsOneSubmission(t *testing.T) {
	if os.Getenv("RUN_REDIS_TESTS") != "1" {
		t.Skip("set RUN_REDIS_TESTS=1 to use local Redis")
	}
	store := localExamStore(t)
	previousStore := secretStore
	InitExamStore(store)
	t.Cleanup(func() { InitExamStore(previousStore) })

	failGrading := true
	gradeCalls := 0
	service := setupJourneyModel(t, func(endpoint string, _ map[string]any) (string, error) {
		switch endpoint {
		case "/generate-exam":
			return `TITLE: Linear equations
INSTRUCTIONS: Explain your reasoning.
QUESTION_START
ID: q_1
TYPE: long_text
PROMPT: Explain how to solve a linear equation.
POINTS: 2
REQUIRED: true
DIFFICULTY: medium
ANSWER_KEY: isolate | equality
RUBRIC: Explain the operation | Apply it to both sides
MODEL_ANSWER: Apply the same operation to both sides to isolate the variable.
QUESTION_END`, nil
		case "/submit-session":
			gradeCalls++
			if failGrading {
				return "", connectionError("PROVIDER_KEY_INVALID", "Replace your provider credential", 422)
			}
			return `{"score":2,"feedback":"You explained why both sides must stay equal."}`, nil
		default:
			return "", errors.New("unexpected model endpoint")
		}
	})
	router := registerHandlers(service)
	r := learnerHTTP(router, "POST", "/exam/generate", "learner-one",
		`{"sessionId":"recovery-session","topic":"Linear equations","questionCount":1}`, nil)
	var exam GenerateExamContractResponse
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &exam) != nil {
		t.Fatalf("exam launch: %d %s", r.Code, r.Body)
	}

	headers := map[string]string{"Idempotency-Key": "recovery-attempt"}
	answer := "Isolate the variable by applying the same operation to both sides of the equality."
	submission := SubmitSessionContractRequest{SessionID: exam.SessionID, ExamID: exam.ExamID, UserID: "learner-one", Answers: map[string]any{"q_1": answer}}
	raw, _ := json.Marshal(submission)
	submit := func(route string) *httptest.ResponseRecorder {
		return learnerHTTP(router, "POST", route, "learner-one", string(raw), headers)
	}
	r = submit("/exam/submit-session")
	if r.Code != 422 || !strings.Contains(r.Body.String(), "PROVIDER_KEY_INVALID") {
		t.Fatalf("first grading result: %d %s", r.Code, r.Body)
	}
	if state, err := examSessionOwner(exam.SessionID); err != nil || state == nil || state.Attempts != 0 {
		t.Fatal("failed grading consumed an attempt")
	}
	state := learnerHTTP(router, "GET", "/exam/result?sessionId=recovery-session", "learner-two", "", nil)
	if state.Code != 404 {
		t.Fatalf("other learner can inspect exam: %d", state.Code)
	}
	connectSynthetic(t, router, "learner-one", "anthropic", "replacement-synthetic-key")
	failGrading = false
	r = submit("/mostlearned/submit-session")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"scorePct":100`) {
		t.Fatalf("grading retry: %d %s", r.Code, r.Body)
	}
	saved := r.Body.String()
	r = submit("/submit-session")
	if r.Code != 200 || r.Body.String() != saved || gradeCalls != 2 {
		t.Fatalf("retry failed to replay: %d %s (calls=%d)", r.Code, r.Body, gradeCalls)
	}
}

type providerRoundTripper func(*http.Request) (*http.Response, error)

func (f providerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestProviderAdaptersApplyEndpointTeachingContract(t *testing.T) {
	previous := externalHTTP
	t.Cleanup(func() { externalHTTP = previous })
	type providerRequest struct {
		Model    string
		System   string
		Messages []Message
	}
	for _, provider := range []string{"openai", "anthropic"} {
		externalHTTP = &http.Client{Transport: providerRoundTripper(func(r *http.Request) (*http.Response, error) {
			var body providerRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				return nil, err
			}
			if body.Model != "synthetic-model" {
				t.Errorf("adapter replaced authorized model: %q", body.Model)
			}
			var system string
			var reply string
			switch provider {
			case "openai":
				if r.URL.Host != "api.openai.com" || r.Header.Get("Authorization") != "Bearer synthetic-token" {
					t.Error("OpenAI credential or destination mismatch")
				}
				system = body.Messages[0].Content
				reply = `{"choices":[{"message":{"content":"result"},"finish_reason":"stop"}]}`
			case "anthropic":
				if r.URL.Host != "api.anthropic.com" || r.Header.Get("x-api-key") != "synthetic-token" {
					t.Error("Anthropic credential or destination mismatch")
				}
				system = body.System
				reply = `{"content":[{"type":"text","text":"result"}],"stop_reason":"end_turn"}`
			}
			for _, field := range []string{teachingNeed, "Job:", "Strategy:", "Form:", "Intended experience:", "Evidence of progress:"} {
				if !strings.Contains(system, field) {
					t.Errorf("%s missing teaching field %q", provider, field)
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
		})}
		result, err := callProviderAPI(context.Background(), provider, "synthetic-model", "synthetic-token", "/professor/v2/explain", map[string]any{
			"messages": []Message{{Role: "user", Content: "Why can I subtract from both sides?"}},
		})
		if err != nil || result != "result" {
			t.Fatalf("%s adapter: %q %v", provider, result, err)
		}
	}
}

func TestCourseCreationProviderOutputBudget(t *testing.T) {
	previous := externalHTTP
	t.Cleanup(func() { externalHTTP = previous })
	for _, test := range []struct {
		provider string
		budget   string
		complete string
		cutOff   string
	}{
		{"openai", "max_completion_tokens", `{"choices":[{"message":{"content":"complete outline"},"finish_reason":"stop"}]}`, `{"choices":[{"message":{"content":"partial outline"},"finish_reason":"length"}]}`},
		{"anthropic", "max_tokens", `{"content":[{"type":"text","text":"complete outline"}],"stop_reason":"end_turn"}`, `{"content":[{"type":"text","text":"partial outline"}],"stop_reason":"max_tokens"}`},
	} {
		t.Run(test.provider, func(t *testing.T) {
			reply := test.complete
			externalHTTP = &http.Client{Transport: providerRoundTripper(func(r *http.Request) (*http.Response, error) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					return nil, err
				}
				if got := string(body[test.budget]); got != "6400" {
					t.Errorf("course output budget = %s, want 6400", got)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})}
			payload := map[string]any{"messages": []Message{{Role: "user", Content: "Teach me algebra"}}}
			outline, err := callProviderAPI(context.Background(), test.provider, "synthetic-model", "synthetic-token", courseCreationGenerateEndpoint, payload)
			if err != nil || outline != "complete outline" {
				t.Fatalf("complete response = %q, %v", outline, err)
			}
			reply = test.cutOff
			outline, err = callProviderAPI(context.Background(), test.provider, "synthetic-model", "synthetic-token", courseCreationGenerateEndpoint, payload)
			var failure *providerFailure
			if outline != "" || !errors.As(err, &failure) || failure.status != http.StatusBadGateway ||
				failure.code != "PROVIDER_INVALID_OUTPUT" || !strings.Contains(failure.message, "ask for fewer units") {
				t.Fatalf("truncated response = %q, %v", outline, err)
			}
		})
	}
}

func TestExplainPracticeRecordsTheFirstIndependentAnswer(t *testing.T) {
	if os.Getenv("RUN_REDIS_TESTS") != "1" {
		t.Skip("set RUN_REDIS_TESTS=1 to use local Redis")
	}
	previousStore := secretStore
	InitExamStore(localExamStore(t))
	t.Cleanup(func() { InitExamStore(previousStore) })

	calls := 0
	service := setupJourneyModel(t, func(endpoint string, _ map[string]any) (string, error) {
		calls++
		switch endpoint {
		case "/professor/v2/explain":
			return `{"explanation":"Subtract the same number from both sides."}`, nil
		case "/professor/v2/practice-questions":
			return `{"questions":[{"question":"What is x in x+7=11?","type":"multiple-choice","options":["3","4"],"correctAnswer":"4","explanation":"Subtract 7 from both sides."}]}`, nil
		default:
			return "", errors.New("an effect should not call a provider")
		}
	})
	router := registerHandlers(service)
	req := func(path, body string) *httptest.ResponseRecorder {
		return journeyRequest(router, "POST", path, body)
	}
	explain := req("/professor/v2/explain", `{"agentId":"professor","concept":"linear equations"}`)
	practice := req("/professor/v2/practice-questions", `{"agentId":"professor","topic":"linear equations","questionCount":1,"questionType":"multiple-choice"}`)
	if explain.Code != 200 || practice.Code != 200 {
		t.Fatalf("pilot response: %d %d", explain.Code, practice.Code)
	}
	option := 1
	rating := 5
	observation := learnerEffect{
		Receipt:         explain.Header().Get("X-Learning-Receipt"),
		FollowUpReceipt: practice.Header().Get("X-Learning-Receipt"),
		Clarity:         &rating, SelectedOption: &option,
	}
	effect := func() *httptest.ResponseRecorder {
		raw, _ := json.Marshal(observation)
		return req("/learning/effects", string(raw))
	}
	r := effect()
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"correct":true`) {
		t.Fatalf("first check = %d %s", r.Code, r.Body)
	}
	option = 0
	r = effect()
	if r.Code != 409 || calls != 2 {
		t.Fatalf("resubmission = %d calls=%d", r.Code, calls)
	}
}
