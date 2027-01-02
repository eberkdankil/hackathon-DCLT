// Package cache implementa os caches baseados em Redis (ElastiCache):
// idempotência de doações, existência de ONGs e deduplicação de eventos no worker.
// Todas as operações têm timeout curto: Redis fora do ar degrada, não derruba.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"

	"donation-service/internal/donation"
)

const (
	opTimeout       = 300 * time.Millisecond
	ngoExistsTTL    = 10 * time.Minute
	processedTTL    = 24 * time.Hour
	keyIdempotency  = "donation:idem:"
	keyNGOExists    = "donation:ngo-exists:"
	keyEventHandled = "donation:event-processed:"
)

type Redis struct {
	Client         *redis.Client
	IdempotencyTTL time.Duration
}

func New(url string, idempotencyTTL time.Duration) (*Redis, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("REDIS_URL inválida: %w", err)
	}
	opt.DialTimeout = 500 * time.Millisecond
	opt.ReadTimeout = opTimeout
	opt.WriteTimeout = opTimeout
	opt.MaxRetries = 1
	client := redis.NewClient(opt)
	// spans e métricas de cada comando Redis
	if err := redisotel.InstrumentTracing(client); err != nil {
		return nil, err
	}
	if err := redisotel.InstrumentMetrics(client); err != nil {
		return nil, err
	}
	return &Redis{Client: client, IdempotencyTTL: idempotencyTTL}, nil
}

func (r *Redis) Close() error { return r.Client.Close() }

func (r *Redis) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return r.Client.Ping(ctx).Err()
}

// --- donation.IdempotencyCache ---

func (r *Redis) Get(ctx context.Context, key string) (*donation.Donation, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	b, err := r.Client.Get(ctx, keyIdempotency+key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d donation.Donation
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *Redis) Set(ctx context.Context, key string, d donation.Donation) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return r.Client.Set(ctx, keyIdempotency+key, b, r.IdempotencyTTL).Err()
}

// --- ngo.ExistsCache ---

func (r *Redis) GetNGOExists(ctx context.Context, id int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	err := r.Client.Get(ctx, keyNGOExists+strconv.FormatInt(id, 10)).Err()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	return err == nil, err
}

func (r *Redis) SetNGOExists(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return r.Client.Set(ctx, keyNGOExists+strconv.FormatInt(id, 10), "1", ngoExistsTTL).Err()
}

// --- notification.Deduper ---

// MarkProcessed devolve true se for a primeira vez que o evento é visto.
// O valor guardado é o instante do processamento (lido por ProcessedAt).
func (r *Redis) MarkProcessed(ctx context.Context, eventID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return r.Client.SetNX(ctx, keyEventHandled+eventID, now, processedTTL).Result()
}

// --- donation.ProcessedLookup ---

// ProcessedAt devolve quando o worker processou o evento (nil se ainda não processou).
func (r *Redis) ProcessedAt(ctx context.Context, eventID string) (*time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	v, err := r.Client.Get(ctx, keyEventHandled+eventID).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return nil, nil // valor legado ("1"): processado, horário desconhecido
	}
	return &t, nil
}
