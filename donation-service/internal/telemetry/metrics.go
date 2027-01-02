package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Métricas de negócio e do fluxo assíncrono do donation-service. Com o provider global
// no-op (sem coletor), todas viram no-op.
type Metrics struct {
	DonationsCreated  metric.Int64Counter   // doações novas, por resultado da validação de ONG
	DonationAmount    metric.Float64Counter // valor arrecadado (R$)
	IdempotentReplays metric.Int64Counter   // repetições reconhecidas pela Idempotency-Key
	OutboxPublish     metric.Int64Counter   // tentativas de publicação no SQS, por resultado
	WorkerEvents      metric.Int64Counter   // eventos consumidos pelo worker, por resultado
}

var Meter = otel.Meter("donation-service")

func NewMetrics() *Metrics {
	m := &Metrics{}
	m.DonationsCreated, _ = Meter.Int64Counter("donations.created",
		metric.WithDescription("Doações registradas"), metric.WithUnit("{donation}"))
	m.DonationAmount, _ = Meter.Float64Counter("donations.amount",
		metric.WithDescription("Valor doado em reais"), metric.WithUnit("{BRL}"))
	m.IdempotentReplays, _ = Meter.Int64Counter("donations.idempotent_replays",
		metric.WithDescription("Requisições repetidas devolvidas sem nova gravação"), metric.WithUnit("{request}"))
	m.OutboxPublish, _ = Meter.Int64Counter("outbox.publish",
		metric.WithDescription("Tentativas de publicar eventos do outbox no SQS"), metric.WithUnit("{event}"))
	m.WorkerEvents, _ = Meter.Int64Counter("worker.events",
		metric.WithDescription("Eventos processados pelo worker"), metric.WithUnit("{event}"))
	return m
}

// PrimeAPI exporta as séries do processo da API valendo 0 antes do primeiro evento.
// Sem isso o contador nasce já com 1 e rate()/increase() perdem esse primeiro evento.
func (m *Metrics) PrimeAPI(ctx context.Context) {
	for _, v := range []string{"ok", "fail-open", "disabled"} {
		m.DonationsCreated.Add(ctx, 0, metric.WithAttributes(attribute.String("ngo_validation", v)))
	}
	m.DonationAmount.Add(ctx, 0)
	for _, v := range []string{"cache", "database"} {
		m.IdempotentReplays.Add(ctx, 0, metric.WithAttributes(attribute.String("source", v)))
	}
	for _, v := range []string{"ok", "error"} {
		m.OutboxPublish.Add(ctx, 0, metric.WithAttributes(attribute.String("result", v)))
	}
}

// PrimeWorker faz o mesmo para o processo do worker.
func (m *Metrics) PrimeWorker(ctx context.Context) {
	for _, v := range []string{"processed", "duplicate", "failed"} {
		m.WorkerEvents.Add(ctx, 0, metric.WithAttributes(attribute.String("result", v)))
	}
}
