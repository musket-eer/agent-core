package llm

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoverPanicsReturnsJSONError(t *testing.T) {
	handler := logRequest("/panic-test", recoverPanics(func(http.ResponseWriter, *http.Request) {
		panic("synthetic handler panic")
	}))
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodGet, "/panic-test", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if !strings.Contains(recorder.Body.String(), "Internal server error") {
		t.Fatalf("unexpected body: %s", recorder.Body)
	}
	if recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", recorder.Header().Get("Content-Type"))
	}
}
