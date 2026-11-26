package donation

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"donation-service/internal/httpx"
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
	OnCreated   func()           // opcional: acorda o relay do outbox
	Log         *slog.Logger
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /donations", h.create)
	mux.HandleFunc("GET /donations", h.list)
	mux.HandleFunc("GET /donations/{id}", h.get)
}

func (h *Handler) logger(ctx context.Context) *slog.Logger {
	return h.Log.With("request_id", httpx.RequestIDFrom(ctx))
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
		cached, err := h.Idempotency.Get(ctx, key)
		if err != nil {
			log.Warn("cache de idempotência indisponível; seguindo com o banco", "error", err.Error())
		} else if cached != nil {
			h.replay(w, req, *cached)
			return
		}
	}

	if h.NGOs != nil {
		exists, err := h.NGOs.Exists(ctx, req.NgoID)
		switch {
		case err != nil:
			// Fail-open: o hot path não pode cair porque o ngo-service caiu.
			log.Warn("não foi possível validar a ONG; aceitando doação (fail-open)", "ngo_id", req.NgoID, "error", err.Error())
		case !exists:
			httpx.WriteError(w, http.StatusUnprocessableEntity, "Dados inválidos", map[string]string{"ngo_id": "ONG não encontrada"})
			return
		}
	}

	d, created, err := h.Store.Create(ctx, req, key)
	if err != nil {
		log.Error("erro ao salvar doação", "error", err.Error())
		httpx.WriteError(w, http.StatusInternalServerError, "Erro interno", nil)
		return
	}

	if key != "" && h.Idempotency != nil {
		if err := h.Idempotency.Set(ctx, key, d); err != nil {
			log.Warn("falha ao gravar cache de idempotência", "error", err.Error())
		}
	}

	if !created {
		h.replay(w, req, d)
		return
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

	items, err := h.Store.List(r.Context(), limit, before)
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

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		httpx.WriteError(w, http.StatusBadRequest, "id inválido", nil)
		return
	}
	d, err := h.Store.Get(r.Context(), id)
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
