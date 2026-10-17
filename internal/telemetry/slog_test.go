package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// logLine logs one record through a traceHandler wrapping a JSON handler and returns the
// decoded line.
func logLine(t *testing.T, logger func(*slog.Logger), level slog.Level) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	l := slog.New(NewTraceHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level})))
	logger(l)

	if buf.Len() == 0 {
		return nil
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log output is not JSON: %v\n%s", err, buf.String())
	}
	return line
}

func TestTraceHandler(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	spanCtx, span := tp.Tracer("test").Start(context.Background(), "op")
	defer span.End()
	sc := span.SpanContext()

	tests := []struct {
		name      string
		log       func(*slog.Logger)
		wantTrace bool
	}{
		{"context with a span", func(l *slog.Logger) { l.InfoContext(spanCtx, "hi") }, true},
		{"context without a span", func(l *slog.Logger) { l.InfoContext(context.Background(), "hi") }, false},
		{"plain Info has no context", func(l *slog.Logger) { l.Info("hi") }, false},
		{"logger.With keeps the handler", func(l *slog.Logger) { l.With("k", "v").InfoContext(spanCtx, "hi") }, true},
		{"logger.WithGroup keeps the handler", func(l *slog.Logger) { l.WithGroup("g").InfoContext(spanCtx, "hi") }, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line := logLine(t, tt.log, slog.LevelInfo)
			if line == nil {
				t.Fatal("nothing was logged")
			}

			// Under WithGroup the IDs are nested inside the group, which is where slog puts
			// any attribute added to a record.
			fields := line
			if g, ok := line["g"].(map[string]any); ok {
				fields = g
			}

			gotTrace, hasTrace := fields["trace_id"]
			gotSpan := fields["span_id"]
			if hasTrace != tt.wantTrace {
				t.Fatalf("trace_id present = %v, want %v (line: %v)", hasTrace, tt.wantTrace, line)
			}
			if tt.wantTrace && (gotTrace != sc.TraceID().String() || gotSpan != sc.SpanID().String()) {
				t.Errorf("got trace_id=%v span_id=%v, want %s and %s", gotTrace, gotSpan, sc.TraceID(), sc.SpanID())
			}
		})
	}
}

func TestTraceHandlerRespectsLevel(t *testing.T) {
	line := logLine(t, func(l *slog.Logger) { l.InfoContext(context.Background(), "dropped") }, slog.LevelWarn)
	if line != nil {
		t.Errorf("an Info record got through a Warn-level handler: %v", line)
	}
}
