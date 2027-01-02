package donation

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"donation-service/internal/httpx"
	"donation-service/internal/telemetry"
	"donation-service/internal/timing"
)

const (
	maxBodyBytes     = 64 << 10
	defaultListLimit = 50
	maxListLimit     = 200
)

// Handler expõe os endpoints HTTP de doações.
type Handler struct {
	Store       Store
	Idempotency IdempotencyCache // opcional (Redis)
	NGOs        NGOChecker       // opcional (ngo-service)
	Processed   ProcessedLookup  // opcional (Redis): rastreia o worker
	OnCreated   func()           // opcional: acorda o relay do outbox
	Metrics     *telemetry.Metrics
	Log         *slog.Logger
}

var defaultMetrics = sync.OnceValue(telemetry.NewMetrics)

func (h *Handler) metrics() *telemetry.Metrics {
	if h.Metrics != nil {
		return h.Metrics
	}
	return defaultMetrics() // instrumentos globais: no-op sem provider configurado
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /donations", h.create)
	mux.HandleFunc("GET /donations", h.list)
	mux.HandleFunc("GET /donations/{id}", h.get)
	mux.HandleFunc("GET /donations/{id}/events", h.events)
}

func (h *Handler) logger(ctx context.Context) *slog.Logger {
	return h.Log.With(append([]any{"request_id", httpx.RequestIDFrom(ctx)}, telemetry.LogAttrs(ctx)...)...)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := h.logger(ctx)

	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key != "" && !ValidIdempotencyKey(key) {
		httpx.WriteError(w, http.StatusBadRequest, "Idempotency-Key inválida (1 a 100 caracteres ASCII visíveis)", nil)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "Payload inválido", nil)
		return
	}
	req.Normalize()
	if errs := req.Validate(); len(errs) > 0 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "Dados inválidos", errs)
		return
	}

	// Caminho rápido: resposta já registrada para esta chave.
	if key != "" && h.Idempotency != nil {
		start := time.Now()
		cached, err := h.Idempotency.Get(ctx, key)
		switch {
		case err != nil:
			timing.Track(ctx, "redis", "idempotency-error", start)
			log.Warn("cache de idempotência indisponível; seguindo com o banco", "error", err.Error())
		case cached != nil:
			timing.Track(ctx, "redis", "idempotency-hit", start)
			h.metrics().IdempotentReplays.Add(ctx, 1, metric.WithAttributes(attribute.String("source", "cache")))
			h.replay(w, req, *cached)
			return
		default:
			timing.Track(ctx, "redis", "idempotency-miss", start)
		}
	}

	validation := "disabled"
	if h.NGOs != nil {
		exists, err := h.NGOs.Exists(ctx, req.NgoID)
		switch {
		case err != nil:
			// Fail-open: o hot path não pode cair porque o ngo-service caiu.
			validation = "fail-open"
			log.Warn("não foi possível validar a ONG; aceitando doação (fail-open)", "ngo_id", req.NgoID, "error", err.Error())
		case !exists:
			httpx.WriteError(w, http.StatusUnprocessableEntity, "Dados inválidos", map[string]string{"ngo_id": "ONG não encontrada"})
			return
		default:
			validation = "ok"
		}
	}

	start := time.Now()
	d, created, err := h.Store.Create(ctx, req, key)
	if err != nil {
		timing.Track(ctx, "postgres", "tx-error", start)
		log.Error("erro ao salvar doação", "error", err.Error())
		httpx.WriteError(w, http.StatusInternalServerError, "Erro interno", nil)
		return
	}
	if created {
		timing.Track(ctx, "postgres", "tx-donation-outbox", start)
	} else {
		timing.Track(ctx, "postgres", "idempotent-replay", start)
	}

	if key != "" && h.Idempotency != nil {
		start := time.Now()
		if err := h.Idempotency.Set(ctx, key, d); err != nil {
			log.Warn("falha ao gravar cache de idempotência", "error", err.Error())
		} else {
			timing.Track(ctx, "redis", "idempotency-store", start)
		}
	}

	if !created {
		h.metrics().IdempotentReplays.Add(ctx, 1, metric.WithAttributes(attribute.String("source", "database")))
		h.replay(w, req, d)
		return
	}

	h.metrics().DonationsCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("ngo_validation", validation)))
	if amount, err := strconv.ParseFloat(d.Amount.String(), 64); err == nil {
		h.metrics().DonationAmount.Add(ctx, amount)
	}
	if h.OnCreated != nil {
		h.OnCreated()
	}
	log.Info("doação criada", "donation_id", d.ID, "ngo_id", d.NgoID)
	httpx.WriteJSON(w, http.StatusCreated, d)
}

// replay devolve a doação original de uma Idempotency-Key já utilizada.
func (h *Handler) replay(w http.ResponseWriter, req CreateRequest, d Donation) {
	if !req.Matches(d) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "Idempotency-Key já utilizada com outro payload", nil)
		return
	}
	w.Header().Set("Idempotent-Replayed", "true")
	httpx.WriteJSON(w, http.StatusCreated, d)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	limit := defaultListLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxListLimit {
			httpx.WriteError(w, http.StatusBadRequest, "limit deve estar entre 1 e 200", nil)
			return
		}
		limit = n
	}

	var before int64
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "before deve ser um id positivo", nil)
			return
		}
		before = n
	}

	start := time.Now()
	items, err := h.Store.List(r.Context(), limit, before)
	timing.Track(r.Context(), "postgres", "select", start)
	if err != nil {
		h.logger(r.Context()).Error("erro ao listar doações", "error", err.Error())
		httpx.WriteError(w, http.StatusInternalServerError, "Erro interno", nil)
		return
	}
	if len(items) == limit {
		w.Header().Set("X-Next-Before", strconv.FormatInt(items[len(items)-1].ID, 10))
	}
	httpx.WriteJSON(w, http.StatusOK, items)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// events mostra o caminho assíncrono do evento da doação (outbox -> SQS -> worker).
func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "id inválido", nil)
		return
	}

	start := time.Now()
	evt, err := h.Store.GetEvent(ctx, id)
	timing.Track(ctx, "postgres", "outbox-lookup", start)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "Evento não encontrado para esta doação", nil)
		return
	}
	if err != nil {
		h.logger(ctx).Error("erro ao buscar evento da doação", "error", err.Error())
		httpx.WriteError(w, http.StatusInternalServerError, "Erro interno", nil)
		return
	}

	evt.WorkerTracking = "unavailable"
	if h.Processed != nil {
		start := time.Now()
		processedAt, err := h.Processed.ProcessedAt(ctx, evt.EventID)
		timing.Track(ctx, "redis", "worker-lookup", start)
		if err == nil {
			evt.ProcessedAt = processedAt
			evt.WorkerTracking = "redis"
		}
	}
	httpx.WriteJSON(w, http.StatusOK, evt)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "id inválido", nil)
		return
	}
	start := time.Now()
	d, err := h.Store.Get(r.Context(), id)
	timing.Track(r.Context(), "postgres", "select", start)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "Doação não encontrada", nil)
		return
	}
	if err != nil {
		h.logger(r.Context()).Error("erro ao buscar doação", "error", err.Error())
		httpx.WriteError(w, http.StatusInternalServerError, "Erro interno", nil)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}
