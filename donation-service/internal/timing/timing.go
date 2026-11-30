// Package timing registra os saltos internos de uma requisição (Redis, ngo-service,
// PostgreSQL...) e os expõe no header padrão Server-Timing.
//
// Formato: Server-Timing: redis;desc="idempotency-miss";dur=0.42, postgres;desc="tx-donation-outbox";dur=3.10
// O front-end usa esse header para desenhar a conversa entre os microsserviços.
package timing

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	Name string
	Desc string
	Dur  time.Duration
}

type Recorder struct {
	mu      sync.Mutex
	entries []Entry
}

type ctxKey struct{}

// NewContext devolve um contexto com um Recorder novo.
func NewContext(ctx context.Context) (context.Context, *Recorder) {
	r := &Recorder{}
	return context.WithValue(ctx, ctxKey{}, r), r
}

// From devolve o Recorder do contexto (ou nil).
func From(ctx context.Context) *Recorder {
	r, _ := ctx.Value(ctxKey{}).(*Recorder)
	return r
}

// Track registra um salto que começou em start. Seguro com contexto sem Recorder.
func Track(ctx context.Context, name, desc string, start time.Time) {
	if r := From(ctx); r != nil {
		r.Add(name, desc, time.Since(start))
	}
}

func (r *Recorder) Add(name, desc string, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, Entry{Name: name, Desc: desc, Dur: d})
}

func (r *Recorder) Entries() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Entry(nil), r.entries...)
}

// Header formata as entradas no padrão Server-Timing (vazio se não houver nenhuma).
func (r *Recorder) Header() string {
	entries := r.Entries()
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, fmt.Sprintf(`%s;desc="%s";dur=%.2f`,
			sanitize(e.Name), sanitize(e.Desc), float64(e.Dur.Microseconds())/1000))
	}
	return strings.Join(parts, ", ")
}

// sanitize mantém só caracteres seguros para o header (tokens ASCII simples).
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return -1
		}
	}, s)
}
