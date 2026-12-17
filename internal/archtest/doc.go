// Package archtest is the pure-Go cross-platform architecture gate
// (2026 harness layer): import-boundary contracts, the file-size
// ratchet and the zero-Python build/CI tooling contract, enforced under
// `go test ./...` on every OS with zero dependencies (go/parser + go/os
// only). The non-test doc.go file exists so `go build ./...` compiles
// the test-only package (same pattern as internal/releasegate).
package archtest
