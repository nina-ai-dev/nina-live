package log

import "context"

// DiagnosticStream is the local record for maintainers. Diagnostics are never
// sent to live log subscribers or indexed for recall.
const DiagnosticStream = "diagnostic"

func (l *Log) Diagnostic(at float64, component, operation, message string) {
	if l != nil && message != "" {
		l.Append(at, DiagnosticStream, "error", component, "", map[string]string{
			"operation": operation,
			"diag":      message,
		}, 1)
	}
}

type diagnosticKey struct{}

type diagnosticSink struct {
	log *Log
	now func() float64
}

// WithDiagnostics gives tools a local error sink while keeping their results display-safe.
func WithDiagnostics(ctx context.Context, l *Log, now func() float64) context.Context {
	if l == nil || now == nil {
		return ctx
	}
	return context.WithValue(ctx, diagnosticKey{}, diagnosticSink{l, now})
}

func ReportDiagnostic(ctx context.Context, component, operation, message string) {
	if sink, ok := ctx.Value(diagnosticKey{}).(diagnosticSink); ok {
		sink.log.Diagnostic(sink.now(), component, operation, message)
	}
}
