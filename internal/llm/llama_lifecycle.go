// llama_lifecycle.go — explicit lifecycle transitions: Stop,
// EnsureRunning, Restart and the bounded waitPortFree helper. Split
// verbatim from llama.go (same package, zero API changes).

package llm

import (
	"fmt"
	"net"
	"syscall"
	"time"
)

// Stop terminates the subprocess gracefully: SIGTERM, bounded grace
// period, then kill — followed by a BOUNDED wait until the exit watcher
// reports cmd.Wait() has returned.
//
// v1.2.0 (Windows): Kill() only REQUESTS termination; the process object
// (and the lock the dying process holds on its executable) survives until
// Wait() reaps it. Stop() previously returned right after Kill, so the
// fake-engine test binary could still be alive when `go test` tried to
// remove or rewrite it — the observed "unlinkat llm.test.exe: Access is
// denied" plus orphan llm.test/conhost processes. Deterministic ownership
// means Stop does not return until the child is reaped or the bounded
// wait is exhausted.
func (s *LlamaServer) Stop() error {
	s.mu.Lock()

	cmd := s.cmd
	done := s.exitDone
	s.stopping = true

	// v1.2.5: a deliberate stop cancels any pending watchdog restart and
	// waits (bounded) for that goroutine to exit. After Stop returns, no
	// delayed watchdog can call Start().
	s.watchArmed = false
	watchStop, watchDone := s.watchStop, s.watchDone
	s.watchStop = nil
	s.watchDone = nil

	if cmd == nil || cmd.Process == nil {
		s.cmd = nil
		s.exitDone = nil
		s.loaded = ""
		s.mu.Unlock()

		// v1.2.5: even with no live process, a watchdog armed by an
		// earlier unexpected death must be canceled — this stop is
		// deliberate and owns the lifecycle now.
		if watchStop != nil {
			close(watchStop)
		}

		if watchDone != nil {
			select {
			case <-watchDone:
			case <-time.After(2 * time.Second):
			}
		}

		s.setState(StateStopped)
		return nil
	}

	s.mu.Unlock()

	s.setState(StateStopping)

	_ = cmd.Process.Signal(syscall.SIGTERM)

	// Bounded grace: wait for the watcher's close(exit.done) — a real
	// signal of Wait() completion — instead of blind-polling process
	// identity. The 50ms fallback poll covers a watcher that has not
	// observed the exit yet.
	deadline := time.Now().Add(4 * time.Second)

	for time.Now().Before(deadline) {
		select {
		case <-done:
			deadline = time.Time{} // already reaped
		default:
		}

		s.mu.Lock()
		alive := s.cmd == cmd
		s.mu.Unlock()

		if !alive {
			break
		}

		time.Sleep(50 * time.Millisecond)
	}

	s.mu.Lock()
	alive := s.cmd == cmd
	s.mu.Unlock()

	if alive && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}

	// Reap deterministically: after Kill, the child must be observed
	// exiting before this call returns (bounded — a wedged child must
	// not hang the caller forever, but the OS gets a fair window to
	// release the executable).
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}

	s.mu.Lock()

	if s.cmd == cmd {
		s.cmd = nil
		s.exitDone = nil
	}

	s.loaded = ""
	s.mu.Unlock()

	// v1.2.5: cancel the pending watchdog (if any) and wait for its
	// goroutine to exit — a deliberate shutdown never leaves a delayed
	// restart behind. After the child is reaped, the exit watcher has
	// already observed stopping=true, so it classified this exit as
	// deliberate (no ERROR, no restart) — the cancel below only covers
	// a watchdog armed BEFORE this Stop began.
	if watchStop != nil {
		close(watchStop)
	}

	if watchDone != nil {
		select {
		case <-watchDone:
		case <-time.After(2 * time.Second):
		}
	}

	s.setState(StateStopped)

	return nil
}

// EnsureRunning boots the engine if it is not already running.
func (s *LlamaServer) EnsureRunning() error {
	if s.IsRunning() {
		return nil
	}

	return s.Start()
}

// Restart stops the server and boots it again.
func (s *LlamaServer) Restart() error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()

	if err := s.Stop(); err != nil {
		return err
	}

	// v1.4.0: replace the fixed 300 ms pause with the REAL readiness
	// condition — the engine port must be FREE again before the new
	// process can bind it. The old elapsed-time proxy raced on slow
	// machines (new engine failed to bind) and taxed every restart on
	// fast ones. Bounded: 5 s of polling, then the start attempt runs
	// anyway and reports its own bind error honestly.
	restartCfg := s.src.Load()
	waitPortFree(restartCfg.LlamaHost, restartCfg.LlamaPort, 5*time.Second)

	return s.startLocked()
}

// waitPortFree blocks until nothing is listening on host:port or the
// bound expires. It polls the OS listener table through net.Dial — a
// real state check, never a sleep-and-hope.
func waitPortFree(host string, port int, bound time.Duration) {
	if host == "" {
		host = "127.0.0.1"
	}

	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	deadline := time.Now().Add(bound)

	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)

		if err != nil {
			return // nothing accepted the dial — the port is free
		}

		_ = conn.Close()

		time.Sleep(50 * time.Millisecond)
	}
}
