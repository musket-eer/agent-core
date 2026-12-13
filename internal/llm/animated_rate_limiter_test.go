package llm

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAnimatedRateLimiterBoundsEntries(t *testing.T) {
	limiter := newAnimatedRateLimiter(2, time.Minute)
	for i := 0; i < animatedLimiterMaxEntries+100; i++ {
		limiter.allow(fmt.Sprintf("learner-%d", i))
	}
	if len(limiter.limiters) > animatedLimiterMaxEntries {
		t.Fatalf("limiter map grew to %d entries", len(limiter.limiters))
	}
	if len(limiter.lastSeen) > animatedLimiterMaxEntries {
		t.Fatalf("lastSeen map grew to %d entries", len(limiter.lastSeen))
	}
}

func TestRateLimitKeyPrefersLearner(t *testing.T) {
	req := httptest.NewRequest("POST", "/lessons/animated-slide-content", nil)
	learner := &learnerRequest{userID: "learner-one"}
	req = req.WithContext(context.WithValue(req.Context(), learnerRequestKey{}, learner))

	if got := rateLimitKey(req); got != "learner:learner-one" {
		t.Fatalf("rateLimitKey = %q", got)
	}
}
