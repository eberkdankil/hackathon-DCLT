// Package logging configura logs estruturados em JSON (slog) no stdout e, opcionalmente,
// também em outros destinos (ex.: OTLP para o Loki, via telemetry.Providers.LogHandler).
package logging

import (
	"context"
	"errors"
	"log/slog"
	"os"
)

func New(service, level string, extra ...slog.Handler) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		lvl = slog.LevelInfo
	}
	var h slog.Handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})
	handlers := []slog.Handler{h}
	for _, e := range extra {
		if e != nil {
			handlers = append(handlers, e)
		}
	}
	if len(handlers) > 1 {
		h = fanout(handlers)
	}
	l := slog.New(h).With("service", service)
	slog.SetDefault(l)
	return l
}

// fanout envia cada registro para vários handlers.
type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f {
		if h.Enabled(ctx, r.Level) {
			errs = append(errs, h.Handle(ctx, r.Clone()))
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithAttrs(attrs)
	}
	return out
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithGroup(name)
	}
	return out
}
