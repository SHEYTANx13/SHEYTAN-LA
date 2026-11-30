package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/brand"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/startup"
)

// RunWithDefaultFn dispatches to the right subcommand. If no command is
// given, runs `defaultFn()`.
//
// v1.11.1 (run #41415240891, Failure A): `version` / `-v` / `--version`
// dispatch BEFORE any boot work — config load, path migrations, runtime
// directory creation and the file log sinks are all side effects, and the
// CI version probe (`"$bin" version`) runs the STAGED executable beside
// which the packaging tree is zipped, so a probe that touches the
// filesystem ships runtime state (data/app.log, llm.jsonl, tools.jsonl)
// inside the release ZIP. The version path is now genuinely read-only:
// constants and runtime facts only, zero config/dirs/logs. Output, exit
// code and branding are byte-identical to the old dispatch branch.
// Pinned by TestVersionDispatchIsReadOnly.
//
// v1.7.4 boot order: the runtime-data migrations run BEFORE the canonical
// log sinks open. Under v1.7.3 the sinks (app.log/tools.jsonl/llm.jsonl —
// O_APPEND handles held for the whole process lifetime) were opened
// first, so copyVerified's final rename onto an open sink file failed on
// Windows ("Access is denied") and the legacy-root migration never
// completed. A bootstrap logger (stderr + bounded memory buffer, no files
// opened) records every migration decision meanwhile; its lines are
// replayed into app.log right after the session banner.
func RunWithDefaultFn(defaultFn func() int) int {
	// v1.11.1: the read-only early path answers and exits before
	// ANY filesystem access — including config.DefaultPath(), which
	// resolves (but does not create) the data root.
	if code, handled := earlyVersionDispatch(os.Args[1:]); handled {
		return code
	}

	// v1.11.1 (run 43008361835 §F2): the startup recorder's cold/warm
	// classification is computed BEFORE config.Load can create anything:
	// warm = the canonical config file already existed at process entry
	// (a returning user); cold = a pristine data root (first launch or
	// a fresh smoke copy). Only the boolean is stored — never the path.
	su := startup.Default()
	if _, statErr := os.Stat(configPath()); statErr == nil {
		su.SetWarm(true)
	} else {
		su.SetWarm(false)
	}
	su.StartPhase(startup.PhaseConfigLoad)
	cfg, err := config.Load(configPath())
	su.EndPhase(startup.PhaseConfigLoad, err)
	su.SetVersion(config.AppVersion)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config load:", err)
		return 1
	}

	// v1.7.4: bootstrap logger FIRST — stderr plus a bounded memory
	// buffer, and NO file created or opened (the migrations below may
	// need to create or rename the very sink files a canonical logger
	// would hold open for the process lifetime).
	boot := logging.NewBootstrap()
	logging.SetDefault(boot)
	logging.SetVersion(config.AppVersion)

	// v1.3.0: one place reports every path normalization the loader had
	// to perform (rejected "%TOKEN%" values, canonical-root fallbacks),
	// so a path problem found during Load is reported through PathNotes
	// instead of vanishing into the pre-logger void. Emitted through the
	// bootstrap logger; replayed into app.log once the sinks exist.
	for _, note := range config.TakePathNotes(cfg) {
		logging.Default().Warn("paths", "%s", note)
	}

	// v1.6.1: every parser-invalid sampling value the loader safely
	// repaired (the P0 repeatPenalty=0 class) is reported once, with the
	// field, the violated rule and the reset value.
	for _, note := range config.TakeSamplingNotes(cfg) {
		logging.Default().Warn("config", "sampling value repaired by the loader: %s", note)
	}

	// v1.3.6 (spec §23/§24): fold a pre-<AppRoot>\data portable layout
	// (application data created DIRECTLY under the executable's
	// directory) into the canonical install-local data root BEFORE any
	// other migration touches derived trees. Rename-first, verified,
	// never runs when an explicit data-root override is set.
	appRootReport, appRootErr := config.MigrateAppRootDirectData(cfg)
	if appRootErr != nil {
		logging.Default().Error("paths", "app-root data migration incomplete (will retry on next start): %v", appRootErr)
	}
	for _, line := range config.LogMigrationNotes(nil, appRootReport) {
		logging.Default().Info("paths", "%s", line)
	}

	if appRootReport != nil && appRootReport.ReloadConfig {
		if reloaded, rerr := config.Load(configPath()); rerr == nil {
			cfg = reloaded
			logging.Default().Info("paths", "configuration folded from the application root into the install-local data root and re-loaded")
		} else {
			logging.Default().Warn("paths", "folded configuration could not be re-loaded: %v (defaults remain active)", rerr)
		}
	}

	// v1.3.0: fold v1.2.9 malformed runtime trees
	// (<root>\%LOCALAPPDATA%\SHEYTAN-LA, doubled SHEYTAN-LA nesting)
	// into the canonical root — models/sessions first, verified, then the
	// source tree removed. Restart-safe: an interrupted pass is retried
	// on the next boot.
	report, migrateErr := config.MigrateMalformedRoots(cfg)
	if migrateErr != nil {
		logging.Default().Error("paths", "runtime root migration incomplete (will retry on next start): %v", migrateErr)
	}
	for _, line := range config.LogMigrationNotes(nil, report) {
		logging.Default().Info("paths", "%s", line)
	}

	// A config.json recovered from a malformed tree: re-Load so the
	// recovered settings (model, sessions, research) actually drive this
	// run — with the same normalization guarantees.
	if report != nil && report.ReloadConfig {
		if reloaded, rerr := config.Load(configPath()); rerr == nil {
			cfg = reloaded
			for _, note := range config.TakePathNotes(cfg) {
				logging.Default().Warn("paths", "%s", note)
			}
			logging.Default().Info("paths", "configuration recovered from a malformed runtime root and re-loaded")
		} else {
			logging.Default().Warn("paths", "recovered configuration could not be re-loaded: %v (defaults remain active)", rerr)
		}
	}

	// v1.3.6 (spec §18): fold the 1.3.5-era AppData data root
	// (%LOCALAPPDATA%\SHEYTAN-LA — written by the old installer's
	// SHEYTAN_DATA_DIR env var) into the canonical <AppRoot>\data
	// root. Hash-verified, restart-safe, engine bundle as a unit,
	// legacy root removed only after full verification. Runs ONLY
	// when no explicit data-root override is set.
	su.StartPhase(startup.PhaseDataMigrations)
	appDataReport, appDataErr := config.MigrateLegacyAppDataRoot(cfg)
	if appDataErr != nil {
		logging.Default().Error("paths", "legacy AppData migration incomplete (will retry on next start): %v", appDataErr)
	}
	for _, line := range config.LogMigrationNotes(nil, appDataReport) {
		logging.Default().Info("paths", "%s", line)
	}
	su.EndPhase(startup.PhaseDataMigrations, appDataErr)

	if err := cfg.EnsureDirs(); err != nil {
		logging.Default().Error("boot", "ensure dirs: %v", err)
	}

	// v1.7.4: migrations are done — only NOW open the canonical sinks
	// (app.log, tools.jsonl, llm.jsonl, crashes/), with the FINAL config
	// so a recovered/reloaded configuration drives the logs dir.
	// v1.11.1: a canonical dir that cannot be opened falls back to the
	// documented per-user location — the failure is recorded first and
	// the fallback is never presented as the canonical sink. When even
	// the fallback fails, the bootstrap logger (stderr + bounded memory)
	// stays installed as the last-resort sink.
	su.StartPhase(startup.PhaseLoggingInit)
	mgr, err := logging.NewWithFallback(cfg.LogsDir())
	if err != nil {
		// Keep the bootstrap logger installed: diagnostics stay on
		// stderr instead of vanishing into a no-op manager.
		logging.Default().Error("boot", "log catcher: %v", err)
		su.EndPhase(startup.PhaseLoggingInit, err)
	} else {
		su.EndPhase(startup.PhaseLoggingInit, nil)
		logging.SetDefault(mgr)
		defer mgr.Close()
	}

	// v1.2.2: one unambiguous session separator BEFORE anything else -
	// app.log persists across versions/boots, so historical startup
	// entries (e.g. v0.8.0) previously mixed indistinguishably with the
	// current run. Everything above a banner is verifiably historical.
	logging.Default().SessionBanner(brand.FullName, brand.Stage)

	// v1.11.1 (observability repair): ONE explicit startup record naming
	// the RESOLVED log directory and the active sink names, emitted after
	// successful logger initialization (below the banner: current run).
	// A fallback is announced as a fallback, never silently swapped in.
	if err == nil && mgr != nil {
		if h := mgr.Health(); h.FallbackReason != "" {
			logging.Default().Warn("logging", "log sink fallback active: %s", h.FallbackReason)
		}
		logging.Default().Info("logging", "log directory: %s (sinks: app.log, tools.jsonl, llm.jsonl, crashes/)", mgr.Dir())
	}

	// v1.7.4: bootstrap replay — the pre-canonical lines (path notes,
	// sampling repairs, migration decisions) land in app.log right
	// AFTER the session banner: the banner still separates this run's
	// entries from history, the replayed boot context reads naturally
	// before the "boot ... starting" line below, and the original
	// message order is preserved. If the canonical manager could not be
	// opened, the replay is skipped and the lines remain on stderr via
	// the bootstrap logger — nothing is lost silently.
	boot.ReplayInto(mgr)

	logging.Default().Info(
		"boot",
		"%s %s starting (%s/%s, provider=%s)",
		brand.FullName,
		brand.Stage,
		runtime.GOOS,
		runtime.GOARCH,
		cfg.ProviderKind(),
	)

	// Crash catcher: any panic in a command becomes a crash-*.log file
	// instead of a silent exit.
	exitCode := 0
	func() {
		defer func() {
			if r := recover(); r != nil {
				buf := make([]byte, 16384)
				n := runtime.Stack(buf, false)
				path := logging.Default().Crash(r, buf[:n])
				fmt.Fprintf(
					os.Stderr,
					"panic: %v\n(crash report: %s)\n",
					r,
					path,
				)
				exitCode = 1
			}
		}()
		exitCode = dispatch(cfg, defaultFn)
	}()

	logging.Default().Info("boot", "exit code %d", exitCode)
	return exitCode
}

func dispatch(cfg *config.Config, defaultFn func() int) int {
	args := os.Args[1:]

	if len(args) == 0 {
		if defaultFn != nil {
			code := defaultFn()
			if code != 0 {
				// v1.10.14 (run #36 class): ONE ERROR-level summary
				// line for a non-zero exit from the default desktop
				// path. The exit-code line below stays INFO for every
				// path; the named step ERROR lines inside desktop.Run
				// carry the reason. Visibility only — the code is
				// returned unchanged.
				logging.Default().Error("boot", "default desktop path exited with code %d (see the named step ERROR above)", code)
			}
			return code
		}
		return Sysinfo(cfg)
	}

	// v1.11.1: `version` / `-v` / `--version` never reach dispatch —
	// the read-only early path in RunWithDefaultFn answers them before
	// config loading (run #41415240891 Failure A). The case is
	// intentionally absent here so a future boot-order change cannot
	// silently reintroduce side effects on the version path.

	switch args[0] {
	case "ask", "a":
		return Ask(cfg, args[1:])

	case "serve", "s", "web", "ui":
		return Serve(cfg, args[1:])

	// v1.12.0: the MCP stdio server — the transport desktop MCP hosts
	// and online agents use to combine local and online agent work.
	case "mcp", "mcp-serve":
		return MCPServe(cfg)

	case "gui", "desktop":
		if defaultFn != nil {
			return defaultFn()
		}
		return 0

	case "doctor":
		return Doctor(cfg)

	case "install":
		return Install(cfg)

	case "sysinfo":
		return Sysinfo(cfg)

	case "setup":
		return Setup(cfg)

	case "stress":
		return Stress(cfg)

	case "logs":
		return Logs(cfg, args[1:])

	case "update":
		return Update(cfg, args[1:])

	case "diagnostics":
		return Diagnostics(cfg, args[1:])

	case "license":
		return License(cfg)

	case "context", "ai-context":
		return AICtx(cfg, args[1:])

	case "help", "-h", "--help":
		printHelp()
		return 0

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", args[0])
		printHelp()
		return 2
	}
}

// earlyVersionDispatch answers version queries with ZERO filesystem
// side effects and reports whether it handled the invocation. It must be
// called before config.Load / migrations / EnsureDirs / logging.New — the
// exact run #41415240891 Failure A contract (the Linux ZIP verifier
// rejected the archive for data/ residue created by the old
// config-first boot order answering `version`).
func earlyVersionDispatch(args []string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}

	switch args[0] {
	case "version", "-v", "--version":
		printVersionInfo()
		return 0, true
	case "build-info":
		printBuildInfo()
		return 0, true
	default:
		return 0, false
	}
}

// printVersionInfo is the ONE version printer — the user-facing product
// identity is the ALPHA stage (master work order §12.1); the numeric
// build identifier stays in CI plumbing (cmd/printversion, BUILD-INFO).
func printVersionInfo() {
	fmt.Printf("%s — %s\n", config.AppName, brand.Stage)
	fmt.Printf("  %s\n", brand.Notice())
	fmt.Printf("  go: %s\n", goVersion())
	fmt.Printf("  os: %s/%s\n", osName(), osArch())
}

// buildInfo is the machine-readable build-identity contract (run
// 44205355718 repair, master work order §0.2 root cause C): the Linux
// compiled-version gate used to grep the HUMAN `version` banner for a
// numeric semver, which broke the moment the product identity became
// ALPHA. The fields are separate concerns and CI asserts them
// independently:
//   - product_stage — the PUBLIC identity (internal/brand.Stage);
//   - build_id      — the INTERNAL numeric build identifier
//     (internal/config.AppVersion), for reproducibility/package
//     metadata only; it must never resurface as user-facing branding.
//
// The struct fixes the JSON field order so the contract is byte-stable
// across runs; encoding/json emits fields in declaration order.
type buildInfo struct {
	App          string `json:"app"`
	ProductStage string `json:"product_stage"`
	BuildID      string `json:"build_id"`
	Go           string `json:"go"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
}

// printBuildInfo emits the machine-readable build identity as ONE line
// of compact JSON on stdout with ZERO filesystem side effects — the
// same read-only early-dispatch contract as `version` (run #41415240891
// Failure A). The probe must stay read-only and leave its working
// directory empty.
func printBuildInfo() {
	info := buildInfo{
		App:          config.AppName,
		ProductStage: brand.Stage,
		BuildID:      config.AppVersion,
		Go:           goVersion(),
		OS:           osName(),
		Arch:         osArch(),
	}
	encoded, err := json.Marshal(info)
	if err != nil {
		// The struct carries only string fields; encoding cannot fail.
		// Fail closed rather than print a partial identity.
		fmt.Fprintf(os.Stderr, "build-info: %v\n", err)
		os.Exit(2)
	}
	fmt.Println(string(encoded))
}

func configPath() string {
	// Portable mode: config.json lives next to the executable, inside the
	// SHEYTAN-Local-Agent folder (SHEYTAN_DATA_DIR can still override).
	return config.DefaultPath()
}

func printHelp() {
	fmt.Println(
		brand.Trademark + " " + config.AppName + " — " + brand.Stage,
	)
	fmt.Println(brand.Notice())
	fmt.Println()

	fmt.Println("Usage: sheytan-local-agent <command> [options]")
	fmt.Println()

	fmt.Println("Commands:")
	fmt.Println("  (no args)    Launch the native Windows desktop GUI (default, Windows-only)")
	fmt.Println("  ask          Headless agent turn:  ask \"do anything\"")
	fmt.Println("  serve        Start the HTTP server only (no GUI)")
	fmt.Println("  setup        Run the first-run setup wizard (CLI)")
	fmt.Println("  install      Ensure all components are installed and check for updates")
	fmt.Println("  doctor       Run a full health check")
	fmt.Println("  sysinfo      Print system capabilities + recommended knobs")
	fmt.Println("  logs         Show recent logs + aggregated tool/LLM stats")
	fmt.Println("  update       Check for a llama.cpp engine update (scheduled: daily/weekly/monthly/off)")
	fmt.Println("  diagnostics  Export a diagnostics zip (logs, stats, sysinfo, config)")
	fmt.Println("  license      Print the SHEYTAN™ trademark + license")
	fmt.Println("  context      Show / regenerate the AI instruction file (AI-CONTEXT.md)")
	fmt.Println("  stress       Run the stress test suite")
	fmt.Println("  version      Print version info")
	fmt.Println("  build-info   Print machine-readable build identity (JSON)")
	fmt.Println("  help         Show this help")

	fmt.Println()
	fmt.Println("Options:")
	fmt.Println("  --port N            Override HTTP port (default 8765)")
	fmt.Println("  --host ADDR         Override bind host (default 127.0.0.1)")
	fmt.Println("  --no-update-check   Skip the per-launch component diff")
	fmt.Println("  --base-url URL      Override llama.cpp base URL")

	fmt.Println()
	fmt.Println("Environment:")
	fmt.Println("  SHEYTAN_PROVIDER=local|remote        LLM backend selector")
	fmt.Println("  SHEYTAN_REMOTE_BASE_URL=...          OpenAI-compatible endpoint")
	fmt.Println("  SHEYTAN_REMOTE_API_KEY=...           API key for the endpoint")
	fmt.Println("  SHEYTAN_REMOTE_MODEL=...             Model name on the endpoint")
	fmt.Println("  SHEYTAN_BROWSER_PATH=...             Chrome/Edge executable override")
}

func goVersion() string {
	return runtime.Version()
}

func osName() string {
	return runtime.GOOS
}

func osArch() string {
	return runtime.GOARCH
}
