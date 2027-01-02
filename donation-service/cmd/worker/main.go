// Comando worker: consome eventos de doação do SQS e envia notificações.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"donation-service/internal/cache"
	"donation-service/internal/config"
	"donation-service/internal/httpx"
	"donation-service/internal/logging"
	"donation-service/internal/notification"
	"donation-service/internal/queue"
	"donation-service/internal/telemetry"
)

var version = "dev"

func main() {
	_ = godotenv.Load()
	if err := run(); err != nil {
		slog.Error("donation-worker encerrado com erro", "error", err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	otelProviders, err := telemetry.Setup(ctx, "donation-worker", version)
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelProviders.Shutdown(flushCtx)
	}()

	log := logging.New("donation-worker", cfg.LogLevel, otelProviders.LogHandler)
	if cfg.SQSQueueURL == "" {
		return errors.New("AWS_SQS_URL é obrigatória")
	}

	client, err := queue.NewSQSClient(ctx, cfg.AWSRegion)
	if err != nil {
		return err
	}

	metrics := telemetry.NewMetrics()
	metrics.PrimeWorker(ctx)
	w := &notification.Worker{Client: client, QueueURL: cfg.SQSQueueURL, RetryBase: cfg.WorkerRetryBase,
		Log: log, Metrics: metrics}
	if cfg.RedisURL != "" {
		rdb, err := cache.New(cfg.RedisURL, cfg.IdempotencyTTL)
		if err != nil {
			return err
		}
		defer rdb.Close()
		w.Dedup = rdb
	}

	// Health endpoint para liveness probe.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(rw http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(rw, http.StatusOK, map[string]string{"status": "ok", "service": "donation-worker"})
	})
	srv := &http.Server{Addr: ":" + cfg.WorkerHealthPort, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("servidor de health falhou", "error", err.Error())
		}
	}()

	w.Run(ctx)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return nil
}
