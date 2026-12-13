package llm

import (
	"errors"
	"testing"
)

func TestExamStoreUnavailableReturnsErrors(t *testing.T) {
	previous := secretStore
	InitExamStore(nil)
	t.Cleanup(func() { InitExamStore(previous) })

	if _, err := retrieveOptionalKey("session:exam:test"); !errors.Is(err, errExamStoreUnavailable) {
		t.Fatalf("retrieveOptionalKey error = %v", err)
	}
	if _, _, err := examStoreOperation("return {}", nil, nil); !errors.Is(err, errExamStoreUnavailable) {
		t.Fatalf("examStoreOperation error = %v", err)
	}
	if _, err := savePendingExam(SubmitSessionContractRequest{}, ""); !errors.Is(err, errExamStoreUnavailable) {
		t.Fatalf("savePendingExam error = %v", err)
	}
	if _, err := claimExamWork("test"); !errors.Is(err, errExamStoreUnavailable) {
		t.Fatalf("claimExamWork error = %v", err)
	}
}
