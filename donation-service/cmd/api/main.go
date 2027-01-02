// Comando api: servidor HTTP do donation-service (+ relay do outbox).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric"

	"donation-service/internal/cache"
	"donation-service/internal/config"
	"donation-service/internal/donation"
	"donation-service/internal/httpx"
	"donation-service/internal/logging"
	"donation-service/internal/ngo"
	"donation-service/internal/outbox"
	"donation-service/internal/queue"
	"donation-service/internal/telemetry"
)

// version é preenchida no build (-ldflags "-X main.version=...") — vira service.version.
var version = "dev"

func main() {
	_ = godotenv.Load()
	if err := run(); err != nil {
		slog.Error("donation-service encerrado com erro", "error", err.Error())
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

	// --- OpenTelemetry (no-op sem OTEL_EXPORTER_OTLP_ENDPOINT) ---
	otelProviders, err := telemetry.Setup(ctx, "donation-service", version)
	if err != nil {
		return fmt.Errorf("configurar OpenTelemetry: %w", err)
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelProviders.Shutdown(flushCtx) // exporta spans/métricas/logs pendentes
	}()

	log := logging.New("donation-service", cfg.LogLevel, otelProviders.LogHandler)
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL é obrigatória")
	}
	if otelProviders.Enabled {
		log.Info("OpenTelemetry habilitado", "endpoint", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	}

	// --- PostgreSQL ---
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("DATABASE_URL inválida: %w", err)
	}
	poolCfg.MaxConns = cfg.DBMaxConns
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.ConnConfig.ConnectTimeout = 3 * time.Second
	poolCfg.ConnConfig.Tracer = otelpgx.NewTracer() // um span por query (com o SQL)
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("criar pool do PostgreSQL: %w", err)
	}
	defer pool.Close()
	store := &donation.PostgresStore{Pool: pool}

	// Não derruba o processo se o banco ainda não estiver pronto: o /readyz reporta.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	if err := pool.Ping(pingCtx); err != nil {
		log.Warn("PostgreSQL indisponível na inicialização", "error", err.Error())
	} else {
		log.Info("conectado ao PostgreSQL")
	}
	cancel()

	metrics := telemetry.NewMetrics()
	metrics.PrimeAPI(ctx)
	handler := &donation.Handler{Store: store, Log: log, Metrics: metrics}

	// Gauges do outbox: backlog crescendo/envelhecendo = SQS ou relay com problema (alerta na Fase 6).
	if _, err := telemetry.Meter.Int64ObservableGauge("outbox.pending",
		metric.WithDescription("Eventos aguardando publicação no SQS"), metric.WithUnit("{event}"),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			pending, _, err := store.OutboxStats(ctx)
			if err == nil {
				o.Observe(pending)
			}
			return nil
		})); err != nil {
		return err
	}
	if _, err := telemetry.Meter.Float64ObservableGauge("outbox.oldest_pending_age",
		metric.WithDescription("Idade do evento pendente mais antigo"), metric.WithUnit("s"),
		metric.WithFloat64Callback(func(ctx context.Context, o metric.Float64Observer) error {
			_, oldest, err := store.OutboxStats(ctx)
			if err == nil {
				o.Observe(oldest)
			}
			return nil
		})); err != nil {
		return err
	}

	// --- Redis (opcional) ---
	var rdb *cache.Redis
	if cfg.RedisURL != "" {
		rdb, err = cache.New(cfg.RedisURL, cfg.IdempotencyTTL)
		if err != nil {
			return err
		}
		defer rdb.Close()
		if err := rdb.Ping(ctx); err != nil {
			log.Warn("Redis indisponível na inicialização; operando em modo degradado", "error", err.Error())
		}
		handler.Idempotency = rdb
		handler.Processed = rdb
		log.Info("cache Redis habilitado (idempotência, ONGs e rastreio do worker)")
	} else {
		log.Warn("REDIS_URL não definida: idempotência apenas via banco")
	}

	// --- Validação de ONG (opcional) ---
	if cfg.NGOServiceURL != "" {
		var ngoCache ngo.ExistsCache
		if rdb != nil {
			ngoCache = rdb
		}
		handler.NGOs = ngo.NewChecker(cfg.NGOServiceURL, cfg.NGOTimeout, ngoCache, log)
		log.Info("validação de ONG habilitada", "ngo_service_url", cfg.NGOServiceURL)
	} else {
		log.Warn("NGO_SERVICE_URL não definida: ngo_id não será validado")
	}

	// --- Relay do outbox -> SQS ---
	relayCtx, stopRelay := context.WithCancel(context.Background())
	relayDone := make(chan struct{})
	switch {
	case !cfg.OutboxEnabled:
		log.Warn("relay do outbox desativado (OUTBOX_RELAY_ENABLED=false)")
		close(relayDone)
	case cfg.SQSQueueURL == "":
		log.Warn("AWS_SQS_URL não definida: eventos ficarão pendentes no outbox")
		close(relayDone)
	default:
		sqsClient, err := queue.NewSQSClient(ctx, cfg.AWSRegion)
		if err != nil {
			stopRelay()
			return err
		}
		relay := outbox.NewRelay(pool, &queue.SQSPublisher{Client: sqsClient, QueueURL: cfg.SQSQueueURL},
			log, cfg.OutboxInterval, cfg.OutboxBatchSize)
		relay.Metrics = metrics
		handler.OnCreated = relay.Notify
		go func() {
			defer close(relayDone)
			relay.Run(relayCtx)
		}()
	}

	// --- HTTP ---
	var shuttingDown atomic.Bool
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "donation-service"})
	}
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if shuttingDown.Load() {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "shutting_down"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := store.Ping(ctx); err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "down"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready", "database": "up"})
	})
	// /status: visão informativa das dependências (usada pelo painel do front-end).
	// Diferente do /readyz, sempre responde 200 e não afeta o balanceamento.
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		body := map[string]any{"service": "donation-service", "database": "up", "redis": "disabled"}
		if err := store.Ping(ctx); err != nil {
			body["database"] = "down"
		} else if pending, oldest, err := store.OutboxStats(ctx); err == nil {
			body["outbox"] = map[string]any{"pending": pending, "oldest_pending_seconds": oldest}
		}
		if rdb != nil {
			body["redis"] = "up"
			if err := rdb.Ping(ctx); err != nil {
				body["redis"] = "down"
			}
		}
		httpx.WriteJSON(w, http.StatusOK, body)
	})
	handler.Register(mux)

	srv := &http.Server{
		Addr: ":" + cfg.Port,
		// otelhttp por fora: span e métricas HTTP (http.server.request.duration = base dos SLIs)
		Handler: otelhttp.NewHandler(httpx.Middleware(log, mux), "donation-service",
			otelhttp.WithFilter(func(r *http.Request) bool { return !httpx.IsQuiet(r.URL.Path) })),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	srvErr := make(chan error, 1)
	go func() {
		log.Info("donation-service rodando", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			srvErr <- err
		}
		close(srvErr)
	}()

	select {
	case <-ctx.Done():
	case err := <-srvErr:
		stopRelay()
		<-relayDone
		return fmt.Errorf("servidor HTTP: %w", err)
	}

	// --- Graceful shutdown ---
	log.Info("sinal de desligamento recebido; drenando requisições")
	shuttingDown.Store(true)
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("erro no shutdown do servidor HTTP", "error", err.Error())
	}
	stopRelay()
	<-relayDone
	log.Info("donation-service finalizado")
	return nil
}
