#!/usr/bin/env bash
# scripts/build/android.sh - the Android arm64 lane of the consolidated
# platform build (restored 2026-11-29 by owner direction, run
# 46208038529 work order: "add android build to it too").
#
# The webworkspace-era truth: the retired mobile-shell packaging stack
# (the retired Android shell and its toolchain) stays BANNED
# (docs/retired.md; the removal contracts pin those paths and tokens as
# absent). This lane builds
# the product the way every other lane builds it — ONE Go binary —
# cross-compiled for the REAL Android target:
#
#   GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build -tags headless
#     ./cmd/sheytan-local-agent
#
# The artifact is an ELF 64-bit ARM aarch64 Android PIE executable
# (interpreter /system/bin/linker64), packaged as a portable tar.gz
# DEVELOPMENT/TEST package with BUILD-INFO + README. Evidence honesty
# (master work order section 10.1): this is NOT an installable APK and
# no on-device runtime is claimed here; the lane proves the core
# compiles and links for android/arm64 on the exact commit. Native
# APK packaging (the framework CLI android scaffold) is the documented next
# step (docs/retired.md register + README platform table).
#
# Usage: android.sh <phase>
#   gofmt | headless-tests | release-contract | build | verify-elf |
#   build-info | archive | verify-archive | cleanliness
set -euo pipefail

TARGET="android-arm64"
MARKER="ci-logs/${TARGET}-upstream-failure.txt"
GO_TEST_TIMEOUT="${GO_TEST_TIMEOUT:-25m}"
APP_VERSION="${APP_VERSION:?APP_VERSION must be provided by the workflow env}"
PKG_ROOT="SHEYTAN-LA-ALPHA-android-arm64-portable"
CANONICAL="dist/${PKG_ROOT}.tar.gz"
BIN_NAME="SHEYTAN-LA-android-arm64"

mkdir -p ci-logs

fail_gate() { # $1 = step name, $2 = human message
  echo "::error::$2"
  echo "$1" > "$MARKER"
  exit 1
}

# summarize_headless_failure — lane parity with linux.sh/macos.sh: a bare
# exit code is not a diagnosis. Extracts the suite's own root-cause
# records (FAIL frames, panics, timeouts) plus the failing tests' message
# lines from the tee'd -json stream, bounded to 15 each.
summarize_headless_failure() { # $1 = tee'd stream log, $2 = platform label
  local stream="$1" label="$2"
  [ -f "$stream" ] || return 0
  echo "::error::headless suite failure evidence (${label}): the suite's own root-cause records follow (bounded to 15; the full -json stream is in the step log)"
  awk '
    /"Action":"fail"/ && /"Test":"/ {
      line = $0
      sub(/^.*"Package":"/, "", line); sub(/".*/, "", line)
      test = $0
      sub(/^.*"Test":"/, "", test); sub(/".*/, "", test)
      if (!(seen[line "/" test]++)) printf "::error::FAIL %s :: %s\n", line, test
      n++; if (n >= 15) exit
    }
  ' "$stream" || true
  echo "::error::headless suite failure evidence (${label}): end of root-cause records"
}

phase="${1:-}"

case "$phase" in
  gofmt)
    # SCOPE PARITY: the ONE canonical scope, identical to every lane's
    # gofmt gate: cmd internal scripts (run 46208038529 root cause —
    # retired directories are never re-listed).
    unformatted="$(gofmt -l cmd internal scripts)" || fail_gate "gofmt (enforced)" "gofmt invocation failed"
    if [ -n "$unformatted" ]; then
      printf 'toolchain: %s\nfiles:\n%s\n' "$(go version)" "$unformatted" | tee ci-logs/android-gofmt.log
      fail_gate "gofmt (enforced)" "gofmt violations — run gofmt -w on the files in ci-logs/android-gofmt.log"
    fi
    echo "gofmt OK"
    ;;

  headless-tests)
    # The lane host runs the SAME core suite as every other lane before
    # any packaging (lane parity; the prefetch keeps the gate offline).
    if ! bash scripts/ci/module-preflight.sh "android"; then
      fail_gate "Module prefetch (android lane host)" "module prefetch failed on the android lane host — the exact proxy error is in ci-logs/android-module-preflight.log and in this step log"
    fi
    echo "RUN go test ./internal/... -tags headless -json (android lane host)" >> ci-logs/gate-order.txt
    if ! go test ./internal/... -tags headless -json -count=1 -timeout "${GO_TEST_TIMEOUT}" 2>&1 | tee ci-logs/android-go-test-headless.log; then
      summarize_headless_failure ci-logs/android-go-test-headless.log "android lane host"
      fail_gate "Headless core suite (android lane host)" "headless core tests failed on the android lane host (failing tests in ci-logs/android-go-test-headless.log)"
    fi
    echo "gate OK: headless core suite (android lane host)" >> ci-logs/gate-order.txt
    ;;

  release-contract)
    if ! go test ./internal/releasecontract/ -count=1 2>&1 | tee ci-logs/android-release-contract.log; then
      fail_gate "Release-contract suite (android lane host)" "release-contract tests failed on the android lane host"
    fi
    ;;

  build)
    # THE target build: the ONE Go binary cross-compiled for the real
    # Android arm64 target. CGO_ENABLED=0 keeps the build deterministic
    # and toolchain-independent on the runner (the same posture as the
    # Windows lane's cross checks); the headless tag is the core
    # (no desktop WebView host — android/desktop runtimes are separate
    # evidence classes and neither is claimed here).
    mkdir -p "dist/${PKG_ROOT}" dist/ci-logs 2>/dev/null || mkdir -p "dist/${PKG_ROOT}"
    echo "RUN GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags headless -o dist/${PKG_ROOT}/${BIN_NAME} ./cmd/sheytan-local-agent"
    if ! GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags headless -o "dist/${PKG_ROOT}/${BIN_NAME}" ./cmd/sheytan-local-agent; then
      fail_gate "Build the core binary (android/arm64)" "GOOS=android GOARCH=arm64 cross build failed — the exact compiler error is in this step log"
    fi
    echo "build OK: android/arm64 core binary"
    ;;

  verify-elf)
    bin="dist/${PKG_ROOT}/${BIN_NAME}"
    [ -f "$bin" ] || fail_gate "Verify the android/arm64 ELF" "the cross-built binary is missing — the build phase must run first"
    [ -x "$bin" ] || fail_gate "Verify the android/arm64 ELF" "the cross-built binary lost its executable bit"
    if command -v file >/dev/null 2>&1; then
      desc="$(file -b "$bin")"
      printf 'elf: %s\n' "$desc" | tee ci-logs/android-elf.log
      case "$desc" in
        *"ARM aarch64"*) : ;;
        *) fail_gate "Verify the android/arm64 ELF" "the binary is not ARM aarch64: ${desc}" ;;
      esac
    fi
    echo "verify-elf OK: android/arm64"
    ;;

  build-info)
    bin="dist/${PKG_ROOT}/${BIN_NAME}"
    {
      echo "SHEYTAN-LA BUILD INFO"
      echo "====================="
      echo "product:    SHEYTAN-LA (${APP_VERSION})"
      echo "target:     android-arm64 (GOOS=android GOARCH=arm64)"
      echo "binary:     ${BIN_NAME} (headless core, DEVELOPMENT/TEST package)"
      echo "toolchain:  $(go version)"
      echo "commit:     $(git rev-parse HEAD 2>/dev/null || echo '(unknown)')"
      echo "evidence:   source/compile class only — no on-device runtime is claimed"
    } > "dist/${PKG_ROOT}/BUILD-INFO.txt"
    cat > "dist/${PKG_ROOT}/README.txt" <<'EOF'
SHEYTAN-LA — Android arm64 portable (DEVELOPMENT/TEST package)
==============================================================

This archive carries the SHEYTAN-LA core binary cross-compiled for
android/arm64 (GOOS=android GOARCH=arm64, CGO disabled, headless tags).

What this IS:
  - proof that the laboratory core compiles and links for android/arm64
    at this exact commit (CI evidence class: source + compile);
  - a development/test package for adb-pushing onto a device shell
    (`adb push SHEYTAN-LA-android-arm64 /data/local/tmp/`).

What this is NOT:
  - an installable .apk (the retired mobile-shell packaging stays
    retired; the framework CLI android scaffold is the documented successor
    and is not claimed here);
  - a runtime-verified Android application (no emulator or device run
    is claimed by this lane).

See BUILD-INFO.txt for the exact toolchain and commit identity.
EOF
    echo "build-info OK"
    ;;

  archive)
    archive="${CANONICAL}"
    rm -f "$archive"
    echo "RUN tar -czf ${archive} -C dist ${PKG_ROOT}"
    if ! tar -czf "$archive" -C dist "${PKG_ROOT}"; then
      fail_gate "Create the android-arm64 portable archive" "tar -czf failed for ${archive}"
    fi
    echo "archive OK: ${archive}"
    ;;

  verify-archive)
    archive="${CANONICAL}"
    [ -f "$archive" ] || fail_gate "Verify the android-arm64 portable archive" "the archive was not produced by the archive phase"
    if ! tar -tzf "$archive" > /dev/null 2>&1; then
      fail_gate "Verify the android-arm64 portable archive" "tar -tzf failed — the archive is corrupt"
    fi
    # ONE root directory, the binary and the evidence files present.
    members="$(tar -tzf "$archive")"
    roots="$(printf '%s\n' "$members" | awk -F/ '{print $1}' | sort -u)"
    [ "$(printf '%s\n' "$roots" | wc -l)" -eq 1 ] || fail_gate "Verify the android-arm64 portable archive" "the archive must carry exactly ONE top-level directory, got: ${roots}"
    for required in "${PKG_ROOT}/${BIN_NAME}" "${PKG_ROOT}/BUILD-INFO.txt" "${PKG_ROOT}/README.txt"; do
      printf '%s\n' "$members" | grep -qx "$required" || fail_gate "Verify the android-arm64 portable archive" "required member missing: ${required}"
    done
    echo "verify-archive OK: ${archive}"
    ;;

  cleanliness)
    # Lane parity with the retired lane's final guard: packaging must
    # leave the tracked tree untouched.
    if [ -n "$(git status --porcelain 2>/dev/null | grep -v '^?? ci-logs/' | grep -v '^?? dist/')" ]; then
      git status --porcelain | head -20
      fail_gate "Repo-cleanliness guard (android lane)" "packaging mutated the tracked tree — see the status above"
    fi
    echo "cleanliness OK"
    ;;

  *)
    echo "phases: gofmt headless-tests release-contract build verify-elf build-info archive verify-archive cleanliness" >&2
    fail_gate "Unknown android.sh phase" "unknown phase: ${phase}"
    ;;
esac
