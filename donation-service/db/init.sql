-- Schema do donation-service. Idempotente: pode ser reaplicado em bancos existentes.

CREATE TABLE IF NOT EXISTS donations (
    id SERIAL PRIMARY KEY,
    ngo_id INT NOT NULL,
    amount NUMERIC(10, 2) NOT NULL,
    donor_name VARCHAR(100) NOT NULL,
    status VARCHAR(20) NOT NULL, -- Ex: APPROVED, PENDING
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Fase 1: idempotência (Idempotency-Key) e consultas por ONG
ALTER TABLE donations ADD COLUMN IF NOT EXISTS idempotency_key VARCHAR(100);
CREATE UNIQUE INDEX IF NOT EXISTS ux_donations_idempotency_key ON donations (idempotency_key);
CREATE INDEX IF NOT EXISTS idx_donations_ngo_id ON donations (ngo_id);

-- Fase 1: Transactional Outbox — eventos gravados na mesma transação da doação
-- e publicados no SQS pelo relay (at-least-once).
CREATE TABLE IF NOT EXISTS donation_outbox (
    id BIGSERIAL PRIMARY KEY,
    event_id UUID NOT NULL UNIQUE,
    event_type VARCHAR(50) NOT NULL,
    payload JSONB NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    last_error TEXT,
    next_attempt_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    published_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX IF NOT EXISTS idx_donation_outbox_pending
    ON donation_outbox (next_attempt_at, id)
    WHERE published_at IS NULL;

-- Front-end: rastrear o evento de uma doação (GET /donations/{id}/events)
ALTER TABLE donation_outbox ADD COLUMN IF NOT EXISTS donation_id BIGINT;
UPDATE donation_outbox SET donation_id = (payload->'donation'->>'id')::bigint WHERE donation_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_donation_outbox_donation_id ON donation_outbox (donation_id);

-- Observabilidade: contexto W3C do trace da requisição que criou o evento. O relay o usa
-- para que publicação e consumo apareçam no mesmo trace (Grafana Tempo).
ALTER TABLE donation_outbox ADD COLUMN IF NOT EXISTS trace_context JSONB;
