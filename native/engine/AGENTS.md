# AGENTS.md — native/engine local rules (only deltas from the root file)

Portable C++17 native inference engine (the optional engine path beside the managed Go runtime). This subtree is CMake/ctest land — the Go toolchain rules of the root file still apply to everything outside it.

- Build/test: `cmake -S native/engine -B build-native -DSHTN_BUILD_TESTS=ON && cmake --build build-native && ctest --test-dir build-native --output-on-failure` (CodeQL's cpp lane uses exactly this shape).
- Fixtures are COMMITTED and deterministic: regenerate with `go run ./scripts/gen-testfixtures` (pure Go, repo root). NEVER edit files under `tests/fixtures/` by hand — the generator's byte-parity test is the oracle. The reference values are produced by an INDEPENDENT implementation, not by the C++ engine under test.
- fp16 semantics are contractual: the engine's KV cache stores float16; the generator's `fp16RoundTrip` (round-to-nearest-even, subnormals, overflow-to-inf) mirrors it bit-exactly — keep both sides in lockstep.
- No interpreter invocations in this tree: build, tests and fixture generation are cmake/ctest/go only (pinned by `TestNoPythonInBuildAndCITooling`).
- Android `arm64` is a `CGO_ENABLED=0` headless Go build-evidence target only; iOS and gomobile/go-gui are retired (docs/retired.md).
