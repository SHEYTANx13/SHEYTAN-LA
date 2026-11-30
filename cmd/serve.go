package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/api"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/brand"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/proc"
)

// Serve starts the HTTP server and (optionally) opens the browser.
func Serve(cfg *config.Config, args []string) int {
	openBrowserEnabled := true

	// Parse simple flags.
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--port":
			if i+1 < len(args) {
				var p int

				if _, err := fmt.Sscanf(args[i+1], "%d", &p); err == nil && p > 0 {
					cfg.Port = p
				}

				i++
			}

		case "--host":
			if i+1 < len(args) {
				if args[i+1] != "" {
					cfg.Host = args[i+1]
				}

				i++
			}

		case "--no-browser":
			openBrowserEnabled = false
		}
	}

	srv, err := api.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "init server:", err)
		return 1
	}

	// Any failure after api.New owns a live runtime stack, so make sure the
	// stack is released before returning.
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

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)

	url := fmt.Sprintf("http://%s/", addr)
	switch cfg.Host {
	case "0.0.0.0", "127.0.0.1", "localhost":
		url = fmt.Sprintf("http://localhost:%d/", cfg.Port)
	}

	fmt.Printf("%s — %s\n", config.AppName, brand.Stage)
	fmt.Printf("  server: %s\n", url)
	fmt.Printf("  models: %s\n", cfg.ModelsDir)
	fmt.Printf("  sessions: %s\n", cfg.SessionsDir)
	fmt.Printf("  data:    %s\n", cfg.DataDir)
	fmt.Println()
	fmt.Println("HTTP API mode: the JSON REST + WebSocket + MCP API serves at the URL above")
	fmt.Println("(the product UI is the desktop application; this mode is for tooling).")
	// v1.12.0: the API surface story is printed, never the secret.
	if strings.TrimSpace(cfg.APIToken) != "" {
		fmt.Println("API token: REQUIRED — every /api, /ws and /mcp request must present it")
		fmt.Println("(Authorization: Bearer <token> or X-SHEYTAN-API-Key; never expose this surface publicly without a token).")
	} else {
		fmt.Println("API token: not set — keep this surface on the loopback (set apiToken or SHEYTAN_API_TOKEN to require authentication).")
	}
	if cfg.MCPAllowRunPrompt {
		fmt.Println("MCP run_prompt: ALLOWED by configuration (the owner opted in).")
	}
	fmt.Println("Ctrl-C to stop.")
	fmt.Println()

	if openBrowserEnabled {
		go openBrowser(url)
	}

	httpServer := &http.Server{
		Addr: addr,
		// v1.12.0: when an API token is configured, EVERY request
		// on this surface is authenticated (constant-time). The
		// desktop localipc endpoint is never wrapped — its
		// identity contract is the per-user pipe/socket.
		Handler:           api.TokenGuard(srv.Handler(), cfg.APIToken),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	shutdownCtx, stopSignal := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stopSignal()

	shutdownDone := make(chan struct{})

	go func() {
		defer close(shutdownDone)

		<-shutdownCtx.Done()

		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := httpServer.Shutdown(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "shutdown:", err)

			// Force-close the listening socket if graceful shutdown could
			// not complete within the deadline.
			_ = httpServer.Close()
		}
	}()

	setupComplete = true

	err = httpServer.ListenAndServe()

	// A normal shutdown is reported by net/http as ErrServerClosed.
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		<-shutdownDone
		srv.Close()
		return 0
	}

	// Unexpected server failure: close the server immediately rather than
	// waiting for an external signal that may never arrive.
	fmt.Fprintln(os.Stderr, "server:", err)

	_ = httpServer.Close()
	srv.Close()

	// Stop the signal context so the shutdown goroutine can exit even though
	// no OS signal caused this shutdown.
	stopSignal()
	<-shutdownDone

	return 1
}

func openBrowser(url string) {
	// Hidden-console launch via internal/proc.
	switch runtime.GOOS {
	case "darwin":
		_ = proc.Command("open", url).Start()

	case "windows":
		_ = proc.Command(
			"rundll32",
			"url.dll,FileProtocolHandler",
			url,
		).Start()

	default:
		_ = proc.Command("xdg-open", url).Start()
	}
}
