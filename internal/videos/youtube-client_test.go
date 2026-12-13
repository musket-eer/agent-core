package videos

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNewYouTubeClientAppliesDefaults(t *testing.T) {
	client := NewYouTubeClient(" key ", " ")
	if client.APIKey != "key" {
		t.Fatalf("APIKey = %q", client.APIKey)
	}
	if client.BaseURL != "https://www.googleapis.com/youtube/v3" {
		t.Fatalf("BaseURL = %q", client.BaseURL)
	}
	if client.HTTPClient.Timeout != 15*time.Second {
		t.Fatalf("timeout = %v", client.HTTPClient.Timeout)
	}
}

func TestBuildSearchURLIncludesRequiredParameters(t *testing.T) {
	client := NewYouTubeClient("key", "https://example.test/youtube/v3/")
	raw, err := client.BuildSearchURL("linear algebra", 3)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "example.test" || parsed.Path != "/youtube/v3/search" {
		t.Fatalf("unexpected URL: %s", raw)
	}
	query := parsed.Query()
	for key, want := range map[string]string{
		"q": "linear algebra", "maxResults": "3", "key": "key", "type": "video",
	} {
		if got := query.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestSearchVideosRequiresAPIKey(t *testing.T) {
	client := NewYouTubeClient("", "")
	_, err := client.SearchVideos("linear algebra", 3)
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("error = %v", err)
	}
}

func TestBuildSearchURLRejectsEmptyQuery(t *testing.T) {
	client := NewYouTubeClient("key", "")
	if _, err := client.BuildSearchURL("   ", 3); err == nil {
		t.Fatal("expected an empty query error")
	}
}
