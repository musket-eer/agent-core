package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"agent-core/internal/agentschool"
	"agent-core/internal/chatgpt"
	"agent-core/internal/llm"
	"agent-core/internal/mcp"
	"agent-core/internal/mcprecords"

	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	issuer, jwks := os.Getenv("LEARNER_JWT_ISSUER"), os.Getenv("LEARNER_JWT_JWKS")
	authenticate, err := llm.NewLearnerAuthenticator(issuer, jwks)
	if err != nil {
		return fmt.Errorf("configure learner authentication: %w", err)
	}
	tools, err := mcprecords.Tools(mcprecords.Config{
		SupabaseURL:     os.Getenv("MCP_SUPABASE_URL"),
		SupabaseAnonKey: os.Getenv("MCP_SUPABASE_ANON_KEY"),
		AgentCoreURL:    os.Getenv("MCP_AGENT_CORE_URL"),
	})
	if err != nil {
		return fmt.Errorf("configure learning data tools: %w", err)
	}

	host := os.Getenv("MCP_BIND_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	port := os.Getenv("MCP_PORT")
	if port == "" {
		port = "8090"
	}
	if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
		return errors.New("MCP_PORT must be a port number from 1 to 65535")
	}

	mux := http.NewServeMux()
	origins := strings.Split(os.Getenv("MCP_ALLOWED_ORIGINS"), ",")
	if agentschool.Enabled() {
		mux.Handle(agentschool.MCPPath, agentschool.MCP(origins...))
	}
	mux.Handle(mcp.Path, mcp.NewHandler(authenticate, tools, origins...))
	resource, clientID := os.Getenv("MCP_OAUTH_RESOURCE"), os.Getenv("MCP_OAUTH_CLIENT_ID")
	var database *sql.DB
	if os.Getenv("MCP_DATABASE_URL") != "" && clientID == "" {
		return errors.New("MCP_DATABASE_URL requires MCP_OAUTH_CLIENT_ID")
	}
	if resource != "" || clientID != "" {
		// Discovery can precede registration. A nil verifier rejects every bearer.
		var verify mcp.Authenticator
		if clientID == "" {
			log.Print("MCP OAuth discovery only: set MCP_OAUTH_CLIENT_ID to enable sign-in")
		} else {
			verify, err = llm.NewMCPOAuthAuthenticator(issuer, jwks, resource, clientID)
			if err != nil {
				return fmt.Errorf("configure MCP OAuth authentication: %w", err)
			}
		}
		linked, db, err := chatgpt.Open(os.Getenv("MCP_DATABASE_URL"), clientID)
		if err != nil {
			return err
		}
		if db != nil {
			database = db
			defer db.Close()
		}
		if !agentschool.Enabled() {
			linked = chatgpt.HumanOnly(linked)
		}
		oauth, err := mcp.NewOAuthHandler(verify, resource, issuer, linked, origins...)
		if err != nil {
			return fmt.Errorf("configure MCP OAuth discovery: %w", err)
		}
		mux.Handle(mcp.OAuthPath, oauth)
		mux.Handle(mcp.OAuthMetadataPath, oauth)
	}
	mux.Handle("GET /healthz", chatgpt.Health(database))
	server := &http.Server{
		Addr:              net.JoinHostPort(host, port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		stopped <- server.Shutdown(shutdownCtx)
	}()

	log.Printf("MostLearned MCP listens on %s%s", server.Addr, mcp.Path)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return <-stopped
	}
	return err
}
