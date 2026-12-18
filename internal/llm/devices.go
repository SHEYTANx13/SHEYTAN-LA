// devices.go — v1.2.6 real engine device enumeration + runtime offload
// evidence.
//
// The v1.2.5 GPU posture equated "ggml-vulkan.dll exists" with "GPU
// inference". This file is the fix's measurement side:
//
//   - EnumerateEngineDevices asks the INSTALLED ENGINE what devices it can
//     actually drive (llama.cpp --list-devices), parses the answer, and
//     caches it per engine binary (path + mtime key — no per-launch spawn).
//   - ParseOffloadLine + LlamaServer.ObserveEngineLine capture the runtime
//     log evidence ("offloaded 33/33 layers to GPU") every boot produces —
//     the strongest possible proof that GPU offload is REAL.
package llm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/accelerator"
	"github.com/SHEYTANx13/SHEYTAN-LA/internal/proc"
)

// enumerateTimeout bounds one --list-devices invocation.
const enumerateTimeout = 20 * time.Second

// ErrEngineBinaryMissing is returned (wrapped) by the device probe when
// the managed engine executable is ABSENT at probe time — the expected
// state while the startup maintenance gate is still installing/updating
// the engine artifact (fresh install, engine update in flight), and a
// genuine fault once that gate has released. Callers classify with
// errors.Is and report the distinction truthfully (run #124: the early
// "executable not found" enumeration warning fired during exactly that
// pending window and read like an engine failure).
var ErrEngineBinaryMissing = errors.New("engine binary missing")

// isEngineBinaryMissingError folds the per-OS exec failures that mean
// "the executable is not there" into the typed class. It never claims
// missing for an existing-but-failing binary: exit-status failures keep
// their generic error.
func isEngineBinaryMissingError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return true
	}
	// Belt-and-braces for the Windows CreateProcess failure rendered
	// textually by some exec wrappers (ERROR_FILE_NOT_FOUND).
	return strings.Contains(strings.ToLower(err.Error()), "the system cannot find the file specified")
}

// deviceCache is the per-binary enumeration cache.
type deviceCacheEntry struct {
	key       string
	at        time.Time
	devices   []accelerator.Device
	supported bool
	err       error
}

var (
	deviceMu    sync.Mutex
	deviceCache = map[string]deviceCacheEntry{}
)

// deviceCacheTTL bounds how long one SUCCESSFUL enumeration stays fresh
// (the engine binary is keyed by mtime, so a binary swap invalidates
// immediately).
const deviceCacheTTL = 24 * time.Hour

// deviceFailureTTL bounds how long a FAILED probe may answer for a
// binary that has no fresh successful enumeration (v1.11.0 observability
// rule: a failed capability probe must not poison the cache for the full
// success TTL — a transient loader/driver failure re-probes after the
// bounded failure window, while a measured success keeps its full TTL).
// A var (not a const) so tests can tighten it deterministically.
var deviceFailureTTL = 5 * time.Minute

// timeNow is the clock seam for the cache freshness checks (tests
// advance it deterministically — no sleep-based correctness).
var timeNow = time.Now

func deviceCacheKey(binPath string) string {
	if fi, err := os.Stat(binPath); err == nil {
		return fmt.Sprintf("%s|%d|%d", binPath, fi.Size(), fi.ModTime().Unix())
	}

	return binPath
}

// enumerateEngineDevices is the swappable enumeration authority behind
// the v1.6.2 runtime backend verification (tests inject deterministic
// failures; production always runs the real engine probe).
var enumerateEngineDevices = EnumerateEngineDevices

// probeEngineDevices is the swappable PROBE (exec + parse + error
// folding) behind the cache — v1.11.0: cache-behavior tests swap THIS
// seam so the real cache logic always runs.
var probeEngineDevices = probeEngineDevicesReal

// EnumerateEngineDevices runs the installed engine's own device listing
// (llama.cpp --list-devices). supported=false means this build does not
// implement the flag (older releases) — callers fall back to the documented
// weaker evidence with the reason recorded, never a claim.
func EnumerateEngineDevices(binPath string) (devices []accelerator.Device, supported bool, err error) {
	if binPath == "" {
		return nil, false, fmt.Errorf("no engine binary provisioned")
	}

	key := deviceCacheKey(binPath)

	deviceMu.Lock()

	if entry, ok := deviceCache[key]; ok {
		// Freshness bound: a SUCCESSFUL probe serves for the full TTL; a
		// FAILED probe (or a measured unsupported verdict, which is also
		// re-observed) only for the bounded failure window — a transient
		// failure must re-probe soon instead of poisoning the cache for
		// 24h (the regression the v1.11.0 simplification introduced and
		// this restoration fixes).
		ttl := deviceCacheTTL
		if entry.err != nil || (!entry.supported && entry.devices == nil) {
			ttl = deviceFailureTTL
		}
		if timeNow().Sub(entry.at) < ttl {
			devices, supported, err := entry.devices, entry.supported, entry.err
			deviceMu.Unlock()
			return devices, supported, err
		}
	}

	deviceMu.Unlock()

	// Probe the real world through the swappable authority (exec + parse
	// + error folding — the seam cache tests replace).
	devices, supported, probeErr := probeEngineDevices(binPath)

	deviceMu.Lock()
	deviceCache[key] = deviceCacheEntry{
		key:       key,
		at:        timeNow(),
		devices:   devices,
		supported: supported,
		err:       probeErr,
	}
	deviceMu.Unlock()

	return devices, supported, probeErr
}

// probeEngineDevicesReal runs the engine's --list-devices once and folds
// the outcome: an unknown-argument refusal means this build does not
// implement the flag — a MEASURED "unsupported" verdict, not a failure
// to know. Any OTHER exec failure is a FAILED probe and is returned as
// the verdict so the cache stores the failure (bounded failure TTL),
// never a success-shaped entry for a binary that could not be probed.
func probeEngineDevicesReal(binPath string) (devices []accelerator.Device, supported bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), enumerateTimeout)
	defer cancel()

	cmd := proc.CommandContext(ctx, binPath, "--list-devices")
	proc.Hide(cmd)

	out, execErr := cmd.CombinedOutput()

	devices, supported, parseErr := ParseEngineDeviceOutput(string(out))

	if execErr != nil {
		if isUnknownArgumentError(string(out)) {
			return nil, false, nil
		}
		if isEngineBinaryMissingError(execErr) {
			return nil, false, fmt.Errorf("engine device enumeration: %w: %s: %v", ErrEngineBinaryMissing, binPath, execErr)
		}
		return devices, supported, fmt.Errorf("engine device enumeration: %w (output: %s)", execErr, truncateOut(string(out), 200))
	}

	return devices, supported, parseErr
}

// ParseEngineDeviceOutput parses the --list-devices output. Pure function —
// unit-tested with fixtures on every platform.
//
// Expected shape (llama.cpp):
//
//	Available devices:
//	  Vulkan0: Intel(R) Arc(TM) A770M Graphics (256 MiB)
//	  CUDA0: NVIDIA GeForce RTX 3090 (24576 MiB)
func ParseEngineDeviceOutput(out string) (devices []accelerator.Device, supported bool, err error) {
	text := strings.TrimSpace(out)

	if text == "" {
		return nil, false, fmt.Errorf("empty enumeration output")
	}

	// Unsupported builds reject the flag with an argument error.
	if isUnknownArgumentError(text) {
		return nil, false, nil
	}

	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)

		// Device lines look like "Vulkan0: Name (N MiB)".
		idx := strings.Index(line, ":")
		if idx <= 0 || idx > 32 {
			continue
		}

		backend := strings.TrimSpace(line[:idx])
		if !strings.HasPrefix(backend, "Vulkan") && !strings.HasPrefix(backend, "CUDA") &&
			!strings.HasPrefix(backend, "Metal") && !strings.HasPrefix(backend, "SYCL") &&
			!strings.HasPrefix(backend, "ROC") && !strings.HasPrefix(backend, "OpenCL") {
			continue
		}

		rest := strings.TrimSpace(line[idx+1:])

		name := rest
		totalMB := 0

		if open := strings.LastIndex(rest, "("); open > 0 {
			name = strings.TrimSpace(rest[:open])

			closing := strings.TrimSpace(rest[open+1:])
			closing = strings.TrimSuffix(closing, ")")

			if strings.HasSuffix(closing, " MiB") {
				if mb, convErr := strconv.Atoi(strings.TrimSpace(
					strings.TrimSuffix(closing, " MiB"),
				)); convErr == nil {
					totalMB = mb
				}
			}
		}

		if name == "" {
			continue
		}

		devices = append(devices, accelerator.Device{
			Backend: backend,
			Name:    name,
			TotalMB: totalMB,
			Source:  "engine-enumeration",
		})
	}

	return devices, true, nil
}

// isUnknownArgumentError recognizes the engines' unknown-argument rejections.
func isUnknownArgumentError(out string) bool {
	lower := strings.ToLower(out)

	return strings.Contains(lower, "unknown argument") ||
		strings.Contains(lower, "unrecognized argument") ||
		strings.Contains(lower, "invalid argument: \"--list-devices\"") ||
		strings.Contains(lower, "error: unknown flag")
}

func truncateOut(s string, n int) string {
	s = strings.TrimSpace(s)

	if len(s) > n {
		return s[:n] + "…"
	}

	return s
}

// ParseOffloadLine extracts the runtime offload evidence from ONE engine
// log line. llama.cpp prints e.g.:
//
//	offloaded 33/33 layers to GPU
//	llm_load_tensors: offloaded 33/33 layers to GPU
//	load_tensors: offloaded 33/33 layers to GPU
//
// The function returns the normalized evidence text and whether the line
// carried any.
//
// v1.11.2 evidence-quality rule: an offloaded 0/M count is NOT execution
// proof. When a GPU build is handed --n-gpu-layers but no usable device
// materializes (driver mismatch, rejected --device), llama.cpp still
// prints "offloaded 0/33 layers to GPU" — accepting that line would
// "verify" a CPU execution as GPU. The numerator must be > 0.
//
// Modern-build vocabulary (b13408-class, the 2026-12-18 Vulkan false
// rollback): newer llama.cpp builds name the DEVICE rather than the
// generic "GPU" token — "offloaded 25/25 layers to Vulkan0" — and report
// the fitted plan ("llama_params_fit_impl: ... n_gpu_layers = 25") and
// tensor layer assignments ("load_tensors: 25 layers assigned to device
// Vulkan0"). These are the same non-zero-layer GPU attribution, so a
// Vulkan/CUDA/Metal device token counts exactly like "gpu" here; a CPU
// attribution and a 0 count still never verify. Every accepted shape
// keeps the invariant: a NON-ZERO layer count attributed to a GPU
// backend/device family.
func ParseOffloadLine(line string) (string, bool) {
	lower := strings.ToLower(line)

	// Pattern 1 — the canonical "offloaded N/M layers to ..." line.
	if strings.Contains(lower, "offloaded") &&
		strings.Contains(lower, "layers to") {
		if offloadedLayers(line) == 0 {
			return "", false
		}

		if !mentionsGPUBackend(lower) {
			return "", false
		}

		return normalizeOffloadEvidence(line), true
	}

	// Pattern 2 — the b13408 fit-planner line: the engine's own computed
	// GPU layer plan for a Vulkan/CUDA/Metal build ("n_gpu_layers = 25").
	// A zero or absent count is not a plan that offloads anything.
	if strings.Contains(lower, "llama_params_fit_impl") &&
		mentionsGPUBackend(lower) {
		if layersInFitPlan(lower) > 0 {
			return normalizeOffloadEvidence(line), true
		}

		return "", false
	}

	// Pattern 3 — the b13408 tensor layer-assignment line: an AGGREGATE
	// non-zero layer count attributed to a GPU device ("load_tensors: 25
	// layers assigned to device Vulkan0"). A per-tensor line without an
	// aggregate count proves nothing about offload volume and is never
	// accepted.
	if strings.Contains(lower, "load_tensors") &&
		strings.Contains(lower, "layer") &&
		mentionsGPUBackend(lower) {
		if aggregateLayersBeforeWord(lower) > 0 {
			return normalizeOffloadEvidence(line), true
		}
	}

	return "", false
}

// mentionsGPUBackend reports whether a lowercased engine line attributes
// the work to a GPU backend: the generic "gpu" token or an explicit
// accelerator device family modern llama.cpp prints ("vulkan0",
// "cuda0", "metal", ...). "cuda" and "metal" appear inside device names
// and backend identifiers only — no English word in llama.cpp log lines
// collides with them, and a CPU-only line contains none of the four.
func mentionsGPUBackend(lower string) bool {
	for _, token := range []string{"gpu", "vulkan", "cuda", "metal"} {
		if strings.Contains(lower, token) {
			return true
		}
	}

	return false
}

// normalizeOffloadEvidence trims the line and strips the common log
// component prefix (e.g. "llm_load_tensors: ") so the evidence text
// starts at the meaningful token. The original casing is preserved.
func normalizeOffloadEvidence(line string) string {
	trimmed := strings.TrimSpace(line)

	// Strip the common prefix (e.g. "llm_load_tensors: ").
	if idx := strings.Index(strings.ToLower(trimmed), "offloaded"); idx > 0 {
		return trimmed[idx:]
	}

	return trimmed
}

// layersInFitPlan extracts a positive integer layer count from a
// fit-planner line ("n_gpu_layers = 25", "gpu_layers: 25"). 0 when the
// line names no explicit layer count (no count = no proof).
func layersInFitPlan(lower string) int {
	for _, key := range []string{"n_gpu_layers", "gpu_layers", "n-gpu-layers"} {
		idx := strings.Index(lower, key)
		if idx < 0 {
			continue
		}

		rest := strings.TrimSpace(lower[idx+len(key):])
		rest = strings.TrimLeft(rest, "=: ")

		if n, ok := leadingInt(rest); ok {
			return n
		}
	}

	return 0
}

// aggregateLayersBeforeWord extracts a positive integer directly
// PRECEDING the word "layer" ("25 layers assigned to device Vulkan0").
// It never matches a per-index mention ("layer 5 ..." — the count there
// is an index, not a volume). 0 when no such count exists.
func aggregateLayersBeforeWord(lower string) int {
	for start := 0; start < len(lower); {
		idx := strings.Index(lower[start:], "layer")
		if idx < 0 {
			return 0
		}

		idx += start

		// "N layers" — allow the separating space(s) between the count
		// and the word, then scan back over the decimal digits.
		end := idx
		for end > 0 && lower[end-1] == ' ' {
			end--
		}

		digitStart := end
		for digitStart > 0 && lower[digitStart-1] >= '0' && lower[digitStart-1] <= '9' {
			digitStart--
		}

		if digitStart < end {
			if n, err := strconv.Atoi(lower[digitStart:end]); err == nil && n > 0 {
				return n
			}
		}

		start = idx + len("layer")
	}

	return 0
}

// leadingInt parses a non-negative decimal integer at the start of s.
func leadingInt(s string) (int, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}

	if end == 0 {
		return 0, false
	}

	n, err := strconv.Atoi(s[:end])
	if err != nil || n < 0 {
		return 0, false
	}

	return n, true
}

// offloadedLayers extracts the offloaded-layer count from an
// "offloaded N/M layers" line (0 when the count cannot be read — a
// malformed line is not evidence either).
func offloadedLayers(line string) int {
	idx := strings.Index(strings.ToLower(line), "offloaded")
	if idx < 0 {
		return 0
	}

	rest := strings.TrimSpace(line[idx+len("offloaded"):])
	if rest == "" {
		return 0
	}

	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}

	if end == 0 {
		return 0
	}

	n, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}

	return n
}

// ObserveEngineLine feeds ONE engine log line to the runtime-evidence
// collector on the server. Called from the stdout/stderr line writers; it
// must never block or fail the stream.
func (s *LlamaServer) ObserveEngineLine(line string) {
	if evidence, ok := ParseOffloadLine(line); ok {
		s.mu.Lock()
		s.offloadEvidence = evidence
		s.mu.Unlock()
	}
}

// OffloadEvidence returns the measured runtime offload line ("" when none
// was observed yet — an honest unknown, never a guess).
func (s *LlamaServer) OffloadEvidence() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.offloadEvidence
}
