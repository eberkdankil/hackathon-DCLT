package timing

import (
	"context"
	"testing"
	"time"
)

func TestHeader(t *testing.T) {
	ctx, rec := NewContext(context.Background())
	rec.Add("redis", "idempotency-miss", 420*time.Microsecond)
	rec.Add("postgres", `tx"; injetado`, 3100*time.Microsecond)

	got := rec.Header()
	want := `redis;desc="idempotency-miss";dur=0.42, postgres;desc="txinjetado";dur=3.10`
	if got != want {
		t.Errorf("Header()\n got: %s\nwant: %s", got, want)
	}

	Track(ctx, "ngo", "http-200", time.Now())
	if e := rec.Entries(); len(e) != 3 || e[2].Name != "ngo" || e[2].Desc != "http-200" {
		t.Errorf("Track não registrou a entrada: %+v", e)
	}
}

func TestTrackWithoutRecorderIsNoop(t *testing.T) {
	Track(context.Background(), "redis", "x", time.Now()) // não deve entrar em pânico
	if From(context.Background()) != nil {
		t.Error("contexto sem recorder deveria devolver nil")
	}
}
