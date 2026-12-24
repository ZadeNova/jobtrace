package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestRecoverTurnsAPanicInto500AndLogsIt(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	handler := RequestID(Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/x", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	// The UI shows this ID on a 500, so it must still be on the response.
	if rec.Header().Get("X-Request-Id") == "" {
		t.Error("X-Request-Id missing from the response")
	}

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("expected one JSON log line, got %q: %v", buf.String(), err)
	}
	if line["level"] != "ERROR" || line["panic"] != "boom" {
		t.Errorf("log line = %v, want level ERROR and panic boom", line)
	}
	if line["request_id"] != rec.Header().Get("X-Request-Id") {
		t.Errorf("logged request_id = %v, want %q", line["request_id"], rec.Header().Get("X-Request-Id"))
	}
	if stack, _ := line["stack"].(string); stack == "" {
		t.Error("log line has no stack trace")
	}
}

func counterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		t.Fatalf("reading counter: %v", err)
	}
	return m.GetCounter().GetValue()
}

func TestRecoverIsCountedByLogging(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })
	handler := Logging(Recover(mux))

	counter := httpRequestsTotal.WithLabelValues("GET /boom", "500")
	before := counterValue(t, counter)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/boom", nil))

	// Logging only counts a request that returns normally, so this fails if the panic is
	// not stopped before it.
	if got := counterValue(t, counter) - before; got != 1 {
		t.Errorf("http_requests_total{status=500} rose by %v, want 1", got)
	}
}

func TestRecoverLeavesAbortHandlerAlone(t *testing.T) {
	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler to pass through", v)
		}
	}()

	handler := Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}

// A panic after the response has started must not get a 500 glued onto the body, or be counted
// as the 200 it started with: the client has to see a failed response, and it has to be counted.
func TestRecoverAbortsAResponseThatHasStarted(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /half", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`[{"id":1},`))
		panic("boom after the response started")
	})
	srv := httptest.NewServer(Logging(Recover(mux)))
	defer srv.Close()

	counter := httpRequestsTotal.WithLabelValues("GET /half", "500")
	before := counterValue(t, counter)
	errorsBefore := counterValue(t, httpServerErrors)

	// The connection is cut. For a small body nothing has been flushed yet, so the client usually
	// gets no response at all; if some of it did arrive, reading the body must fail. Either way it
	// must never look like a complete response, and the 500 error object must never be in it.
	resp, err := http.Get(srv.URL + "/half")
	if err == nil {
		defer resp.Body.Close()
		body, readErr := io.ReadAll(resp.Body)
		if readErr == nil {
			t.Errorf("read the whole body %q without an error, want the connection cut", body)
		}
		if bytes.Contains(body, []byte("internal server error")) {
			t.Errorf("body %q has a 500 error object appended to a response already sent", body)
		}
	}
	if got := counterValue(t, counter) - before; got != 1 {
		t.Errorf("http_requests_total{route=GET /half,status=500} rose by %v, want 1", got)
	}
	if got := counterValue(t, httpServerErrors) - errorsBefore; got != 1 {
		t.Errorf("http_server_errors_total rose by %v, want 1", got)
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"response_already_started":true`)) {
		t.Errorf("log %q does not say the response had started", buf.String())
	}
}
