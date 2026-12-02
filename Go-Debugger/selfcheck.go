package godebug

import (
	"context"
	"errors"
	"fmt"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/logging"
)

// SelfChecks returns the standard self-check set for the diagnostics
// bundle (cmd/diagnostics): the health of the central logging sinks, the
// stack-capture path and the goroutine census. Each check is bounded,
// fast and reads failure metadata only — no secrets, no user data, no
// network, no subprocesses.
func SelfChecks() map[string]CheckFunc {
	return map[string]CheckFunc{
		// The central logger's file sinks are the ONE diagnostic channel
		// every layer forwards into; a broken sink set must be visible in
		// the exported bundle, not discovered after the next crash.
		"log-sink-health": func(ctx context.Context) error {
			h := logging.Default().Health()
			if h.Dir == "" || h.Dir == "(bootstrap: stderr + bounded memory)" {
				// No canonical sink installed (disabled / bootstrap manager):
				// honest state, not a failure of this check.
				return nil
			}
			if !h.SinksReady {
				return fmt.Errorf("log sinks not ready: %s", h.LastErr)
			}
			return nil
		},

		// The bounded stack capture backs every panic record; an empty
		// capture would silently gut the crash evidence.
		"stack-capture": func(ctx context.Context) error {
			if BoundedStack() == "" {
				return errors.New("stack capture returned an empty trace")
			}
			return nil
		},

		// The census must stay inside its bound with (near) nothing live
		// at check time; saturation plus drops means the guard layer is
		// tracking more concurrent work than the registry can hold.
		"goroutine-census": func(ctx context.Context) error {
			live := LiveCount()
			if live >= censusLiveCap {
				return fmt.Errorf("census saturated: %d live registrations, %d dropped", live, DroppedRegistrations())
			}
			return nil
		},
	}
}
