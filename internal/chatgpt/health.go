package chatgpt

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/lib/pq"
)

var errTooLarge = errors.New("response too large")
var errBridge = errors.New("database role or permissions")

// Never log raw driver errors. They can contain credentials or learner data.
func category(err error) string {
	var pg *pq.Error
	var ca x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var cert x509.CertificateInvalidError
	var network net.Error
	switch {
	case errors.Is(err, errTooLarge):
		return "size"
	case errors.Is(err, errBridge):
		return "permissions"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &ca), errors.As(err, &hostname), errors.As(err, &cert):
		return "certificate"
	case errors.As(err, &pg):
		switch pg.Code.Class() {
		case "28":
			return "authentication"
		case "42":
			if pg.Code == "42501" {
				return "permissions"
			}
			return "schema"
		case "53":
			return "capacity"
		}
	case errors.As(err, &network):
		return "network"
	}
	return "database"
}

func actionFailure(err error) error {
	switch category(err) {
	case "schema":
		return errors.New("This tool needs a database schema update. Ask the MostLearned administrator to check migrations.")
	case "permissions", "authentication":
		return errors.New("The learning database denied access to this tool. Contact MostLearned support.")
	case "network", "certificate", "timeout":
		return errors.New("MostLearned could not reach the learning database. Retry or contact support.")
	case "capacity":
		return errors.New("The learning database is busy. Retry shortly.")
	default:
		return errors.New("The learning database could not complete this action. Contact MostLearned support.")
	}
}

func reportFailure(action string, err error) {
	var pg *pq.Error
	if errors.As(err, &pg) {
		slog.Error("mcp_database_failure", "operation", action, "category", category(err), "sqlstate", string(pg.Code))
		return
	}
	slog.Error("mcp_database_failure", "operation", action, "category", category(err))
}

// Health checks the same connection pool as tool calls without querying learner rows.
func Health(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if db != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			var ok bool
			err := db.QueryRowContext(ctx, `select current_user='mostlearned_mcp'
     and has_schema_privilege('mcp_bridge','USAGE')
     and has_function_privilege('mcp_bridge.invoke(uuid,text,text,jsonb)','EXECUTE')`).Scan(&ok)
			if err != nil || !ok {
				if err == nil {
					err = errBridge
				}
				reportFailure("health", err)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
