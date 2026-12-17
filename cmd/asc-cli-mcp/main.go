package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
	"github.com/shoshins/asc-cli-mcp/internal/remote"
	"github.com/shoshins/asc-cli-mcp/internal/server"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == asc.ReportWorkerArgument {
		if err := asc.RunReportWorker(); err != nil {
			log.Fatal("report worker failed")
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Printf("asc-cli-mcp %s (App Store Connect CLI %s)\n", server.Version, asc.Version)
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	timeout := asc.DefaultExecutionTimeout
	if value := os.Getenv("ASC_MCP_EXECUTION_TIMEOUT"); value != "" {
		var err error
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 || timeout > asc.MaxExecutionTimeout {
			log.Fatal("ASC_MCP_EXECUTION_TIMEOUT must be a positive duration of at most 30m")
		}
	}
	runner, err := asc.New(asc.Config{
		Executable:     cliPath(),
		KeyID:          os.Getenv("ASC_KEY_ID"),
		IssuerID:       os.Getenv("ASC_ISSUER_ID"),
		PrivateKeyPath: os.Getenv("ASC_PRIVATE_KEY_PATH"),
		ArtifactDir:    os.Getenv("ASC_ARTIFACT_DIR"),
		Timeout:        timeout,
	})
	if err != nil {
		log.Fatal(err)
	}
	switch os.Getenv("MCP_TRANSPORT") {
	case "", "stdio":
		runStdio(ctx, runner)
	case "http":
		runHTTP(ctx, runner, timeout)
	default:
		log.Fatal("MCP_TRANSPORT must be stdio or http")
	}
}

func runStdio(ctx context.Context, runner *asc.Runner) {
	s, err := server.New(ctx, runner)
	if err != nil {
		log.Fatal(err)
	}
	if err := s.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func runHTTP(ctx context.Context, runner *asc.Runner, timeout time.Duration) {
	s, err := remote.New(ctx, remote.Config{
		PublicURL:        os.Getenv("MCP_PUBLIC_URL"),
		Issuer:           os.Getenv("MCP_AUTH_ISSUER"),
		JWKSURL:          os.Getenv("MCP_AUTH_JWKS_URL"),
		Subject:          os.Getenv("MCP_AUTH_SUBJECT"),
		ClientID:         os.Getenv("MCP_AUTH_CLIENT_ID"),
		ListenAddr:       os.Getenv("MCP_LISTEN_ADDR"),
		ExecutionTimeout: timeout,
	}, runner)
	if err != nil {
		log.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.Shutdown(shutdown); err != nil {
			_ = s.Close()
		}
	}()
	log.Print("Starting authenticated MCP HTTP listener")
	if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("HTTP listener failed")
	}
	if ctx.Err() == nil {
		return
	}
	<-done
}

// cliPath returns ASC_CLI_PATH, or the asc executable bundled next to this
// binary in release archives. The runner still verifies its pinned digest.
func cliPath() string {
	if path := os.Getenv("ASC_CLI_PATH"); path != "" {
		return path
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	return filepath.Join(filepath.Dir(self), "asc")
}
