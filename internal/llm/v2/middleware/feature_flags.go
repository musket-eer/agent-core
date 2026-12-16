package middleware

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
)

// FeatureFlags manages V2 feature rollout
type FeatureFlags struct {
	mu                  sync.RWMutex
	useV2Endpoints      bool
	v2RolloutPercentage float64
	enabledAgents       map[string]bool
	userOverrides       map[string]bool // userId -> useV2
}

var globalFlags *FeatureFlags
var once sync.Once

// InitFeatureFlags initializes the global feature flags
func InitFeatureFlags() *FeatureFlags {
	once.Do(func() {
		globalFlags = &FeatureFlags{
			useV2Endpoints:      false,
			v2RolloutPercentage: 0.0,
			enabledAgents:       make(map[string]bool),
			userOverrides:       make(map[string]bool),
		}
		log.Println("[FeatureFlags] Initialized with V2 disabled")
	})
	return globalFlags
}

// GetFeatureFlags returns the global feature flags instance
func GetFeatureFlags() *FeatureFlags {
	if globalFlags == nil {
		return InitFeatureFlags()
	}
	return globalFlags
}

// SetV2Enabled enables or disables V2 endpoints globally
func (ff *FeatureFlags) SetV2Enabled(enabled bool) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	ff.useV2Endpoints = enabled
	log.Printf("[FeatureFlags] V2 endpoints enabled: %v", enabled)
}

// SetV2RolloutPercentage sets the percentage of users to use V2
func (ff *FeatureFlags) SetV2RolloutPercentage(percentage float64) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	if math.IsNaN(percentage) {
		return
	}
	if percentage < 0 {
		percentage = 0
	}
	if percentage > 100 {
		percentage = 100
	}
	ff.v2RolloutPercentage = percentage
	log.Printf("[FeatureFlags] V2 rollout percentage: %.1f%%", percentage)
}

// EnableAgentV2 enables V2 for a specific agent
func (ff *FeatureFlags) EnableAgentV2(agentId string) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	ff.enabledAgents[agentId] = true
	log.Printf("[FeatureFlags] Enabled V2 for agent: %s", agentId)
}

// DisableAgentV2 disables V2 for a specific agent
func (ff *FeatureFlags) DisableAgentV2(agentId string) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	ff.enabledAgents[agentId] = false
	log.Printf("[FeatureFlags] Disabled V2 for agent: %s", agentId)
}

// SetEnabledAgents replaces the V2 agent allowlist.
func (ff *FeatureFlags) SetEnabledAgents(agentIds []string) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	ff.enabledAgents = make(map[string]bool, len(agentIds))
	for _, agentId := range agentIds {
		agentId = strings.TrimSpace(agentId)
		if agentId != "" {
			ff.enabledAgents[agentId] = true
		}
	}
	log.Printf("[FeatureFlags] V2 agent allowlist set: %v", agentIds)
}

// SetUserOverride forces a specific user to use V2 or V1
func (ff *FeatureFlags) SetUserOverride(userId string, useV2 bool) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	ff.userOverrides[userId] = useV2
	log.Printf("[FeatureFlags] User override for %s: V2=%v", userId, useV2)
}

// RemoveUserOverride removes a user override
func (ff *FeatureFlags) RemoveUserOverride(userId string) {
	ff.mu.Lock()
	defer ff.mu.Unlock()
	delete(ff.userOverrides, userId)
	log.Printf("[FeatureFlags] Removed user override for %s", userId)
}

// ShouldUseV2 determines if a request should use V2 endpoints
func (ff *FeatureFlags) ShouldUseV2(userId string, agentId string) bool {
	ff.mu.RLock()
	defer ff.mu.RUnlock()

	// Check user override first
	if override, exists := ff.userOverrides[userId]; exists {
		log.Printf("[FeatureFlags] User override for %s: V2=%v", userId, override)
		return override
	}

	// If V2 is globally disabled, return false
	if !ff.useV2Endpoints {
		return false
	}

	// A non-empty agent list is an allowlist, matching the frontend. An empty
	// agent ID cannot opt into an agent-specific rollout.
	if len(ff.enabledAgents) > 0 {
		if agentId == "" {
			return false
		}
		if agentEnabled, exists := ff.enabledAgents[agentId]; !exists || !agentEnabled {
			log.Printf("[FeatureFlags] Agent %s not enabled for V2", agentId)
			return false
		}
	}

	// Use rollout percentage for gradual rollout
	if ff.v2RolloutPercentage < 100 {
		userHash := hashUserId(userId)
		shouldUse := userHash < ff.v2RolloutPercentage
		return shouldUse
	}

	// Full rollout
	return true
}

// hashUserId returns the same 0-99 bucket as the frontend's hashUserId:
// a 32-bit signed hash multiplied by 31 for each character, then reduced
// modulo 100. Both sides must select the same learners during a rollout.
func hashUserId(userId string) float64 {
	var hash int32
	for _, char := range userId {
		hash = hash*31 + int32(char)
	}
	value := int64(hash)
	if value < 0 {
		value = -value
	}
	return float64(value % 100)
}

// GetStats returns current feature flag statistics
func (ff *FeatureFlags) GetStats() map[string]interface{} {
	ff.mu.RLock()
	defer ff.mu.RUnlock()

	enabledAgentsList := []string{}
	for agent, enabled := range ff.enabledAgents {
		if enabled {
			enabledAgentsList = append(enabledAgentsList, agent)
		}
	}
	sort.Strings(enabledAgentsList)

	return map[string]interface{}{
		"v2Enabled":          ff.useV2Endpoints,
		"rolloutPercentage":  ff.v2RolloutPercentage,
		"enabledAgents":      enabledAgentsList,
		"userOverridesCount": len(ff.userOverrides),
	}
}

// QuickRollout provides preset rollout configurations
func (ff *FeatureFlags) QuickRollout(stage string) {
	ff.mu.Lock()
	defer ff.mu.Unlock()

	switch stage {
	case "testing":
		ff.useV2Endpoints = true
		ff.v2RolloutPercentage = 1.0
		log.Println("[FeatureFlags] Quick rollout: TESTING (1%)")
	case "pilot":
		ff.useV2Endpoints = true
		ff.v2RolloutPercentage = 10.0
		log.Println("[FeatureFlags] Quick rollout: PILOT (10%)")
	case "beta":
		ff.useV2Endpoints = true
		ff.v2RolloutPercentage = 50.0
		log.Println("[FeatureFlags] Quick rollout: BETA (50%)")
	case "full":
		ff.useV2Endpoints = true
		ff.v2RolloutPercentage = 100.0
		log.Println("[FeatureFlags] Quick rollout: FULL (100%)")
	case "off":
		ff.useV2Endpoints = false
		ff.v2RolloutPercentage = 0.0
		log.Println("[FeatureFlags] Quick rollout: OFF")
	default:
		log.Printf("[FeatureFlags] Unknown rollout stage: %s", stage)
	}
}

// SimulateRollout simulates rollout for testing
func (ff *FeatureFlags) SimulateRollout(numUsers int) map[string]int {
	if numUsers < 0 {
		numUsers = 0
	}
	if numUsers > 100000 {
		numUsers = 100000
	}
	ff.mu.RLock()
	percentage := ff.v2RolloutPercentage
	ff.mu.RUnlock()

	v1Count := 0
	v2Count := 0

	for i := 0; i < numUsers; i++ {
		userId := generateTestUserId(i)
		if ff.ShouldUseV2(userId, "test") {
			v2Count++
		} else {
			v1Count++
		}
	}

	v2Percentage := 0
	if numUsers > 0 {
		v2Percentage = int((float64(v2Count) / float64(numUsers)) * 100)
	}
	return map[string]int{
		"v1Users":          v1Count,
		"v2Users":          v2Count,
		"totalUsers":       numUsers,
		"v2Percentage":     v2Percentage,
		"targetPercentage": int(percentage),
	}
}

// generateTestUserId generates a test user ID
func generateTestUserId(index int) string {
	return fmt.Sprintf("test-user-%d", index)
}
