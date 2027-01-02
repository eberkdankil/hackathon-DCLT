// Package outbox implementa o relay do Transactional Outbox: lê eventos pendentes
// da tabela donation_outbox e os publica no broker (SQS) com retry e backoff.
//
// Garantia: at-least-once. Se o processo cair entre publicar e marcar como publicado,
// o evento será reenviado — consumidores devem deduplicar por event_id.
package outbox

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"donation-service/internal/telemetry"
)

const (
	publishTimeout = 10 * time.Second
	drainTimeout   = 5 * time.Second
	maxBackoff     = 5 * time.Minute
	maxErrorLen    = 1000
)

type Message struct {
	ID        int64
	EventID   string
	EventType string
	Payload   []byte
	Attempts  int
	// TraceContext: contexto W3C da requisição que criou o evento (gravado no outbox).
	TraceContext map[string]string
	// PublishContext: contexto do span de publicação — vai nos atributos da mensagem SQS
	// para o worker continuar o mesmo trace.
	PublishContext map[string]string
}

// Publisher publica um lote. failed mapeia Message.ID -> erro das mensagens que falharam;
// err != nil significa que o lote inteiro falhou.
type Publisher interface {
	PublishBatch(ctx context.Context, msgs []Message) (failed map[int64]error, err error)
}

type Relay struct {
	pool      *pgxpool.Pool
	pub       Publisher
	log       *slog.Logger
	interval  time.Duration
	batchSize int
	wake      chan struct{}
	Metrics   *telemetry.Metrics
}

var tracer = otel.Tracer("donation-service/outbox")

func NewRelay(pool *pgxpool.Pool, pub Publisher, log *slog.Logger, interval time.Duration, batchSize int) *Relay {
	return &Relay{
		pool:      pool,
		pub:       pub,
		log:       log.With("component", "outbox-relay"),
		interval:  interval,
		batchSize: batchSize,
		wake:      make(chan struct{}, 1),
		Metrics:   telemetry.NewMetrics(),
	}
}

// Notify acorda o relay imediatamente (chamado após criar uma doação). Não bloqueia.
func (r *Relay) Notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Run processa o outbox até ctx ser cancelado; então faz um último flush curto.
// Várias réplicas podem rodar em paralelo (FOR UPDATE SKIP LOCKED).
func (r *Relay) Run(ctx context.Context) {
	r.log.Info("relay do outbox iniciado", "interval", r.interval.String(), "batch_size", r.batchSize)
	t := time.NewTicker(r.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			drainCtx, cancel := context.WithTimeout(context.Background(), drainTimeout)
			r.flush(drainCtx)
			cancel()
			r.log.Info("relay do outbox finalizado")
			return
		case <-t.C:
		case <-r.wake:
		}
		r.flush(ctx)
	}
}

func (r *Relay) flush(ctx context.Context) {
	for {
		n, err := r.processBatch(ctx)
		if err != nil {
			if ctx.Err() == nil {
				r.log.Error("erro ao processar lote do outbox", "error", err.Error())
			}
			return
		}
		if n < r.batchSize {
			return
		}
	}
}

func (r *Relay) processBatch(ctx context.Context) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx,
		`SELECT id, event_id::text, event_type, payload::text, attempts, COALESCE(trace_context::text, '{}')
		 FROM donation_outbox
		 WHERE published_at IS NULL AND next_attempt_at <= now()
		 ORDER BY id
		 LIMIT $1
		 FOR UPDATE SKIP LOCKED`, r.batchSize)
	if err != nil {
		return 0, err
	}
	msgs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Message, error) {
		var m Message
		var payload, traceCtx string
		err := row.Scan(&m.ID, &m.EventID, &m.EventType, &payload, &m.Attempts, &traceCtx)
		m.Payload = []byte(payload)
		_ = json.Unmarshal([]byte(traceCtx), &m.TraceContext) // contexto ausente/inválido: trace novo
		return m, err
	})
	if err != nil {
		return 0, err
	}
	if len(msgs) == 0 {
		return 0, tx.Commit(ctx)
	}

	// Um span de publicação por evento, filho da requisição que criou a doação: no Tempo,
	// o trace mostra HTTP → Postgres → (assíncrono) publish → process no worker.
	spans := make([]trace.Span, len(msgs))
	for i := range msgs {
		parent := telemetry.Extract(context.Background(), msgs[i].TraceContext)
		spanCtx, span := tracer.Start(parent, "outbox publish "+msgs[i].EventType,
			trace.WithSpanKind(trace.SpanKindProducer),
			trace.WithAttributes(
				attribute.String("messaging.system", "aws_sqs"),
				attribute.String("messaging.operation.type", "publish"),
				attribute.String("event.id", msgs[i].EventID),
				attribute.Int("outbox.attempt", msgs[i].Attempts+1),
			))
		msgs[i].PublishContext = telemetry.Inject(spanCtx)
		spans[i] = span
	}

	pubCtx, cancel := context.WithTimeout(ctx, publishTimeout)
	failed, batchErr := r.pub.PublishBatch(pubCtx, msgs)
	cancel()

	published := make([]int64, 0, len(msgs))
	for i, m := range msgs {
		ferr := batchErr
		if ferr == nil {
			ferr = failed[m.ID]
		}
		if ferr == nil {
			r.Metrics.OutboxPublish.Add(ctx, 1, metric.WithAttributes(attribute.String("result", "ok")))
			spans[i].End()
			published = append(published, m.ID)
			continue
		}
		r.Metrics.OutboxPublish.Add(ctx, 1, metric.WithAttributes(attribute.String("result", "error")))
		spans[i].RecordError(ferr)
		spans[i].SetStatus(codes.Error, "falha ao publicar no SQS")
		spans[i].End()
		delay := Backoff(m.Attempts + 1)
		r.log.Warn("falha ao publicar evento; nova tentativa agendada",
			"outbox_id", m.ID, "event_id", m.EventID, "attempt", m.Attempts+1,
			"retry_in", delay.String(), "error", ferr.Error())
		if _, err := tx.Exec(ctx,
			`UPDATE donation_outbox
			 SET attempts = attempts + 1, last_error = $2, next_attempt_at = now() + make_interval(secs => $3)
			 WHERE id = $1`,
			m.ID, truncate(ferr.Error(), maxErrorLen), delay.Seconds()); err != nil {
			return 0, err
		}
	}

	if len(published) > 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE donation_outbox SET published_at = now() WHERE id = ANY($1)`, published); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if len(published) > 0 {
		r.log.Debug("eventos publicados", "count", len(published))
	}
	return len(msgs), nil
}

// Backoff exponencial por tentativa: 1s, 2s, 4s, ... limitado a 5 minutos.
func Backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 20 {
		return maxBackoff
	}
	d := time.Second << (attempt - 1)
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
