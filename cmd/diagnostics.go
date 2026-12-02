package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	godebug "github.com/SHEYTANx13/SHEYTAN-LA/Go-Debugger"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/sysinfo"
)

// v1.1.4: Diagnostics now lives where its name says (it was buried in
// license.go next to the Logs helper).

// Diagnostics exports the full diagnostics zip (logs + stats + redacted
// config + sysinfo) for bug reports / update analysis.
func Diagnostics(cfg *config.Config, args []string) int {
	m := logging.Default()
	if !m.Enabled() {
		rm, err := logging.New(cfg.LogsDir())
		if err != nil {
			fmt.Fprintln(os.Stderr, "logs:", err)
			return 1
		}
		m = rm
	}
	out := filepath.Join(cfg.DataDir, "diagnostics", "sheytan-diagnostics.zip")
	if len(args) > 0 && args[0] != "" {
		out = args[0]
	}
	// sysinfo snapshot
	extra := map[string]string{}
	if data, err := json.MarshalIndent(sysinfo.Probe(), "", "  "); err == nil {
		tmp := filepath.Join(os.TempDir(), "sheytan-sysinfo.json")
		if os.WriteFile(tmp, data, 0o644) == nil {
			extra["sysinfo.json"] = tmp
		}
	}

	// Go-Debugger self-checks (the debugging-infrastructure update):
	// bounded, fast, failure metadata only — the diagnostics bundle shows
	// the health of the central logging layer itself, where every layer's
	// diagnostics converge.
	if data, err := json.MarshalIndent(godebug.RunChecks(context.Background(), 5*time.Second, godebug.SelfChecks()), "", "  "); err == nil {
		tmp := filepath.Join(os.TempDir(), "sheytan-debugger-checks.json")
		if os.WriteFile(tmp, data, 0o644) == nil {
			extra["debugger-checks.json"] = tmp
		}
	}
	path, err := m.Diagnostics(out, cfg.ConfigPath(), extra)
	if err != nil {
		fmt.Fprintln(os.Stderr, "diagnostics:", err)
		return 1
	}
	fmt.Println("Diagnostics bundle written to:", path)
	fmt.Println("  (logs, stats, crashes, sysinfo, redacted config)")
	return 0
}
