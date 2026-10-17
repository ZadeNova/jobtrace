package telemetry

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// traceHandler wraps another slog.Handler and adds trace_id and span_id to every record
// whose context carries a span, so a log line can be matched to its trace. It only sees a
// context when the caller passes one: slog.InfoContext(ctx, ...) gets the IDs, plain
// slog.Info(...) does not. Records without a span (startup, static files) are left alone.
//
// If the logger has an open group (logger.WithGroup), slog puts any attribute added to a record
// inside that group, so the IDs appear nested there. Nothing in this app uses groups.
type traceHandler struct {
	next slog.Handler
}

// NewTraceHandler returns a handler that adds trace_id and span_id, then passes the record on.
func NewTraceHandler(next slog.Handler) slog.Handler {
	return traceHandler{next: next}
}

func (h traceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		// Copies of a Record share state, so clone before adding to it: without this, a
		// handler that fans one record out to several others could race on the shared slice.
		r = r.Clone()
		r.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	return h.next.Handle(ctx, r)
}

// WithAttrs and WithGroup must return a traceHandler, not the inner handler. Returning the
// inner one would work until someone calls logger.With(...), then silently stop adding IDs.
func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{next: h.next.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{next: h.next.WithGroup(name)}
}
