package httpx

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInstrumentation(t *testing.T) {
	var logs bytes.Buffer
	metrics := NewMetrics()
	mux := http.NewServeMux()
	Health(mux, func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("probe missing timeout")
		}
		return errors.New("sensitive detail")
	})
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("GET /{alias}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("alias") == "panic" {
			panic("test")
		}
		w.WriteHeader(302)
	})
	server := metrics.Instrument(slog.New(slog.NewJSONHandler(&logs, nil)), mux)
	get := func(path string) string {
		w := httptest.NewRecorder()
		server.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Body.String()
	}
	get("/private?token=sensitive")
	get("/panic")
	get("/live")
	if strings.Contains(get("/ready"), "sensitive") {
		t.Error("readiness exposed details")
	}
	body := get("/metrics")
	for _, expected := range []string{
		`uzip_http_requests_total{method="GET",route="/{alias}",status="302"} 1`,
		`uzip_http_requests_total{method="GET",route="/{alias}",status="500"} 1`,
		`uzip_http_request_duration_seconds_count{method="GET",route="/{alias}"} 2`,
		"uzip_http_active_requests 0",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("missing metric %s", expected)
		}
	}
	for _, bad := range []string{"sensitive", "/private", "/metrics\"", "/live", "/ready"} {
		if strings.Contains(body, bad) || strings.Contains(logs.String(), bad) {
			t.Errorf("unexpected label or log %q", bad)
		}
	}
}
