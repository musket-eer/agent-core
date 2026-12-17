package llm

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"agent-core/internal/cache"
	"github.com/google/uuid"
)

const effectLifetime = 30 * 24 * time.Hour

type learningReceipt struct {
	InteractionID string            `json:"interactionId"`
	OperationID   string            `json:"operationId"`
	Endpoint      string            `json:"endpoint"`
	IssuedAt      time.Time         `json:"issuedAt"`
	Practice      *practiceEvidence `json:"practice,omitempty"`
}

type learnerEffect struct {
	Receipt         string `json:"receipt"`
	Clarity         *int   `json:"clarity,omitempty"`
	Confidence      *int   `json:"confidence,omitempty"`
	SenseOfControl  *int   `json:"senseOfControl,omitempty"`
	FollowUpReceipt string `json:"followUpReceipt,omitempty"`
	SelectedOption  *int   `json:"selectedOption,omitempty"`
}

func teachingEndpoint(path string) string {
	switch path {
	case "/videos/youtube/search":
		return "/generate-resources"
	case "/exam/generate", "/mostlearned/generate-exam", "/course-exams/launch", "/generate-course-exam":
		return "/generate-exam"
	case "/exam/submit-session", "/mostlearned/submit-session":
		return "/submit-session"
	default:
		return path
	}
}

func (l *learnerRequest) learningReceipt(endpoint string, practice *practiceEvidence) string {
	seal := l.service.seal
	if seal == nil {
		return ""
	}
	nonce := make([]byte, seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ""
	}
	raw, _ := json.Marshal(learningReceipt{InteractionID: uuid.NewString(), OperationID: l.operationID, Endpoint: endpoint, IssuedAt: time.Now().UTC(), Practice: practice})
	token := seal.Seal(nonce, nonce, raw, []byte("learning-effect:"+l.userID))
	return base64.RawURLEncoding.EncodeToString(token)
}

func (l *learnerRequest) readLearningReceipt(token string) (learningReceipt, bool) {
	var receipt learningReceipt
	seal := l.service.seal
	if seal == nil || len(token) > 2048 {
		return receipt, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	n := seal.NonceSize()
	if err != nil || len(raw) < n {
		return receipt, false
	}
	decoded, err := seal.Open(nil, raw[:n], raw[n:], []byte("learning-effect:"+l.userID))
	if err != nil || json.Unmarshal(decoded, &receipt) != nil {
		return receipt, false
	}
	_, err = uuid.Parse(receipt.OperationID)
	_, known := teachingContracts[receipt.Endpoint]
	return receipt, err == nil && known && time.Since(receipt.IssuedAt) < effectLifetime
}

func learningEffectsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		writeProviderFailure(w, connectionError("INVALID_REQUEST", "Method not allowed", 405))
		return
	}
	learner := requestLearner(r.Context())
	var input learnerEffect
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil {
		writeProviderFailure(w, connectionError("INVALID_REQUEST", "Invalid learning feedback", 400))
		return
	}
	receipt, valid := learner.readLearningReceipt(input.Receipt)
	hasRating := false
	for _, rating := range []*int{input.Clarity, input.Confidence, input.SenseOfControl} {
		if rating != nil {
			hasRating = true
			valid = valid && *rating >= 1 && *rating <= 5
		}
	}
	var followUp learningReceipt
	var correct *bool
	if input.FollowUpReceipt != "" {
		var ok bool
		followUp, ok = learner.readLearningReceipt(input.FollowUpReceipt)
		valid = valid && ok && followUp.InteractionID != receipt.InteractionID && !followUp.IssuedAt.Before(receipt.IssuedAt)
	}
	if input.SelectedOption != nil {
		if followUp.Practice == nil || *input.SelectedOption < 0 || *input.SelectedOption >= followUp.Practice.Options {
			valid = false
		} else {
			answerCorrect := *input.SelectedOption == followUp.Practice.CorrectIndex
			correct = &answerCorrect
		}
	}
	if !valid || (!hasRating && followUp.OperationID == "") {
		writeProviderFailure(w, connectionError("INVALID_REQUEST", "A valid learning receipt and feedback or follow-up are required", 400))
		return
	}
	receipt.Practice = nil
	namespace := "learning:effects:" + cache.HashPayload(learner.userID) + ":" + receipt.InteractionID
	// Ratings and activity links represent different observations and can arrive separately.
	// The linked receipt records activity completion. Exam results and other scored evidence stay in their own stores.
	record := func(kind string, data any) error {
		if secretStore == nil {
			return errExamStoreUnavailable
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		return secretStore.StoreWithTTL(strings.Join([]string{namespace, kind}, ":"), raw, int(effectLifetime.Seconds()))
	}
	if hasRating {
		ratings := input
		ratings.Receipt, ratings.FollowUpReceipt, ratings.SelectedOption = "", "", nil
		if err := record("self-report", struct {
			Source  learningReceipt
			Ratings learnerEffect
		}{receipt, ratings}); err != nil {
			writeProviderFailure(w, connectionError("STORAGE_UNAVAILABLE", "Could not save learning feedback", 503))
			return
		}
	}
	if followUp.OperationID != "" {
		if correct != nil {
			selection, _ := json.Marshal(struct {
				Option  int
				Correct bool
			}{*input.SelectedOption, *correct})
			attemptKey := "learning:practice:" + cache.HashPayload(learner.userID) + ":" + followUp.InteractionID
			var saved int
			if secretStore == nil {
				writeProviderFailure(w, connectionError("STORAGE_UNAVAILABLE", "Could not save practice answer", 503))
				return
			}
			if err := secretStore.Eval(savePendingExamScript, []string{attemptKey},
				[]string{string(selection), "2592000"}, &saved); err != nil {
				writeProviderFailure(w, connectionError("STORAGE_UNAVAILABLE", "Could not save practice answer", 503))
				return
			}
			if saved != 1 {
				writeProviderFailure(w, connectionError("INVALID_REQUEST", "This practice answer was already recorded", 409))
				return
			}
		}
		// Persist only the observation and receipt identifiers. Keep the grading key inside the sealed receipt.
		followUp.Practice = nil
		if err := record("follow-up:"+followUp.InteractionID, struct {
			Source, FollowUp learningReceipt
			Correct          *bool `json:"correct,omitempty"`
		}{receipt, followUp, correct}); err != nil {
			writeProviderFailure(w, connectionError("STORAGE_UNAVAILABLE", "Could not save learning follow-up", 503))
			return
		}
	}
	if correct != nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"correct": *correct})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type practiceEvidence struct {
	Options      int
	CorrectIndex int
}
