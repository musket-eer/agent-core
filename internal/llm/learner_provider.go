package llm

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"agent-core/internal/cache"

	"github.com/google/uuid"
)

type providerConnection struct {
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	Version    string    `json:"version"`
	VerifiedAt time.Time `json:"verifiedAt"`
	Secret     []byte    `json:"secret"`
}

type providerStore interface {
	Retrieve(string) ([]byte, error)
	Store(string, []byte) error
	Replace(string, string, []byte) (bool, error)
}

type providerService struct {
	authenticate func(context.Context, string) (string, error)
	store        providerStore
	seal         cipher.AEAD
	models       map[string]string
	invoke       func(context.Context, string, string, string, string, map[string]any) (string, error)
}

type learnerRequestKey struct{}

type learnerRequest struct {
	service     *providerService
	userID      string
	operationID string
	version     string
	pinned      bool
	failure     *providerFailure
}

type providerFailure struct {
	code    string
	message string
	status  int
}

func (e *providerFailure) Error() string { return e.code }

func connectionError(code, message string, status int) *providerFailure {
	return &providerFailure{code: code, message: message, status: status}
}

func requestLearner(ctx context.Context) *learnerRequest {
	learner, _ := ctx.Value(learnerRequestKey{}).(*learnerRequest)
	return learner
}

func learnerCacheKey(ctx context.Context, key string) string {
	if learner := requestLearner(ctx); learner != nil {
		return "learner:v1:" + cache.HashPayload(learner.userID) + ":" + key
	}
	return key
}

var externalHTTP = &http.Client{
	Timeout:       90 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func newProviderService() *providerService {
	supabaseURL := strings.TrimRight(os.Getenv("SUPABASE_URL"), "/")
	publicKey := os.Getenv("SUPABASE_ANON_KEY")
	service := &providerService{
		models: map[string]string{
			"openai":    strings.TrimSpace(os.Getenv("LEARNER_OPENAI_MODEL")),
			"anthropic": strings.TrimSpace(os.Getenv("LEARNER_ANTHROPIC_MODEL")),
		},
		invoke: invokeLearnerProvider,
	}
	if url, token := os.Getenv("PROVIDER_REDIS_REST_URL"), os.Getenv("PROVIDER_REDIS_REST_TOKEN"); url != "" && token != "" {
		service.store = redisProviderStore{cache.NewUpstashClient(url, token)}
	}
	key, err := base64.StdEncoding.DecodeString(os.Getenv("PROVIDER_ENCRYPTION_KEY"))
	if err == nil && len(key) == 32 {
		block, _ := aes.NewCipher(key)
		service.seal, _ = cipher.NewGCM(block)
	}
	service.authenticate = func(ctx context.Context, bearer string) (string, error) {
		if supabaseURL == "" || publicKey == "" {
			return "", connectionError("AUTH_UNAVAILABLE", "Sign-in verification is unavailable", http.StatusServiceUnavailable)
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, supabaseURL+"/auth/v1/user", nil)
		if err != nil {
			return "", connectionError("AUTH_UNAVAILABLE", "Sign-in verification is unavailable", 503)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("apikey", publicKey)
		res, err := externalHTTP.Do(req)
		if err != nil {
			return "", connectionError("AUTH_UNAVAILABLE", "Sign-in verification is unavailable", 503)
		}
		defer res.Body.Close()
		if res.StatusCode >= 500 || res.StatusCode == 429 {
			return "", connectionError("AUTH_UNAVAILABLE", "Sign-in verification is unavailable", 503)
		}
		if res.StatusCode != http.StatusOK {
			return "", connectionError("SIGN_IN_REQUIRED", "Sign in again", 401)
		}
		var user struct {
			ID string `json:"id"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&user) != nil {
			return "", connectionError("AUTH_UNAVAILABLE", "Sign-in verification is unavailable", 503)
		}
		id, err := uuid.Parse(user.ID)
		if err != nil {
			return "", connectionError("SIGN_IN_REQUIRED", "Sign in again", 401)
		}
		return id.String(), nil
	}
	return service
}

func (s *providerService) load(user string) (providerConnection, error) {
	var conn providerConnection
	unavailable := connectionError("PROVIDER_UNAVAILABLE", "Provider connection storage is unavailable", 503)
	if s.store == nil || s.seal == nil {
		return conn, unavailable
	}
	raw, err := s.store.Retrieve(providerKey(user))
	if err != nil {
		return conn, unavailable
	}
	if raw != nil && (json.Unmarshal(raw, &conn) != nil || conn.Version == "" || (conn.Provider != "" && len(conn.Secret) < s.seal.NonceSize())) {
		return providerConnection{}, unavailable
	}
	return conn, nil
}

func providerKey(user string) string { return "provider:connection:" + cache.HashPayload(user) }

func (s *providerService) providerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	learner := requestLearner(r.Context())
	switch r.Method {
	case http.MethodGet:
		conn, err := s.load(learner.userID)
		if err != nil {
			writeProviderFailure(w, err)
			return
		}
		writeProviderStatus(w, conn)
	case http.MethodDelete:
		// Keep a revision after disconnect so an older verification cannot reconnect it.
		tombstone, _ := json.Marshal(providerConnection{Version: uuid.NewString()})
		if s.store == nil || s.seal == nil || s.store.Store(providerKey(learner.userID), tombstone) != nil {
			writeProviderFailure(w, connectionError("PROVIDER_UNAVAILABLE", "Could not disconnect provider", 503))
			return
		}
		writeProviderStatus(w, providerConnection{})
	case http.MethodPut:
		var input struct {
			Provider string `json:"provider"`
			APIKey   string `json:"apiKey"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || len(strings.Fields(input.APIKey)) != 1 || strings.TrimSpace(input.APIKey) != input.APIKey {
			writeProviderFailure(w, connectionError("INVALID_REQUEST", "A provider and credential are required", 400))
			return
		}
		model := s.models[input.Provider]
		if model == "" {
			writeProviderFailure(w, connectionError("PROVIDER_UNSUPPORTED", "This provider connection is unavailable", 422))
			return
		}
		prior, err := s.load(learner.userID)
		if err != nil {
			writeProviderFailure(w, err)
			return
		}
		// Verify the configured generation capability before replacing any connection.
		if _, err := s.invoke(r.Context(), input.Provider, model, input.APIKey, "connection-verification", map[string]any{
			"messages": []Message{{Role: "user", Content: "Reply with OK."}}, "max_tokens": 32,
		}); err != nil {
			writeProviderFailure(w, err)
			return
		}
		conn := providerConnection{Provider: input.Provider, Model: model, Version: uuid.NewString(), VerifiedAt: time.Now().UTC()}
		nonce := make([]byte, s.seal.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			writeProviderFailure(w, err)
			return
		}
		conn.Secret = s.seal.Seal(nonce, nonce, []byte(input.APIKey), connectionAAD(learner.userID, conn))
		raw, _ := json.Marshal(conn)
		updated, err := s.store.Replace(providerKey(learner.userID), prior.Version, raw)
		if err != nil {
			writeProviderFailure(w, connectionError("PROVIDER_UNAVAILABLE", "Could not save connection", 503))
			return
		}
		if !updated {
			writeProviderFailure(w, connectionError("PROVIDER_CHANGED", "Provider connection changed while verifying. Retry", 409))
			return
		}
		writeProviderStatus(w, conn)
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE, OPTIONS")
		writeProviderFailure(w, connectionError("INVALID_REQUEST", "Method not allowed", 405))
	}
}

func connectionAAD(user string, conn providerConnection) []byte {
	return []byte(strings.Join([]string{user, conn.Provider, conn.Model, conn.Version}, "\x00"))
}

func writeProviderStatus(w http.ResponseWriter, conn providerConnection) {
	status := map[string]any{"status": "disconnected"}
	if conn.Provider != "" {
		status = map[string]any{"status": "connected", "provider": conn.Provider, "model": conn.Model, "verifiedAt": conn.VerifiedAt, "connectionVersion": conn.Version}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

func writeProviderFailure(w http.ResponseWriter, err error) {
	var failure *providerFailure
	if !errors.As(err, &failure) {
		failure = connectionError("PROVIDER_UNAVAILABLE", "Provider request failed. Retry", 503)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false, "message": failure.message,
		"error": failure.message, "code": failure.code,
	})
}

type learnerResponse struct {
	http.ResponseWriter
	learner     *learnerRequest
	endpoint    string
	practice    *practiceEvidence
	wroteHeader bool
	status      int
	replaced    bool
}

func (w *learnerResponse) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = status
	if status >= 200 && status < 300 && w.endpoint != "" {
		if receipt := w.learner.learningReceipt(w.endpoint, w.practice); receipt != "" {
			w.Header().Set("X-Learning-Receipt", receipt)
		}
	}
	if status >= 400 && w.learner.failure != nil {
		w.replaced = true
		w.status = w.learner.failure.status
		writeProviderFailure(w.ResponseWriter, w.learner.failure)
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *learnerResponse) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.replaced {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

func (s *providerService) requireLearner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := strings.Fields(r.Header.Get("Authorization"))
		if len(header) != 2 || !strings.EqualFold(header[0], "Bearer") {
			writeProviderFailure(w, connectionError("SIGN_IN_REQUIRED", "Sign in again", 401))
			return
		}
		user, err := s.authenticate(r.Context(), header[1])
		if err != nil || user == "" {
			if err == nil {
				err = connectionError("SIGN_IN_REQUIRED", "Sign in again", 401)
			}
			writeProviderFailure(w, err)
			return
		}
		if r.URL.Path != "/ai/provider" {
			if err := authorizeRequestUser(w, r, user); err != nil {
				writeProviderFailure(w, err)
				return
			}
		}
		operationID := uuid.NewString()
		if supplied, err := uuid.Parse(r.Header.Get("X-Learning-Operation-ID")); err == nil {
			operationID = supplied.String()
		}
		learner := &learnerRequest{service: s, userID: user, operationID: operationID}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Operation-ID", learner.operationID)
		// Pin at request admission when storage is available. Reads and deterministic work also work offline.
		if r.URL.Path != "/ai/provider" && r.Method == http.MethodPost {
			if expected := r.Header.Get("X-Provider-Connection-Version"); expected != "" {
				if version, err := uuid.Parse(expected); err == nil {
					learner.pinned, learner.version = true, version.String()
				} else if expected == "disconnected" {
					learner.pinned = true
				} else {
					writeProviderFailure(w, connectionError("INVALID_REQUEST", "Invalid provider connection version", 400))
					return
				}
			} else if conn, err := s.load(user); err == nil {
				learner.pinned = true
				if conn.Provider != "" {
					learner.version = conn.Version
				}
			}
		}
		var endpoint string
		if canonical := teachingEndpoint(r.URL.Path); r.Method == http.MethodPost {
			if _, ok := teachingContracts[canonical]; ok {
				endpoint = canonical
			}
		}
		writer := &learnerResponse{ResponseWriter: w, learner: learner, endpoint: endpoint}
		start := time.Now()
		next(writer, r.WithContext(context.WithValue(r.Context(), learnerRequestKey{}, learner)))
		if endpoint != "" {
			log.Printf("learning_operation operation=%s endpoint=%s status=%d elapsed_ms=%d", learner.operationID, endpoint, writer.status, time.Since(start).Milliseconds())
		}
	}
}

func authorizeRequestUser(w http.ResponseWriter, r *http.Request, user string) error {
	for _, key := range []string{"userId", "user_id", "userID", "learnerId", "learner_id"} {
		for _, id := range r.URL.Query()[key] {
			if id != "" && id != user {
				return connectionError("FORBIDDEN", "Learner identity does not match the session", 403)
			}
		}
	}
	if r.Body == nil || r.Method != http.MethodPost {
		return nil
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		return connectionError("INVALID_REQUEST", "Could not read request body", 400)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) == nil {
		for name, raw := range fields {
			normalized := strings.ToLower(strings.ReplaceAll(name, "_", ""))
			if normalized != "userid" && normalized != "learnerid" {
				continue
			}
			var id string
			if json.Unmarshal(raw, &id) != nil || (strings.TrimSpace(id) != "" && strings.TrimSpace(id) != user) {
				return connectionError("FORBIDDEN", "Learner identity does not match the session", 403)
			}
		}
	}
	return nil
}

func (l *learnerRequest) dispatch(ctx context.Context, endpoint string, payload map[string]any) (string, error) {
	conn, err := l.service.load(l.userID)
	if err != nil {
		return "", err
	}
	activeVersion := ""
	if conn.Provider != "" {
		activeVersion = conn.Version
	}
	if l.pinned && l.version != activeVersion {
		return "", connectionError("PROVIDER_CHANGED", "Provider connection changed. Retry when ready", 409)
	}
	if activeVersion == "" {
		return "", connectionError("PROVIDER_REQUIRED", "Connect an AI provider", 412)
	}
	if !l.pinned {
		return "", connectionError("PROVIDER_UNAVAILABLE", "Retry to authorize the provider connection", 503)
	}
	if l.service.models[conn.Provider] != conn.Model {
		return "", connectionError("PROVIDER_UNSUPPORTED", "Reconnect with a supported provider and model", 422)
	}
	n := l.service.seal.NonceSize()
	key, err := l.service.seal.Open(nil, conn.Secret[:n], conn.Secret[n:], connectionAAD(l.userID, conn))
	if err != nil {
		return "", connectionError("PROVIDER_UNAVAILABLE", "Could not open provider connection", 503)
	}
	start := time.Now()
	out, err := l.service.invoke(ctx, conn.Provider, conn.Model, string(key), endpoint, payload)
	result := "ok"
	if err != nil {
		result = "error"
	}
	log.Printf("provider_call operation=%s stage=%s provider=%s model=%q elapsed_ms=%d outcome=%s", l.operationID, endpoint, conn.Provider, conn.Model, time.Since(start).Milliseconds(), result)
	return out, err
}

func invokeLearnerProvider(ctx context.Context, provider, model, key, endpoint string, payload map[string]any) (string, error) {
	return callProviderAPI(ctx, provider, model, key, endpoint, payload)
}

func invalidProviderResponse() error {
	return connectionError("PROVIDER_INVALID_OUTPUT", "The provider returned an unusable response. Retry", 502)
}

func providerHTTPError(status int) error {
	switch status {
	case 401, 403:
		return connectionError("PROVIDER_KEY_INVALID", "Replace the provider credential or check its permissions", 422)
	case 402:
		return connectionError("PROVIDER_BILLING", "Check provider billing", 422)
	case 404:
		return connectionError("PROVIDER_UNSUPPORTED", "The configured model is unavailable for this account", 422)
	case 429:
		return connectionError("PROVIDER_RATE_LIMITED", "Check provider limits or retry shortly", 429)
	default:
		return connectionError("PROVIDER_UNAVAILABLE", fmt.Sprintf("Provider request failed (HTTP %d). Retry", status), 502)
	}
}

type redisProviderStore struct{ *cache.UpstashClient }

const replaceConnectionScript = `
local current = redis.call("GET", KEYS[1])
local version = ""
if current then version = cjson.decode(current).version end
if version ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[1], ARGV[2])
return 1
`

func (s redisProviderStore) Replace(key, version string, value []byte) (bool, error) {
	var updated int
	err := s.Eval(replaceConnectionScript, []string{key}, []string{version, string(value)}, &updated)
	return updated == 1, err
}
