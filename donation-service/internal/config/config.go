// Package config carrega a configuração do serviço a partir de variáveis de ambiente.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port        string
	LogLevel    string
	DatabaseURL string
	DBMaxConns  int32
	RedisURL    string

	NGOServiceURL string
	NGOTimeout    time.Duration

	AWSRegion   string
	SQSQueueURL string

	OutboxEnabled   bool
	OutboxInterval  time.Duration
	OutboxBatchSize int

	IdempotencyTTL  time.Duration
	ShutdownTimeout time.Duration

	WorkerHealthPort string
	WorkerRetryBase  time.Duration
}

func Load() (Config, error) {
	var errs []error
	c := Config{
		Port:             getenv("PORT", "8082"),
		LogLevel:         getenv("LOG_LEVEL", "INFO"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		RedisURL:         os.Getenv("REDIS_URL"),
		NGOServiceURL:    os.Getenv("NGO_SERVICE_URL"),
		AWSRegion:        getenv("AWS_REGION", "us-east-1"),
		SQSQueueURL:      os.Getenv("AWS_SQS_URL"),
		WorkerHealthPort: getenv("WORKER_HEALTH_PORT", "8090"),
	}

	maxConns := getInt("DB_MAX_CONNS", 10, &errs)
	if maxConns < 1 || maxConns > 1000 {
		errs = append(errs, fmt.Errorf("DB_MAX_CONNS deve estar entre 1 e 1000"))
		maxConns = 10
	}
	c.DBMaxConns = int32(maxConns) // #nosec G115 -- faixa validada acima
	c.NGOTimeout = getDuration("NGO_SERVICE_TIMEOUT", 800*time.Millisecond, &errs)
	c.OutboxEnabled = getBool("OUTBOX_RELAY_ENABLED", true, &errs)
	c.OutboxInterval = getDuration("OUTBOX_POLL_INTERVAL", time.Second, &errs)
	c.OutboxBatchSize = getInt("OUTBOX_BATCH_SIZE", 10, &errs)
	c.IdempotencyTTL = getDuration("IDEMPOTENCY_TTL", 24*time.Hour, &errs)
	c.ShutdownTimeout = getDuration("SHUTDOWN_TIMEOUT", 20*time.Second, &errs)
	c.WorkerRetryBase = getDuration("WORKER_RETRY_BASE", 2*time.Second, &errs)

	if c.OutboxBatchSize < 1 || c.OutboxBatchSize > 10 {
		errs = append(errs, fmt.Errorf("OUTBOX_BATCH_SIZE deve estar entre 1 e 10 (limite do SendMessageBatch)"))
	}
	if len(errs) > 0 {
		return c, fmt.Errorf("configuração inválida: %v", errs)
	}
	return c, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getInt(key string, def int, errs *[]error) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
		return def
	}
	return n
}

func getBool(key string, def bool, errs *[]error) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
		return def
	}
	return b
}

func getDuration(key string, def time.Duration, errs *[]error) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
		return def
	}
	return d
}
