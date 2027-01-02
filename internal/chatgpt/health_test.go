package chatgpt

import (
	"bytes"
	"crypto/x509"
	"database/sql"
	"github.com/lib/pq"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func checkHealth(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	Health(db)(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != want || w.Body.Len() != 0 {
		t.Fatalf("health %d, want %d with empty body", w.Code, want)
	}
}
func TestDeploymentHealth(t *testing.T) {
	checkHealth(t, nil, 204)
	for _, scheme := range []string{"postgres", "postgresql"} {
		tools, db, err := Open(scheme+"://mostlearned_mcp.project:test%40secret@127.0.0.1:1/postgres?sslmode=verify-full", client)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if len(tools) != 25 {
			t.Fatalf("linked tools %d", len(tools))
		}
		checkHealth(t, db, 503)
	}
}
func TestBridgeHealth(t *testing.T) {
	db := fixture(t)
	checkHealth(t, db, 503)
	for _, q := range []string{"set local role mostlearned_mcp", "reset role; revoke execute on function mcp_bridge.invoke(uuid,text,text,jsonb) from mostlearned_mcp; set local role mostlearned_mcp"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(q, "revoke") {
			checkHealth(t, db, 503)
		} else {
			checkHealth(t, db, 204)
		}
	}
}
func TestDiagnosticRedaction(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	reportFailure("list_courses", &pq.Error{Code: "28P01", Message: "private-password", Detail: "private-id"})
	if strings.Contains(buf.String(), "private") || !strings.Contains(buf.String(), "authentication") {
		t.Fatal("unexpected log fields")
	}
	if category(x509.UnknownAuthorityError{}) != "certificate" {
		t.Fatal("missing CA diagnostic")
	}
}

func TestActionFailureDoesNotMislabelDatabaseErrors(t *testing.T) {
	for code, expected := range map[pq.ErrorCode]string{
		"42883": "schema update", "42P01": "schema update", "42501": "denied access", "53300": "busy",
	} {
		got := actionFailure(&pq.Error{Code: code, Message: "private detail"}).Error()
		if !strings.Contains(got, expected) || strings.Contains(got, "private") {
			t.Fatalf("incorrect diagnostic for %s", code)
		}
	}
}
