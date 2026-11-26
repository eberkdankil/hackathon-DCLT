package ngo

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func server(status int, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
	}))
}

func TestExists(t *testing.T) {
	var hits atomic.Int32
	ok := server(http.StatusOK, &hits)
	defer ok.Close()
	notFound := server(http.StatusNotFound, &hits)
	defer notFound.Close()

	if exists, err := NewChecker(ok.URL, time.Second, nil, discard).Exists(context.Background(), 1); err != nil || !exists {
		t.Errorf("200: exists=%v err=%v", exists, err)
	}
	if exists, err := NewChecker(notFound.URL, time.Second, nil, discard).Exists(context.Background(), 1); err != nil || exists {
		t.Errorf("404: exists=%v err=%v", exists, err)
	}
}

func TestCircuitBreakerOpens(t *testing.T) {
	var hits atomic.Int32
	failing := server(http.StatusInternalServerError, &hits)
	defer failing.Close()

	c := NewChecker(failing.URL, time.Second, nil, discard)
	for i := 0; i < 5; i++ {
		if _, err := c.Exists(context.Background(), 1); err == nil {
			t.Fatal("esperava erro com 500")
		}
	}
	// Circuito aberto: a próxima chamada falha sem tocar no servidor.
	before := hits.Load()
	if _, err := c.Exists(context.Background(), 1); err == nil {
		t.Fatal("esperava erro com circuito aberto")
	}
	if hits.Load() != before {
		t.Error("com circuito aberto o ngo-service não deveria ser chamado")
	}
}

type memCache struct{ m map[int64]bool }

func (c *memCache) GetNGOExists(_ context.Context, id int64) (bool, error) { return c.m[id], nil }
func (c *memCache) SetNGOExists(_ context.Context, id int64) error         { c.m[id] = true; return nil }

func TestPositiveResultIsCached(t *testing.T) {
	var hits atomic.Int32
	ok := server(http.StatusOK, &hits)
	defer ok.Close()

	c := NewChecker(ok.URL, time.Second, &memCache{m: map[int64]bool{}}, discard)
	for i := 0; i < 3; i++ {
		if exists, _ := c.Exists(context.Background(), 42); !exists {
			t.Fatal("esperava exists=true")
		}
	}
	if hits.Load() != 1 {
		t.Errorf("ngo-service chamado %d vezes, esperado 1 (cache)", hits.Load())
	}
}
