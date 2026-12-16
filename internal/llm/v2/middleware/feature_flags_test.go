package middleware

import (
	"reflect"
	"testing"
)

func resetFeatureFlags(t *testing.T) *FeatureFlags {
	t.Helper()
	flags := InitFeatureFlags()
	flags.SetV2Enabled(false)
	flags.SetV2RolloutPercentage(0)
	flags.SetEnabledAgents(nil)
	return flags
}

func TestHashUserIdMatchesFrontendBuckets(t *testing.T) {
	cases := map[string]float64{
		"learner-one":                          50,
		"learner-two":                          44,
		"cae14cf6-8f87-448c-876f-b0b3e041ad1b": 91,
		"test-user":                            22,
		"":                                     0,
		"abc":                                  54,
	}
	for userID, want := range cases {
		if got := hashUserId(userID); got != want {
			t.Errorf("hashUserId(%q) = %v, want %v", userID, got, want)
		}
	}
}

func TestShouldUseV2UsesSameRolloutBucket(t *testing.T) {
	flags := resetFeatureFlags(t)
	flags.SetV2Enabled(true)
	flags.SetV2RolloutPercentage(50)

	if flags.ShouldUseV2("learner-one", "") {
		t.Fatal("learner-one is at the 50%% boundary and must be excluded")
	}
	if !flags.ShouldUseV2("test-user", "") {
		t.Fatal("test-user should be inside a 50%% rollout")
	}
}

func TestShouldUseV2HonorsAgentAllowlist(t *testing.T) {
	flags := resetFeatureFlags(t)
	flags.SetV2Enabled(true)
	flags.SetV2RolloutPercentage(100)
	flags.SetEnabledAgents([]string{"tasks"})

	if !flags.ShouldUseV2("learner-one", "tasks") {
		t.Fatal("enabled agent should use V2")
	}
	if flags.ShouldUseV2("learner-one", "professor") {
		t.Fatal("agent outside the allowlist must not use V2")
	}
	if flags.ShouldUseV2("learner-one", "") {
		t.Fatal("an empty agent ID must not bypass a non-empty allowlist")
	}

	flags.SetEnabledAgents(nil)
	if !flags.ShouldUseV2("learner-one", "") {
		t.Fatal("an empty allowlist should permit all agents")
	}
}

func TestGetStatsSortsEnabledAgents(t *testing.T) {
	flags := resetFeatureFlags(t)
	flags.SetEnabledAgents([]string{"tasks", "reflection"})

	stats := flags.GetStats()
	agents, ok := stats["enabledAgents"].([]string)
	if !ok {
		t.Fatalf("enabledAgents has unexpected type %T", stats["enabledAgents"])
	}
	want := []string{"reflection", "tasks"}
	if !reflect.DeepEqual(agents, want) {
		t.Fatalf("enabledAgents = %v, want %v", agents, want)
	}
}

func TestSimulateRolloutHandlesZeroUsers(t *testing.T) {
	flags := resetFeatureFlags(t)
	flags.SetV2Enabled(true)
	flags.SetV2RolloutPercentage(10)

	got := flags.SimulateRollout(0)
	if got["totalUsers"] != 0 || got["v2Percentage"] != 0 || got["v2Users"] != 0 {
		t.Fatalf("unexpected zero-user simulation: %v", got)
	}
}
