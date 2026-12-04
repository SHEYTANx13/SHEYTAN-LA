package llm

import (
	"path/filepath"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/config"
)

// fixtureGGUF points at the real (tiny) GGUF fixture shipped with the
// native engine tests — a genuine GGUF header, not a mock.
const fixtureGGUF = "../../native/engine/tests/fixtures/tiny-llama-app.gguf"

func TestResolveModelCapabilitiesFromRealFixture(t *testing.T) {
	cfg := config.Default()
	cfg.VisionEnabled = false

	caps := ResolveModelCapabilities(cfg, fixtureGGUF)
	if caps == nil {
		t.Fatal("real GGUF fixture must produce a capability card")
	}
	if caps.Arch == "" {
		t.Fatal("architecture missing from the card")
	}
	if caps.SizeBytes <= 0 {
		t.Fatal("size missing")
	}
	if caps.FileName == "" || caps.Path == "" {
		t.Fatal("identity missing")
	}
	// The card is the single authority consumed by planner/launcher/UI;
	// recommended values must be sane for a small model.
	if caps.RecommendedCtx <= 0 {
		t.Fatal("recommended context missing")
	}
	if caps.RecommendedGenBudget < 512 {
		t.Fatal("generation budget floor missing")
	}
}

func TestResolveModelCapabilitiesMissingFile(t *testing.T) {
	cfg := config.Default()
	if caps := ResolveModelCapabilities(cfg, filepath.Join(t.TempDir(), "nope.gguf")); caps != nil {
		t.Fatal("missing file must yield nil (callers fall back to config)")
	}
}

func TestResolveEffectiveContextSmallModelClamp(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.NumCtx = 16384 // configured 16k

	caps := &ModelCapabilities{
		Arch:          "llama",
		ContextLength: 4096, // model trained for 4k
	}

	ec := ResolveEffectiveContext(cfg, caps, 0)
	if ec.Effective != 4096 {
		t.Fatalf("effective = %d, want the model limit 4096", ec.Effective)
	}
	if ec.ModelMax != 4096 || len(ec.Reasons) == 0 {
		t.Fatalf("decision not explained: %+v", ec)
	}
}

func TestResolveEffectiveContextEngineLimitWins(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.NumCtx = 32768

	caps := &ModelCapabilities{ContextLength: 32768}
	ec := ResolveEffectiveContext(cfg, caps, 8192)
	if ec.Effective != 8192 {
		t.Fatalf("effective = %d, want the engine limit 8192", ec.Effective)
	}
}

func TestResolveEffectiveContextNeverRaises(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.NumCtx = 4096

	caps := &ModelCapabilities{ContextLength: 131072}
	ec := ResolveEffectiveContext(cfg, caps, 0)
	if ec.Effective != 4096 {
		t.Fatalf("effective = %d — the configured value is a ceiling, never a floor", ec.Effective)
	}
}

func TestLaunchContextSizeUsesModelLimit(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.NumCtx = 16384

	// The tiny fixture's training limit governs the launch window.
	got := launchContextSize(cfg, fixtureGGUF)
	if got >= 16384 {
		t.Fatalf("launch ctx = %d — the GGUF clamp did not apply", got)
	}
}

func TestNativeArchitectureSupport(t *testing.T) {
	if ok, _ := NativeArchitectureSupport("llama"); !ok {
		t.Fatal("llama arch must be natively supported")
	}
	if ok, reason := NativeArchitectureSupport("qwen2"); ok || reason == "" {
		t.Fatal("non-llama arch must be honestly declined with a reason")
	}
}

// TestResolveSessionContextCompositeCeiling pins the run-46937940834 §5
// formula end to end: the effective context ceiling is the SMALLEST
// verified applicable limit —
//
//	effective = min(user/configured limit, model GGUF limit,
//	                engine limit, per-session policy)
//
// — verified across every binding-limit ordering. A session may never
// advertise (or plan against) a window any authority in the chain
// cannot serve, and the decision trail must name the binding limit.
func TestResolveSessionContextCompositeCeiling(t *testing.T) {
	cfg := config.Default()

	// 1. The user-configured ceiling is the smallest known limit.
	cfg.LLM.NumCtx = 2048
	ec := ResolveSessionContext(cfg, &ModelCapabilities{ContextLength: 131072}, 65536, 0)
	if ec.Effective != 2048 {
		t.Fatalf("user limit must bind: effective=%d want 2048", ec.Effective)
	}

	// 2. The per-session policy is the smallest limit (a user limit set
	//    LOWER for one conversation must be honored, never raised).
	cfg.LLM.NumCtx = 32768
	ec = ResolveSessionContext(cfg, &ModelCapabilities{ContextLength: 131072}, 65536, 4096)
	if ec.Effective != 4096 || ec.SessionPolicy != 4096 || ec.Requested != 4096 {
		t.Fatalf("session policy must bind: effective=%d policy=%d requested=%d", ec.Effective, ec.SessionPolicy, ec.Requested)
	}

	// 3. The model's GGUF training limit is the smallest limit even when
	//    every configured authority asks for more (the never-exceed
	//    contract of §5).
	cfg.LLM.NumCtx = 65536
	ec = ResolveSessionContext(cfg, &ModelCapabilities{ContextLength: 8192}, 65536, 65536)
	if ec.Effective != 8192 || ec.ModelMax != 8192 {
		t.Fatalf("model limit must bind: effective=%d modelMax=%d", ec.Effective, ec.ModelMax)
	}
	if len(ec.Reasons) == 0 {
		t.Fatalf("the binding-limit decision must be explained: %+v", ec)
	}

	// 4. The engine's own served window is the smallest limit.
	cfg.LLM.NumCtx = 65536
	ec = ResolveSessionContext(cfg, &ModelCapabilities{ContextLength: 65536}, 16384, 65536)
	if ec.Effective != 16384 || ec.EngineLimit != 16384 {
		t.Fatalf("engine limit must bind: effective=%d engineLimit=%d", ec.Effective, ec.EngineLimit)
	}

	// 5. A session asking for MORE than the resolved chain allows is
	//    clamped to the chain, never honored beyond it.
	cfg.LLM.NumCtx = 4096
	ec = ResolveSessionContext(cfg, &ModelCapabilities{ContextLength: 4096}, 4096, 1048576)
	if ec.Effective != 4096 || ec.Requested != 1048576 {
		t.Fatalf("an oversized session policy must clamp: effective=%d requested=%d", ec.Effective, ec.Requested)
	}
}
