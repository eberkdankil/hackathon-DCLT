package httpx

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"donation-service/internal/timing"
)

func TestMiddlewareWritesServerTimingAndRequestID(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Middleware(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timing.From(r.Context()).Add("redis", "idempotency-miss", 500*time.Microsecond)
		WriteJSON(w, http.StatusCreated, map[string]string{"ok": "1"})
	}))

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/donations", nil)
	req.Header.Set("X-Request-ID", "abc-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Server-Timing"); !strings.HasPrefix(got, `redis;desc="idempotency-miss";dur=0.50`) {
		t.Errorf("Server-Timing = %q", got)
	}
	if got := rec.Header().Get("X-Request-ID"); got != "abc-123" {
		t.Errorf("X-Request-ID = %q, esperado o recebido", got)
	}
}

func TestMiddlewareRecoversPanic(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Middleware(log, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "Erro interno") {
		t.Errorf("status %d body %s", rec.Code, rec.Body)
	}
}
