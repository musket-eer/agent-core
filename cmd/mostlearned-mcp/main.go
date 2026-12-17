package main

import (
	"context"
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
	authenticate, err := llm.NewLearnerAuthenticator(os.Getenv("LEARNER_JWT_ISSUER"), os.Getenv("LEARNER_JWT_JWKS"))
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
	mux.Handle(mcp.Path, mcp.NewHandler(authenticate, tools, strings.Split(os.Getenv("MCP_ALLOWED_ORIGINS"), ",")...))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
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
