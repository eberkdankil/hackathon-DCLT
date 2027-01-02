package donation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"donation-service/internal/idgen"
	"donation-service/internal/telemetry"
)

const selectCols = "id, ngo_id, amount::text, donor_name, status, created_at"

// PostgresStore implementa Store com PostgreSQL (pgx v5).
type PostgresStore struct {
	Pool *pgxpool.Pool
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDonation(row rowScanner) (Donation, error) {
	var d Donation
	var amount string
	err := row.Scan(&d.ID, &d.NgoID, &amount, &d.DonorName, &d.Status, &d.CreatedAt)
	d.Amount = json.Number(amount)
	return d, err
}

func (s *PostgresStore) Create(ctx context.Context, req CreateRequest, key string) (Donation, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Donation{}, false, fmt.Errorf("iniciar transação: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op após Commit

	var keyArg any
	if key != "" {
		keyArg = key
	}

	d, err := scanDonation(tx.QueryRow(ctx,
		`INSERT INTO donations (ngo_id, amount, donor_name, status, idempotency_key)
		 VALUES ($1, $2::numeric, $3, $4, $5)
		 ON CONFLICT (idempotency_key) DO NOTHING
		 RETURNING `+selectCols,
		req.NgoID, req.Amount.String(), req.DonorName, StatusApproved, keyArg))

	if errors.Is(err, pgx.ErrNoRows) {
		// Conflito: a chave já foi usada. Devolve a doação original.
		existing, err := scanDonation(tx.QueryRow(ctx,
			`SELECT `+selectCols+` FROM donations WHERE idempotency_key = $1`, key))
		if err != nil {
			return Donation{}, false, fmt.Errorf("buscar doação por idempotency_key: %w", err)
		}
		return existing, false, nil
	}
	if err != nil {
		return Donation{}, false, fmt.Errorf("inserir doação: %w", err)
	}

	evt := Event{
		EventID:    idgen.NewUUID(),
		EventType:  EventDonationCreated,
		OccurredAt: d.CreatedAt,
		Donation:   d,
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return Donation{}, false, fmt.Errorf("serializar evento: %w", err)
	}
	// O contexto do trace vai junto com o evento: o relay (assíncrono) continua o mesmo trace.
	traceCtx, err := json.Marshal(telemetry.Inject(ctx))
	if err != nil {
		return Donation{}, false, fmt.Errorf("serializar contexto de trace: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO donation_outbox (event_id, event_type, payload, donation_id, trace_context)
		 VALUES ($1::uuid, $2, $3::jsonb, $4, $5::jsonb)`,
		evt.EventID, evt.EventType, string(payload), d.ID, string(traceCtx)); err != nil {
		return Donation{}, false, fmt.Errorf("inserir outbox: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Donation{}, false, fmt.Errorf("commit: %w", err)
	}
	return d, true, nil
}

func (s *PostgresStore) Get(ctx context.Context, id int64) (Donation, error) {
	d, err := scanDonation(s.Pool.QueryRow(ctx, `SELECT `+selectCols+` FROM donations WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Donation{}, ErrNotFound
	}
	return d, err
}

func (s *PostgresStore) List(ctx context.Context, limit int, beforeID int64) ([]Donation, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+selectCols+` FROM donations
		 WHERE ($1::bigint = 0 OR id < $1)
		 ORDER BY id DESC LIMIT $2`, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Donation, error) {
		return scanDonation(row)
	})
}

func (s *PostgresStore) GetEvent(ctx context.Context, donationID int64) (EventStatus, error) {
	var e EventStatus
	err := s.Pool.QueryRow(ctx,
		`SELECT donation_id, event_id::text, event_type, created_at, published_at, attempts, last_error
		 FROM donation_outbox WHERE donation_id = $1 ORDER BY id LIMIT 1`, donationID).
		Scan(&e.DonationID, &e.EventID, &e.EventType, &e.CreatedAt, &e.PublishedAt, &e.Attempts, &e.LastError)
	if errors.Is(err, pgx.ErrNoRows) {
		return EventStatus{}, ErrNotFound
	}
	return e, err
}

// OutboxStats devolve quantos eventos aguardam publicação e a idade do mais antigo.
// Backlog crescendo = SQS indisponível ou relay parado.
func (s *PostgresStore) OutboxStats(ctx context.Context) (pending int64, oldestSeconds float64, err error) {
	err = s.Pool.QueryRow(ctx,
		`SELECT count(*), COALESCE(EXTRACT(EPOCH FROM now() - min(created_at)), 0)::float8
		 FROM donation_outbox WHERE published_at IS NULL`).Scan(&pending, &oldestSeconds)
	return pending, oldestSeconds, err
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.Pool.Ping(ctx)
}
