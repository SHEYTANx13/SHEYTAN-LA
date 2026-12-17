//go:build !headless

// attach_dial_retry_test.go — run 48403193467 repair coverage: the ONE
// bounded attach re-dial (dialActivityWS) must retry ONLY transient
// timeout-class transport failures and NEVER refusals or caller-canceled
// contexts. The hosted Windows failures (runs 46295590658 and
// 48403193467) both surfaced os.ErrDeadlineExceeded from a WS upgrade
// exchange that outlived its deadline while sibling attach flows in the
// same gate process succeeded seconds earlier — a transient stall class
// the dial side already handles through the documented busy-dial budget.
// The classifier is the pinned contract; the full dial path itself is
// exercised by the IPC integration gates (unix twins and the hosted
// Windows named-pipe lane).
package coreclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/localipc"
)

// fakeNetTimeout is a minimal net.Error carrying only the timeout verdict.
type fakeNetTimeout struct{}

func (fakeNetTimeout) Error() string   { return "fake net timeout" }
func (fakeNetTimeout) Timeout() bool   { return true }
func (fakeNetTimeout) Temporary() bool { return true }

func TestAttachDialRetryTimeoutClassIsRetryable(t *testing.T) {
	ctx := context.Background()

	// The exact hosted signature: the raw handshake/upgrade deadline
	// expiry surfaced by the pipe conn (os.ErrDeadlineExceeded).
	if !isAttachDialRetryable(ctx, os.ErrDeadlineExceeded) {
		t.Fatal("a fired handshake/upgrade deadline must be retryable")
	}
	wrapped := fmt.Errorf("activity attach: %w", os.ErrDeadlineExceeded)
	if !isAttachDialRetryable(ctx, wrapped) {
		t.Fatal("a wrapped deadline expiry must stay retryable")
	}
	if !isAttachDialRetryable(ctx, fakeNetTimeout{}) {
		t.Fatal("a timeout-class net.Error must be retryable")
	}
	if !isAttachDialRetryable(ctx, fmt.Errorf("dial: %w", localipc.ErrBusyDialBudgetExhausted)) {
		t.Fatal("busy-dial budget exhaustion must be retryable under the tighter retry budget")
	}
}

func TestAttachDialRetryRefusalsAreNeverRetried(t *testing.T) {
	ctx := context.Background()

	if isAttachDialRetryable(ctx, websocket.ErrBadHandshake) {
		t.Fatal("an HTTP-level handshake refusal is deterministic and must never be retried")
	}
	if isAttachDialRetryable(ctx, errors.New("core request failed (403)")) {
		t.Fatal("a typed refusal must never be retried")
	}
	if isAttachDialRetryable(ctx, context.Canceled) {
		t.Fatal("a caller cancellation is the caller's verdict, never a transport event")
	}
	if isAttachDialRetryable(ctx, context.DeadlineExceeded) {
		t.Fatal("a caller deadline must surface as-is, never be retried")
	}
	if isAttachDialRetryable(ctx, errors.New("plain transport failure")) {
		t.Fatal("an unclassified transport failure must surface as-is")
	}
}

func TestAttachDialRetryCallerContextAlwaysWins(t *testing.T) {
	// A canceled caller must never enter a retry, even when the transport
	// error itself is timeout-class (the cancellation raced the dial).
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if isAttachDialRetryable(cctx, os.ErrDeadlineExceeded) {
		t.Fatal("a canceled caller context must block the retry")
	}

	dctx, dcancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer dcancel()
	if isAttachDialRetryable(dctx, os.ErrDeadlineExceeded) {
		t.Fatal("a deadlined caller context must block the retry")
	}
}

// TestAttachRetryBudgetKeepsGateWindows pins the retry budget's value
// contract: first attempt (HandshakeTimeout) + one retry
// (attachRetryHandshakeBudget) stay inside the 30s activity-frame window
// the IPC integration gates pin, so a retried attach can never turn the
// honest terminal error back into the misleading blind frame timeout.
func TestAttachRetryBudgetKeepsGateWindows(t *testing.T) {
	total := attachDialHandshakeBudget + attachRetryHandshakeBudget
	if total > 30*time.Second {
		t.Fatalf("first attempt %v + retry %v = %v exceeds the 30s attach frame window",
			attachDialHandshakeBudget, attachRetryHandshakeBudget, total)
	}
	if attachRetryHandshakeBudget >= attachDialHandshakeBudget {
		t.Fatal("the retry budget must be the tighter bound")
	}
}

// net import guard: the fakeNetTimeout type above satisfies net.Error;
// keep the import honest even if the fake evolves.
var _ net.Error = fakeNetTimeout{}
