// Package notification consome eventos de doação da fila SQS e envia
// notificações (simuladas) às ONGs. Falhas retornam à fila com backoff;
// após maxReceiveCount tentativas o SQS move a mensagem para a DLQ.
package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"donation-service/internal/donation"
	"donation-service/internal/telemetry"
)

var tracer = otel.Tracer("donation-service/worker")

const (
	processTimeout = 10 * time.Second
	maxRetryDelay  = 15 * time.Minute
)

// Deduper evita processar o mesmo evento duas vezes (entrega at-least-once).
type Deduper interface {
	MarkProcessed(ctx context.Context, eventID string) (first bool, err error)
}

type Worker struct {
	Client    *sqs.Client
	QueueURL  string
	Dedup     Deduper // opcional
	RetryBase time.Duration
	Log       *slog.Logger
	Metrics   *telemetry.Metrics
}

func (w *Worker) Run(ctx context.Context) {
	w.Log.Info("worker de notificações iniciado", "queue_url", w.QueueURL)
	for ctx.Err() == nil {
		out, err := w.Client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:                    aws.String(w.QueueURL),
			MaxNumberOfMessages:         10,
			WaitTimeSeconds:             20, // long polling
			MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameApproximateReceiveCount},
			MessageAttributeNames:       []string{"All"},
		})
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			w.Log.Error("erro ao receber mensagens", "error", err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		for _, m := range out.Messages {
			// Contexto próprio: mensagens já recebidas terminam mesmo durante o shutdown.
			w.process(m)
		}
	}
	w.Log.Info("worker de notificações finalizado")
}

func (w *Worker) process(m types.Message) {
	ctx, cancel := context.WithTimeout(context.Background(), processTimeout)
	defer cancel()

	receiveCount, _ := strconv.Atoi(m.Attributes[string(types.MessageSystemAttributeNameApproximateReceiveCount)])

	// Continua o trace iniciado na requisição HTTP (traceparent nos atributos da mensagem).
	ctx = telemetry.Extract(ctx, TraceCarrier(m.MessageAttributes))
	ctx, span := tracer.Start(ctx, "process "+aws.ToString(attrValue(m.MessageAttributes, "event_type")),
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "aws_sqs"),
			attribute.String("messaging.operation.type", "process"),
			attribute.String("messaging.message.id", aws.ToString(m.MessageId)),
			attribute.Int("messaging.sqs.receive_count", receiveCount),
		))
	defer span.End()

	log := w.Log.With(append([]any{"message_id", aws.ToString(m.MessageId), "receive_count", receiveCount},
		telemetry.LogAttrs(ctx)...)...)

	result := "failed"
	evt, err := ParseEvent([]byte(aws.ToString(m.Body)))
	if err == nil {
		result, err = w.handle(ctx, log, evt)
	}
	w.metrics().WorkerEvents.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha ao processar evento")
		delay := RetryDelay(w.RetryBase, receiveCount)
		log.Warn("falha ao processar mensagem; retornará à fila", "retry_in", delay.String(), "error", err.Error())
		if _, cerr := w.Client.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
			QueueUrl:          aws.String(w.QueueURL),
			ReceiptHandle:     m.ReceiptHandle,
			VisibilityTimeout: visibilitySeconds(delay),
		}); cerr != nil {
			log.Error("falha ao ajustar visibilidade da mensagem", "error", cerr.Error())
		}
		return
	}

	if _, err := w.Client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(w.QueueURL),
		ReceiptHandle: m.ReceiptHandle,
	}); err != nil {
		log.Error("falha ao remover mensagem processada", "error", err.Error())
	}
}

// handle devolve o resultado para métricas: processed | duplicate.
func (w *Worker) handle(ctx context.Context, log *slog.Logger, evt donation.Event) (string, error) {
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.String("event.id", evt.EventID),
		attribute.Int64("donation.id", evt.Donation.ID),
		attribute.Int64("ngo.id", evt.Donation.NgoID),
	)
	if w.Dedup != nil {
		first, err := w.Dedup.MarkProcessed(ctx, evt.EventID)
		if err != nil {
			log.Warn("deduplicação indisponível; processando mesmo assim", "error", err.Error())
		} else if !first {
			log.Info("evento duplicado ignorado", "event_id", evt.EventID)
			return "duplicate", nil
		}
	}

	// Simulação do envio de notificação (e-mail/SMS/webhook para a ONG).
	log.Info("notificação de doação enviada",
		"event_id", evt.EventID,
		"donation_id", evt.Donation.ID,
		"ngo_id", evt.Donation.NgoID,
		"amount", evt.Donation.Amount.String(),
	)
	return "processed", nil
}

var defaultMetrics = telemetry.NewMetrics()

func (w *Worker) metrics() *telemetry.Metrics {
	if w.Metrics != nil {
		return w.Metrics
	}
	return defaultMetrics
}

// TraceCarrier extrai traceparent/tracestate/baggage dos atributos da mensagem SQS.
func TraceCarrier(attrs map[string]types.MessageAttributeValue) map[string]string {
	carrier := map[string]string{}
	for _, k := range []string{"traceparent", "tracestate", "baggage"} {
		if v := attrValue(attrs, k); v != nil {
			carrier[k] = *v
		}
	}
	return carrier
}

func attrValue(attrs map[string]types.MessageAttributeValue, key string) *string {
	if a, ok := attrs[key]; ok && a.StringValue != nil {
		return a.StringValue
	}
	return nil
}

// ParseEvent decodifica e valida um evento DonationCreated.
func ParseEvent(body []byte) (donation.Event, error) {
	var evt donation.Event
	if err := json.Unmarshal(body, &evt); err != nil {
		return evt, fmt.Errorf("mensagem não é um JSON válido: %w", err)
	}
	switch {
	case evt.EventType != donation.EventDonationCreated:
		return evt, fmt.Errorf("event_type desconhecido: %q", evt.EventType)
	case evt.EventID == "":
		return evt, errors.New("event_id ausente")
	case evt.Donation.ID <= 0:
		return evt, errors.New("donation.id ausente")
	}
	return evt, nil
}

// visibilitySeconds converte a espera para o VisibilityTimeout do SQS (0..43200 s).
func visibilitySeconds(d time.Duration) int32 {
	s := int64(d / time.Second)
	switch {
	case s < 0:
		return 0
	case s > 43200:
		return 43200
	default:
		return int32(s) // #nosec G115 -- limitado a 0..43200 acima
	}
}

// RetryDelay cresce linearmente com o número de recebimentos (base * n), até 15 min.
func RetryDelay(base time.Duration, receiveCount int) time.Duration {
	if receiveCount < 1 {
		receiveCount = 1
	}
	d := base * time.Duration(receiveCount)
	if d > maxRetryDelay {
		return maxRetryDelay
	}
	return d
}
