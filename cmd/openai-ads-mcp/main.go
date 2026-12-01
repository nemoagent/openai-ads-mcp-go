package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"openai-ads-mcp-go/internal/ads"
	"openai-ads-mcp-go/internal/httpserver"
)

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--version" {
			fmt.Println(ads.Version)
			return
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "openai-ads-mcp failed to start: %v\n", err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg := ads.ConfigFromEnv()
	if httpMode(os.Args[1:]) {
		return httpserver.Run(ctx, cfg)
	}
	return ads.NewServer(cfg).MCP().Run(ctx, &mcp.StdioTransport{})
}

func httpMode(args []string) bool {
	for _, arg := range args {
		if arg == "--http" || arg == "http" || arg == "--transport=http" {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("OPENAI_ADS_MCP_TRANSPORT")), "http")
}
