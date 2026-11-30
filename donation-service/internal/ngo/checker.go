// Package ngo valida a existência de ONGs consultando o ngo-service,
// com timeout curto, circuit breaker e cache de resultados positivos.
package ngo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sony/gobreaker/v2"

	"donation-service/internal/httpx"
	"donation-service/internal/timing"
)

// ExistsCache guarda ONGs que já sabemos existir (Redis).
type ExistsCache interface {
	GetNGOExists(ctx context.Context, id int64) (bool, error)
	SetNGOExists(ctx context.Context, id int64) error
}

type Checker struct {
	baseURL string
	client  *http.Client
	cb      *gobreaker.CircuitBreaker[bool]
	cache   ExistsCache
}

func NewChecker(baseURL string, timeout time.Duration, cache ExistsCache, log *slog.Logger) *Checker {
	st := gobreaker.Settings{
		Name:        "ngo-service",
		MaxRequests: 1,                // em half-open, deixa passar 1 requisição de teste
		Interval:    60 * time.Second, // zera contadores em estado fechado
		Timeout:     15 * time.Second, // tempo em aberto antes de testar de novo
		ReadyToTrip: func(c gobreaker.Counts) bool { return c.ConsecutiveFailures >= 5 },
		OnStateChange: func(name string, from, to gobreaker.State) {
			log.Warn("circuit breaker mudou de estado", "breaker", name, "from", from.String(), "to", to.String())
		},
	}
	return &Checker{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: timeout},
		cb:      gobreaker.NewCircuitBreaker[bool](st),
		cache:   cache,
	}
}

// statusError indica uma resposta HTTP inesperada do ngo-service.
type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("ngo-service respondeu %d", e.code) }

// Exists: (true,nil) existe; (false,nil) não existe; (_,err) não foi possível verificar.
// Cada salto (Redis, ngo-service) é registrado no Server-Timing da requisição.
func (c *Checker) Exists(ctx context.Context, id int64) (bool, error) {
	if c.cache != nil {
		start := time.Now()
		ok, err := c.cache.GetNGOExists(ctx, id)
		switch {
		case err != nil:
			timing.Track(ctx, "redis", "ngo-cache-error", start)
		case ok:
			timing.Track(ctx, "redis", "ngo-cache-hit", start)
			return true, nil
		default:
			timing.Track(ctx, "redis", "ngo-cache-miss", start)
		}
	}

	start := time.Now()
	exists, err := c.cb.Execute(func() (bool, error) { return c.fetch(ctx, id) })
	timing.Track(ctx, "ngo", describe(exists, err), start)
	if err != nil {
		return false, err
	}
	if exists && c.cache != nil {
		start := time.Now()
		if err := c.cache.SetNGOExists(ctx, id); err == nil {
			timing.Track(ctx, "redis", "ngo-cache-store", start)
		}
	}
	return exists, nil
}

func describe(exists bool, err error) string {
	var se statusError
	switch {
	case errors.Is(err, gobreaker.ErrOpenState), errors.Is(err, gobreaker.ErrTooManyRequests):
		return "circuit-open"
	case errors.As(err, &se):
		return fmt.Sprintf("http-%d", se.code)
	case err != nil:
		return "error"
	case exists:
		return "http-200"
	default:
		return "http-404"
	}
}

func (c *Checker) fetch(ctx context.Context, id int64) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/ngos/%d", c.baseURL, id), nil)
	if err != nil {
		return false, err
	}
	if rid := httpx.RequestIDFrom(ctx); rid != "" {
		req.Header.Set("X-Request-ID", rid)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil // resposta válida: não conta como falha no breaker
	default:
		return false, statusError{code: resp.StatusCode}
	}
}
