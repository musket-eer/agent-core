package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"agent-core/internal/videos"
)

func TestYouTubeSearchUsesLearnerSessionWithoutAIConnection(t *testing.T) {
	service := syntheticProvider(t)
	service.store = nil
	router := registerHandlers(service)
	previousClient := videos.GlobalClient
	t.Cleanup(func() { videos.GlobalClient = previousClient })
	client := videos.NewYouTubeClient("search-key", "https://youtube.example")
	calls := 0
	client.HTTPClient.Transport = providerRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		query := req.URL.Query()
		if req.URL.Path != "/search" || query.Get("q") != "matrices & vectors" ||
			query.Get("type") != "video" || query.Get("key") != "search-key" ||
			req.Header.Get("Authorization") != "" {
			t.Fatalf("incorrect upstream request: path=%q query=%v", req.URL.Path, query)
		}
		const body = `{"items":[{"id":{"videoId":"dQw4w9WgXcQ"},"snippet":{"title":"Matrices &amp; vectors","channelTitle":"Math lessons","description":"Worked examples."}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	videos.GlobalClient = client

	searchPath := "/videos/youtube/search?q=matrices+%26+vectors"
	for _, tc := range []struct {
		user, path string
		status     int
	}{
		{"", searchPath, http.StatusUnauthorized},
		{"learner-one", "/videos/youtube/search?q=+", http.StatusBadRequest},
		{"learner-one", searchPath, http.StatusOK},
	} {
		response := learnerHTTP(router, http.MethodGet, tc.path, tc.user, "", nil)
		if response.Code != tc.status {
			t.Fatalf("search returned %d, expected %d: %s", response.Code, tc.status, response.Body)
		}
		if tc.status == http.StatusOK {
			var result struct {
				Videos []videos.Video `json:"videos"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.Videos) != 1 {
				t.Fatalf("unexpected response: %s", response.Body)
			}
			video := result.Videos[0]
			if video.Title != "Matrices & vectors" || video.Channel != "Math lessons" ||
				video.WatchURL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" ||
				strings.Contains(response.Body.String(), "search-key") {
				t.Fatalf("incorrect result: %+v", video)
			}
		}
	}
	if calls != 1 {
		t.Fatalf("expected one upstream request, got %d", calls)
	}
}

func TestCourseYouTubeSearchUsesCourseContextAndVerifiedLinks(t *testing.T) {
	modelCalls := 0
	service := setupJourneyModel(t, func(endpoint string, payload map[string]any) (string, error) {
		modelCalls++
		messages := fmt.Sprint(payload["messages"])
		if !strings.Contains(messages, "Apply matrix transformations") {
			t.Error("model did not receive the course objective")
		}
		if endpoint == courseVideoRelevanceEndpoint {
			if !strings.Contains(messages, "Hobby car repair") || !strings.Contains(messages, "JTBD:") {
				t.Error("relevance model did not receive all candidates and the teaching prompt")
			}
			return `{"decisions":[{"videoId":"abcdefghijk","relevant":true,"reason":"Works through matrix transformations."},{"videoId":"zyxwvutsrqp","relevant":false,"reason":"Car repair does not apply the course objective."}]}`, nil
		}
		if endpoint != "/generate-resources" {
			t.Errorf("unexpected model operation: %s", endpoint)
		}
		return "matrix transformations worked examples", nil
	})
	previousClient := videos.GlobalClient
	t.Cleanup(func() { videos.GlobalClient = previousClient })
	client := videos.NewYouTubeClient("search-key", "https://youtube.example")
	client.HTTPClient.Transport = providerRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("q") != "matrix transformations worked examples" {
			t.Errorf("YouTube did not receive the generated search query: %s", req.URL)
		}
		const body = `{"items":[{"id":{"videoId":"abcdefghijk"},"snippet":{"title":"Matrix transformations"}},{"id":{"videoId":"zyxwvutsrqp"},"snippet":{"title":"Hobby car repair"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	videos.GlobalClient = client
	response := journeyRequest(registerHandlers(service), http.MethodPost, "/videos/youtube/search",
		`{"title":"Linear algebra","objectives":["Apply matrix transformations"]}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "https://www.youtube.com/watch?v=abcdefghijk") ||
		!strings.Contains(response.Body.String(), "Works through matrix transformations.") ||
		strings.Contains(response.Body.String(), "zyxwvutsrqp") || modelCalls != 2 {
		t.Fatalf("unexpected response: %d %s, model calls %d", response.Code, response.Body, modelCalls)
	}
}

func TestCourseYouTubeSearchDoesNotReturnUnjudgedFallback(t *testing.T) {
	service := syntheticProvider(t)
	service.store = nil
	previousClient := videos.GlobalClient
	t.Cleanup(func() { videos.GlobalClient = previousClient })
	client := videos.NewYouTubeClient("search-key", "https://youtube.example")
	client.HTTPClient.Transport = providerRoundTripper(func(req *http.Request) (*http.Response, error) {
		if got := req.URL.Query().Get("q"); got != "Linear algebra tutorial" {
			t.Errorf("fallback query = %q", got)
		}
		const body = `{"items":[{"id":{"videoId":"abcdefghijk"},"snippet":{"title":"Introduction to linear algebra"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	videos.GlobalClient = client
	response := learnerHTTP(registerHandlers(service), http.MethodPost, "/videos/youtube/search",
		"learner-one", `{"title":"Linear algebra"}`, nil)
	if response.Code < 400 || strings.Contains(response.Body.String(), "abcdefghijk") {
		t.Fatalf("unexpected fallback response: %d %s", response.Code, response.Body)
	}
}
