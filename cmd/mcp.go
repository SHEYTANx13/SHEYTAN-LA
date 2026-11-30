package cmd

// mcp.go — the MCP stdio server entry (`mcp-serve`). This is the local
// transport ONLINE MCP hosts and desktop MCP clients use: the process is
// spawned with the pipe protocol on stdin/stdout, one JSON-RPC message
// per line, exactly the transport the internal/mcp CLIENT speaks. The
// tool surface is the ONE core mux (internal/api) — read-only by
// default, run_prompt only when the owner's configuration allows it.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/api"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/brand"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/mcpserver"
)

// MCPServe runs the MCP stdio server until stdin closes or the process
// is signalled. Exit codes: 0 on a clean shutdown, 1 on startup failure.
func MCPServe(cfg *config.Config) int {
	srv, err := api.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "init server:", err)
		return 1
	}
	setupComplete := false
	defer func() {
		if !setupComplete {
			srv.Close()
		}
	}()
	if err := srv.EnsureSetup(); err != nil {
		fmt.Fprintln(os.Stderr, "setup:", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(os.Stderr, "%s MCP server (protocol %s) on stdio; tool surface: read-only", config.AppName, mcpserver.ProtocolVersion)
	if cfg.MCPAllowRunPrompt {
		fmt.Fprint(os.Stderr, " + run_prompt (owner-allowed)")
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Ctrl-C to stop.")

	core := srv.Handler()
	local := mcpserver.NewLocal(config.AppName, brand.DisplayVersion,
		func() http.Handler { return core },
		func() bool { return cfg.MCPAllowRunPrompt },
	)

	setupComplete = true
	err = local.ServeStdio(ctx, os.Stdin, os.Stdout)
	srv.Close()

	if err != nil && err != context.Canceled {
		fmt.Fprintln(os.Stderr, "mcp:", err)
		return 1
	}
	return 0
}
