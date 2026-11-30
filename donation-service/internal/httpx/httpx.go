// Package httpx reúne utilitários HTTP: respostas JSON e middleware de request-id/log/recover.
package httpx

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"donation-service/internal/idgen"
	"donation-service/internal/timing"
)

type ctxKey struct{}

// RequestIDFrom devolve o request-id associado ao contexto (ou "").
func RequestIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(ctxKey{}).(string)
	return v
}

type ErrorBody struct {
	Error   string            `json:"error"`
	Details map[string]string `json:"details,omitempty"`
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func WriteError(w http.ResponseWriter, status int, msg string, details map[string]string) {
	WriteJSON(w, status, ErrorBody{Error: msg, Details: details})
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	timing      *timing.Recorder
}

// flushTiming grava o Server-Timing antes de os headers serem enviados.
func (r *statusRecorder) flushTiming() {
	if r.wroteHeader || r.timing == nil {
		return
	}
	if h := r.timing.Header(); h != "" {
		r.Header().Set("Server-Timing", h)
	}
}

func (r *statusRecorder) WriteHeader(code int) {
	r.flushTiming()
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.flushTiming()
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

var quietPaths = map[string]bool{"/health": true, "/healthz": true, "/readyz": true, "/status": true}

// Middleware adiciona X-Request-ID, log de acesso estruturado e recuperação de panic.
func Middleware(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := r.Header.Get("X-Request-ID")
		if reqID == "" || len(reqID) > 128 {
			reqID = idgen.NewUUID()
		}
		w.Header().Set("X-Request-ID", reqID)
		ctx, timings := timing.NewContext(context.WithValue(r.Context(), ctxKey{}, reqID))
		r = r.WithContext(ctx)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, timing: timings}

		defer func() {
			if p := recover(); p != nil {
				log.Error("panic ao processar requisição", "panic", p, "request_id", reqID, "stack", string(debug.Stack()))
				if !rec.wroteHeader {
					WriteError(rec, http.StatusInternalServerError, "Erro interno", nil)
				}
				rec.status = http.StatusInternalServerError
			}
			level := slog.LevelInfo
			if quietPaths[r.URL.Path] {
				level = slog.LevelDebug
			}
			log.Log(r.Context(), level, "request",
				"method", r.Method,
				"path", r.URL.Path,
				"route", r.Pattern,
				"status", rec.status,
				"duration_ms", float64(time.Since(start).Microseconds())/1000,
				"request_id", reqID,
			)
		}()

		next.ServeHTTP(rec, r)
	})
}
