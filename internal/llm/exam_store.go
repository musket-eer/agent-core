package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"agent-core/internal/cache"
	"github.com/google/uuid"
)

var secretStore *cache.UpstashClient

var errExamStoreUnavailable = errors.New("exam store is not configured")

// InitExamStore configures storage for exam artifacts, sessions and results.
func InitExamStore(client *cache.UpstashClient) {
	secretStore = client
}

func retrieveOptionalKey(key string) ([]byte, error) {
	if secretStore == nil {
		return nil, errExamStoreUnavailable
	}
	return secretStore.Retrieve(key)
}

func retrieveRequiredKey(key string) ([]byte, error) {
	raw, err := retrieveOptionalKey(key)
	if err == nil && raw == nil {
		return nil, fmt.Errorf("missing key")
	}
	return raw, err
}

const launchExamScript = `
local view = redis.call("GET", KEYS[1])
local session = redis.call("GET", KEYS[2])
local ttl = tonumber(ARGV[1])
if session then
  local existing = cjson.decode(session)
  if ARGV[8] ~= "" and existing.userId ~= ARGV[8] then return {"exam session unavailable"} end
  if view then return {"ok", view} end
  if existing.examId ~= ARGV[2] then return {"session already has an exam"} end
  if existing.expiresAt and existing.expiresAt > 0 then
    ttl = math.min(ttl, existing.expiresAt - tonumber(ARGV[3]))
  end
  if ttl <= 0 then return {"session expired"} end
else
  redis.call("SET", KEYS[2], ARGV[4], "EX", ttl)
end
redis.call("SET", KEYS[3], ARGV[5], "EX", ARGV[1])
redis.call("SET", KEYS[4], ARGV[6], "EX", ARGV[1])
redis.call("SET", KEYS[1], ARGV[7], "EX", ttl)
return {"ok", ARGV[7]}
`

func writeExamLaunch(w http.ResponseWriter, sessionID, owner string, artifact generatedExamArtifact) {
	now := time.Now().Unix()
	session, _ := json.Marshal(sessionExamMap{
		SessionID: sessionID, ExamID: artifact.ExamID, UserID: owner, AttemptCap: examAttemptCap(),
		CreatedAt: now, ExpiresAt: now + examBundleTTLSeconds,
	})
	bundle, _ := json.Marshal(artifact.GradingBundle)
	meta, _ := json.Marshal(map[string]any{
		"examId": artifact.ExamID, "title": artifact.StudentView.Title, "questions": len(artifact.StudentView.Questions),
	})
	view, _ := json.Marshal(GenerateExamContractResponse{
		SessionID: sessionID, ExamID: artifact.ExamID, StudentView: artifact.StudentView,
	})
	keys := []string{"exam:launch:" + sessionID, "session:exam:" + sessionID,
		"exam:grading:" + artifact.ExamID, "exam:meta:" + artifact.ExamID}
	args := []string{strconv.Itoa(examBundleTTLSeconds), artifact.ExamID, strconv.FormatInt(now, 10),
		string(session), string(bundle), string(meta), string(view), owner}
	response, status, err := examStoreOperation(launchExamScript, keys, args)
	if err != nil {
		writeExamContractError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to persist grading state")
		return
	}
	if status != "ok" {
		writeExamContractError(w, http.StatusConflict, "INVALID_REQUEST", status)
		return
	}
	writeExamContractJSON(w, http.StatusOK, json.RawMessage(response))
}

func examReceiptKey(req SubmitSessionContractRequest, idempotencyKey string) string {
	input, _ := json.Marshal(struct {
		Request SubmitSessionContractRequest
		Key     string
	}{req, idempotencyKey})
	return "exam:receipt:" + cache.HashPayload(string(input))
}

const commitExamScript = `
local receipt = redis.call("GET", KEYS[1])
if receipt then return {"ok", receipt} end

local raw = redis.call("GET", KEYS[2])
if not raw then return {"session not found or expired"} end
local session = cjson.decode(raw)
local now = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])
if session.examId ~= ARGV[1] then return {"sessionId does not match examId"} end
if session.userId and session.userId ~= "" and session.userId ~= ARGV[2] then
  return {"session bound to different user"}
end
if session.expiresAt and session.expiresAt > 0 then
  ttl = math.min(ttl, session.expiresAt - now)
end
if ttl <= 0 then return {"session expired"} end
local cap = session.attemptCap
if not cap or cap <= 0 then cap = tonumber(ARGV[5]) end
if session.attempts >= cap then return {"attempt cap reached"} end
if session.attempts + 1 ~= tonumber(ARGV[9]) then
  return {"retry", tostring(session.attempts + 1)}
end

local rollupRaw = redis.call("GET", KEYS[4])
local rollup = {userId = ARGV[2], attempts = 0, averagePct = 0}
if rollupRaw then rollup = cjson.decode(rollupRaw) end
local pct = tonumber(ARGV[8])
rollup.attempts = rollup.attempts + 1
rollup.averagePct = math.floor(((rollup.averagePct * (rollup.attempts - 1) + pct) / rollup.attempts) * 100 + 0.5) / 100
rollup.lastScorePct = pct
rollup.lastExamId = ARGV[1]
rollup.lastUpdated = now

session.attempts = session.attempts + 1
session.attemptCap = cap
session.userId = ARGV[2]
local event = cjson.decode(ARGV[7])
event.attempt = session.attempts

local sessionJSON = cjson.encode(session)
local rollupJSON = cjson.encode(rollup)
local eventJSON = cjson.encode(event)
redis.call("SET", KEYS[2], sessionJSON, "EX", ttl)
redis.call("SET", KEYS[3], ARGV[6], "EX", ARGV[4])
redis.call("SET", KEYS[4], rollupJSON, "EX", ARGV[4])
redis.call("SET", KEYS[5], ARGV[6], "EX", ARGV[4])
redis.call("SET", KEYS[6], eventJSON, "EX", ARGV[4])
redis.call("SET", KEYS[1], ARGV[6], "EX", ttl)
return {"ok", ARGV[6]}
`

func commitExamSubmission(submission enrichedSubmission, result SubmitSessionContractResponse, receiptKey string) (string, string, error) {
	now := time.Now().Unix()
	payload, err := json.Marshal(result)
	if err != nil {
		return "", "", err
	}
	event, err := json.Marshal(map[string]any{
		"sessionId": submission.SessionID, "examId": submission.ExamID, "userId": submission.UserID,
		"scoreRaw": result.ScoreRaw, "scoreMax": result.ScoreMax, "scorePct": result.ScorePct, "ts": now,
	})
	if err != nil {
		return "", "", err
	}
	keys := []string{
		receiptKey, "session:exam:" + submission.SessionID, "exam:latest_result:" + submission.SessionID,
		"progress:rollup:user:" + submission.UserID, "", "",
	}
	args := []string{
		submission.ExamID, submission.UserID, strconv.FormatInt(now, 10), strconv.Itoa(examBundleTTLSeconds),
		strconv.Itoa(examAttemptCap()), string(payload), string(event), strconv.FormatFloat(result.ScorePct, 'f', 2, 64), "",
	}
	attempt := submission.NextAttempt
	for i := 0; i < 5; i++ {
		keys[4] = fmt.Sprintf("exam:result:%s:%d", submission.SessionID, attempt)
		keys[5] = fmt.Sprintf("exam:score_event:%s:%d", submission.SessionID, attempt)
		args[8] = strconv.Itoa(attempt)
		response, status, err := examStoreOperation(commitExamScript, keys, args)
		if err != nil || status != "retry" {
			return response, status, err
		}
		attempt, err = strconv.Atoi(response)
		if err != nil {
			return "", "", err
		}
	}
	return "", "", fmt.Errorf("exam session changed repeatedly during submission")
}

func examStoreOperation(script string, keys, args []string) (string, string, error) {
	if secretStore == nil {
		return "", "", errExamStoreUnavailable
	}
	var result []string
	if err := secretStore.Eval(script, keys, args, &result); err != nil {
		return "", "", err
	}
	if len(result) == 1 && result[0] != "ok" {
		return "", result[0], nil
	}
	if len(result) != 2 || (result[0] != "ok" && result[0] != "retry") {
		return "", "", fmt.Errorf("unexpected exam store response")
	}
	return result[1], result[0], nil
}

// examSessionOwner reads the binding created at launch or recorded by legacy grading.
func examSessionOwner(sessionID string) (*sessionExamMap, error) {
	raw, err := retrieveOptionalKey("session:exam:" + sessionID)
	if err != nil || raw == nil {
		return nil, err
	}
	var session sessionExamMap
	if err := json.Unmarshal(raw, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

const savePendingExamScript = `
local prior = redis.call("GET", KEYS[1])
if prior then return prior == ARGV[1] and 1 or 0 end
redis.call("SET", KEYS[1], ARGV[1], "EX", ARGV[2])
return 1
`

func savePendingExam(req SubmitSessionContractRequest, idempotencyKey string) (bool, error) {
	if secretStore == nil {
		return false, errExamStoreUnavailable
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	key := examReceiptKey(req, "")
	if idempotencyKey != "" {
		identity, _ := json.Marshal([]string{req.UserID, req.SessionID, req.ExamID, idempotencyKey})
		key = cache.HashPayload(string(identity))
	}
	var saved int
	err = secretStore.Eval(savePendingExamScript, []string{"exam:pending:" + key},
		[]string{string(payload), strconv.Itoa(examBundleTTLSeconds)}, &saved)
	return saved == 1, err
}

const claimExamWorkScript = `
if redis.call("SET", KEYS[1], ARGV[1], "NX", "EX", ARGV[2]) then return 1 end
return 0
`

const releaseExamWorkScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end
return 0
`

// claimExamWork prevents replicas from grading or launching one operation concurrently.
func claimExamWork(identity string) (func(), error) {
	if secretStore == nil {
		return nil, errExamStoreUnavailable
	}
	key := "exam:inflight:" + cache.HashPayload(identity)
	token := uuid.NewString()
	var claimed int
	if err := secretStore.Eval(claimExamWorkScript, []string{key}, []string{token, "600"}, &claimed); err != nil {
		return nil, err
	}
	if claimed != 1 {
		return nil, nil
	}
	return func() {
		var deleted int
		_ = secretStore.Eval(releaseExamWorkScript, []string{key}, []string{token}, &deleted)
	}, nil
}
