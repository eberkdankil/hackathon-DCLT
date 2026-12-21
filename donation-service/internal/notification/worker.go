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

	"donation-service/internal/donation"
)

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
	log := w.Log.With("message_id", aws.ToString(m.MessageId), "receive_count", receiveCount)

	evt, err := ParseEvent([]byte(aws.ToString(m.Body)))
	if err == nil {
		err = w.handle(ctx, log, evt)
	}
	if err != nil {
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

func (w *Worker) handle(ctx context.Context, log *slog.Logger, evt donation.Event) error {
	if w.Dedup != nil {
		first, err := w.Dedup.MarkProcessed(ctx, evt.EventID)
		if err != nil {
			log.Warn("deduplicação indisponível; processando mesmo assim", "error", err.Error())
		} else if !first {
			log.Info("evento duplicado ignorado", "event_id", evt.EventID)
			return nil
		}
	}

	// Simulação do envio de notificação (e-mail/SMS/webhook para a ONG).
	log.Info("notificação de doação enviada",
		"event_id", evt.EventID,
		"donation_id", evt.Donation.ID,
		"ngo_id", evt.Donation.NgoID,
		"amount", evt.Donation.Amount.String(),
	)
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
