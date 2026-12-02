package godebug

import (
	"context"
	"errors"
)

// Severity distinguishes the four diagnostic classes the unified
// logging contract requires: warnings (something degraded),
// recoverable errors (the failure path handled it), critical errors
// (the failure is severe and the caller KNOWS it), and diagnostics
// (informational evidence).
type Severity string

const (
	SeverityDiagnostic  Severity = "diagnostic"
	SeverityWarning     Severity = "warning"
	SeverityRecoverable Severity = "recoverable"
	SeverityCritical    Severity = "critical"
)

// ClassifyError maps an error to a severity. Cancellation and deadline
// exhaustion are recoverable by definition — someone asked for the stop.
// Every other error is a warning; SeverityCritical is reserved for
// callers that know the failure is severe and say so explicitly through
// ReportCritical. A nil error classifies to "" (nothing to report).
func ClassifyError(err error) Severity {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return SeverityRecoverable
	default:
		return SeverityWarning
	}
}

// ClassifyPanic maps a recovered panic value. Only the explicit
// ErrControlledAbort sentinel is recoverable — an unexpected panic is
// critical until proven otherwise (fail-closed classification).
func ClassifyPanic(v any) Severity {
	if err, ok := v.(error); ok && errors.Is(err, ErrControlledAbort) {
		return SeverityRecoverable
	}
	return SeverityCritical
}
