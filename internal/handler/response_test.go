package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"testing"
)

func TestLogErrorLevels(t *testing.T) {
	tests := []struct {
		name      string
		cancelled bool
		err       error
		wantLevel string
	}{
		{"database failure", false, errors.New("connection refused"), "ERROR"},
		{"client went away", true, context.Canceled, "INFO"},
		{"client went away, error not wrapped as cancelled", true, errors.New("pq: canceling statement due to user request"), "INFO"},
		{"server-side timeout is still an error", false, context.DeadlineExceeded, "ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			ctx, cancel := context.WithCancel(context.Background())
			if tt.cancelled {
				cancel()
			}
			defer cancel()
			req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)

			logError(req, "something failed", tt.err)

			var line map[string]any
			if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
				t.Fatalf("expected one JSON log line, got %q: %v", buf.String(), err)
			}
			if line["level"] != tt.wantLevel {
				t.Errorf("level = %v, want %s", line["level"], tt.wantLevel)
			}
		})
	}
}
