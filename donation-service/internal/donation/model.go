// Package donation contém o domínio de doações: modelo, validação, HTTP e persistência.
package donation

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const (
	StatusApproved       = "APPROVED"
	EventDonationCreated = "DonationCreated"
)

var ErrNotFound = errors.New("doação não encontrada")

// Donation é a representação pública de uma doação.
// Amount usa json.Number para nunca passar valores monetários por float.
type Donation struct {
	ID        int64       `json:"id"`
	NgoID     int64       `json:"ngo_id"`
	Amount    json.Number `json:"amount"`
	DonorName string      `json:"donor_name"`
	Status    string      `json:"status"`
	CreatedAt time.Time   `json:"created_at"`
}

// CreateRequest é o payload aceito em POST /donations.
type CreateRequest struct {
	NgoID     int64       `json:"ngo_id"`
	Amount    json.Number `json:"amount"`
	DonorName string      `json:"donor_name"`
}

// Event é a mensagem publicada no SQS (via outbox) quando uma doação é criada.
type Event struct {
	EventID    string    `json:"event_id"`
	EventType  string    `json:"event_type"`
	OccurredAt time.Time `json:"occurred_at"`
	Donation   Donation  `json:"donation"`
}

// EventStatus mostra a jornada assíncrona do evento de uma doação:
// outbox (created_at) -> SQS (published_at) -> worker (processed_at).
type EventStatus struct {
	DonationID     int64      `json:"donation_id"`
	EventID        string     `json:"event_id"`
	EventType      string     `json:"event_type"`
	CreatedAt      time.Time  `json:"created_at"`
	PublishedAt    *time.Time `json:"published_at"`
	Attempts       int        `json:"attempts"`
	LastError      *string    `json:"last_error"`
	ProcessedAt    *time.Time `json:"processed_at"`
	WorkerTracking string     `json:"worker_tracking"` // "redis" ou "unavailable"
}

// Store persiste doações. Create grava a doação e o evento de outbox na mesma transação.
// Se a idempotencyKey já existir, devolve a doação original com created=false.
type Store interface {
	Create(ctx context.Context, req CreateRequest, idempotencyKey string) (d Donation, created bool, err error)
	Get(ctx context.Context, id int64) (Donation, error)
	List(ctx context.Context, limit int, beforeID int64) ([]Donation, error)
	GetEvent(ctx context.Context, donationID int64) (EventStatus, error)
}

// ProcessedLookup informa quando o worker processou um evento (Redis).
type ProcessedLookup interface {
	ProcessedAt(ctx context.Context, eventID string) (*time.Time, error)
}

// IdempotencyCache guarda respostas de requisições com Idempotency-Key (Redis).
type IdempotencyCache interface {
	Get(ctx context.Context, key string) (*Donation, error)
	Set(ctx context.Context, key string, d Donation) error
}

// NGOChecker verifica se uma ONG existe no ngo-service.
// Erro significa "não foi possível verificar" (indisponível, timeout, circuito aberto).
type NGOChecker interface {
	Exists(ctx context.Context, ngoID int64) (bool, error)
}
