package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"agent-core/internal/cache"
	"agent-core/internal/llm"
	"agent-core/internal/llm/v2/middleware"
	"agent-core/internal/videos"

	"github.com/joho/godotenv"
)

func main() {
	// Load .env file
	if err := godotenv.Load(".env"); err != nil {
		log.Println("⚠️ .env file not loaded")
	}

	// Initialize Upstash Redis client from environment variables
	upstashRestUrl := os.Getenv("UPSTASH_REDIS_REST_URL")
	upstashRestToken := os.Getenv("UPSTASH_REDIS_REST_TOKEN")
	var upstashClient *cache.UpstashClient
	if upstashRestUrl != "" && upstashRestToken != "" {
		upstashClient = cache.NewUpstashClient(upstashRestUrl, upstashRestToken)
	}
	cache.InitGlobal(cache.NewCache(upstashClient))

	examURL := os.Getenv("EXAM_REDIS_REST_URL")
	examToken := os.Getenv("EXAM_REDIS_REST_TOKEN")
	if (examURL == "") != (examToken == "") {
		log.Fatal("EXAM_REDIS_REST_URL and EXAM_REDIS_REST_TOKEN must be configured together")
	}
	examClient := upstashClient
	if examURL != "" {
		examClient = cache.NewUpstashClient(examURL, examToken)
	}
	llm.InitExamStore(examClient)

	youtubeAPIKey := os.Getenv("YOUTUBE_API_KEY")
	youtubeBaseURL := os.Getenv("YOUTUBE_URL")

	videos.GlobalClient = videos.NewYouTubeClient(youtubeAPIKey, youtubeBaseURL)

	// ============================================================================
	// Initialize V2 Feature Flags
	// ============================================================================
	log.Println("🚀 Initializing V2 feature flags...")
	featureFlags := middleware.InitFeatureFlags()

	// Read V2 settings from environment
	v2Enabled := os.Getenv("V2_ENABLED") == "true"
	v2RolloutPercentage := 0.0
	if rolloutStr := os.Getenv("V2_ROLLOUT_PERCENTAGE"); rolloutStr != "" {
		if val, err := strconv.ParseFloat(rolloutStr, 64); err == nil {
			v2RolloutPercentage = val
		} else {
			log.Printf("⚠️ Ignoring invalid V2_ROLLOUT_PERCENTAGE=%q: %v", rolloutStr, err)
		}
	}

	// Configure feature flags
	featureFlags.SetV2Enabled(v2Enabled)
	featureFlags.SetV2RolloutPercentage(v2RolloutPercentage)

	// Enable specific agents if configured. Without this, the environment
	// variable was parsed but never applied.
	if rawAgents := os.Getenv("V2_ENABLED_AGENTS"); rawAgents != "" {
		agents := splitCSV(rawAgents)
		for _, agent := range agents {
			featureFlags.EnableAgentV2(agent)
		}
		log.Printf("✅ V2 Feature Flags: enabled=%v, rollout=%.1f%%, agents=%v", v2Enabled, v2RolloutPercentage, agents)
	} else {
		log.Println("✅ V2 Feature Flags initialized (disabled by default)")
	}

	// Start HTTP server. Keep WriteTimeout above the longest generation
	// context (8 minutes) so long lessons are not cut off mid-response.
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	mux := llm.RegisterHandlers()
	addr := ":" + port

	fmt.Printf("🚀 Server running at http://localhost%s\n", addr)
	fmt.Printf("📊 V2 Status: enabled=%v, rollout=%.1f%%\n", v2Enabled, v2RolloutPercentage)

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    1 << 20,
	}
	serverErr := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		log.Fatalf("❌ Server failed: %v", err)
	case <-shutdown.Done():
		log.Println("Shutting down server...")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("❌ Server shutdown failed: %v", err)
		}
	}
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
