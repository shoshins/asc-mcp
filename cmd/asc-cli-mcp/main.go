package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shoshins/asc-cli-mcp/internal/asc"
	"github.com/shoshins/asc-cli-mcp/internal/server"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	runner, err := asc.New(asc.Config{
		Executable:     os.Getenv("ASC_CLI_PATH"),
		KeyID:          os.Getenv("ASC_KEY_ID"),
		IssuerID:       os.Getenv("ASC_ISSUER_ID"),
		PrivateKeyPath: os.Getenv("ASC_PRIVATE_KEY_PATH"),
	})
	if err != nil {
		log.Fatal(err)
	}
	s, err := server.New(ctx, runner)
	if err != nil {
		log.Fatal(err)
	}
	if err := s.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
