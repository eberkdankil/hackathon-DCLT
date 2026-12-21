package donation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// --- fakes ---

type fakeStore struct {
	created     bool
	donation    Donation
	err         error
	createCalls int
	list        []Donation
}

func (f *fakeStore) Create(_ context.Context, req CreateRequest, _ string) (Donation, bool, error) {
	f.createCalls++
	if f.err != nil {
		return Donation{}, false, f.err
	}
	if f.donation.ID == 0 {
		return Donation{ID: 1, NgoID: req.NgoID, Amount: req.Amount, DonorName: req.DonorName, Status: StatusApproved, CreatedAt: time.Now()}, true, nil
	}
	return f.donation, f.created, nil
}

func (f *fakeStore) Get(_ context.Context, id int64) (Donation, error) {
	if id == f.donation.ID {
		return f.donation, nil
	}
	return Donation{}, ErrNotFound
}

func (f *fakeStore) GetEvent(_ context.Context, id int64) (EventStatus, error) {
	if id == f.donation.ID {
		return EventStatus{DonationID: id, EventID: "evt-1", EventType: EventDonationCreated}, nil
	}
	return EventStatus{}, ErrNotFound
}

type fakeProcessed struct{ at *time.Time }

func (f fakeProcessed) ProcessedAt(context.Context, string) (*time.Time, error) { return f.at, nil }

func (f *fakeStore) List(_ context.Context, limit int, _ int64) ([]Donation, error) {
	if len(f.list) > limit {
		return f.list[:limit], nil
	}
	return f.list, nil
}

type fakeCache struct {
	stored map[string]Donation
	err    error
}

func (f *fakeCache) Get(_ context.Context, k string) (*Donation, error) {
	if f.err != nil {
		return nil, f.err
	}
	if d, ok := f.stored[k]; ok {
		return &d, nil
	}
	return nil, nil
}

func (f *fakeCache) Set(_ context.Context, k string, d Donation) error {
	if f.stored == nil {
		f.stored = map[string]Donation{}
	}
	f.stored[k] = d
	return nil
}

type fakeNGOs struct {
	exists bool
	err    error
}

func (f fakeNGOs) Exists(context.Context, int64) (bool, error) { return f.exists, f.err }

// --- helpers ---

func newHandler(s Store) (*Handler, *http.ServeMux) {
	h := &Handler{Store: s, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := http.NewServeMux()
	h.Register(mux)
	return h, mux
}

func do(mux *http.ServeMux, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

const validBody = `{"ngo_id":1,"amount":50.25,"donor_name":"Ana"}`

// --- testes ---

func TestCreateSuccess(t *testing.T) {
	h, mux := newHandler(&fakeStore{})
	notified := false
	h.OnCreated = func() { notified = true }

	rec := do(mux, http.MethodPost, "/donations", validBody, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d, esperado 201: %s", rec.Code, rec.Body)
	}
	var d Donation
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Amount.String() != "50.25" || d.Status != StatusApproved {
		t.Errorf("resposta inesperada: %+v", d)
	}
	if !notified {
		t.Error("relay do outbox não foi notificado")
	}
}

func TestCreateInvalidJSON(t *testing.T) {
	_, mux := newHandler(&fakeStore{})
	rec := do(mux, http.MethodPost, "/donations", `{"ngo_id":`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, esperado 400", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("erro deveria ser JSON, veio %q", ct)
	}
}

func TestCreateValidationError(t *testing.T) {
	store := &fakeStore{}
	_, mux := newHandler(store)
	rec := do(mux, http.MethodPost, "/donations", `{"ngo_id":1,"amount":-10,"donor_name":"Ana"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, esperado 422", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"amount"`) {
		t.Errorf("detalhes deveriam citar amount: %s", rec.Body)
	}
	if store.createCalls != 0 {
		t.Error("não deveria gravar doação inválida")
	}
}

func TestCreateNGONotFound(t *testing.T) {
	h, mux := newHandler(&fakeStore{})
	h.NGOs = fakeNGOs{exists: false}
	rec := do(mux, http.MethodPost, "/donations", validBody, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, esperado 422", rec.Code)
	}
}

func TestCreateNGOCheckerDownFailOpen(t *testing.T) {
	h, mux := newHandler(&fakeStore{})
	h.NGOs = fakeNGOs{err: errors.New("timeout")}
	rec := do(mux, http.MethodPost, "/donations", validBody, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d, esperado 201 (fail-open)", rec.Code)
	}
}

func TestCreateIdempotentReplayFromCache(t *testing.T) {
	store := &fakeStore{}
	h, mux := newHandler(store)
	h.Idempotency = &fakeCache{stored: map[string]Donation{
		"k1": {ID: 7, NgoID: 1, Amount: "50.25", DonorName: "Ana", Status: StatusApproved},
	}}
	rec := do(mux, http.MethodPost, "/donations", validBody, map[string]string{"Idempotency-Key": "k1"})
	if rec.Code != http.StatusCreated || rec.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("esperava replay 201, veio %d %v", rec.Code, rec.Header())
	}
	if store.createCalls != 0 {
		t.Error("replay via cache não deveria acessar o banco")
	}
}

func TestCreateIdempotencyKeyReusedWithDifferentPayload(t *testing.T) {
	h, mux := newHandler(&fakeStore{})
	h.Idempotency = &fakeCache{stored: map[string]Donation{
		"k1": {ID: 7, NgoID: 1, Amount: "999.00", DonorName: "Ana"},
	}}
	rec := do(mux, http.MethodPost, "/donations", validBody, map[string]string{"Idempotency-Key": "k1"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, esperado 422", rec.Code)
	}
}

func TestCreateIdempotentReplayFromDatabase(t *testing.T) {
	store := &fakeStore{created: false, donation: Donation{ID: 9, NgoID: 1, Amount: "50.25", DonorName: "Ana"}}
	h, mux := newHandler(store)
	cache := &fakeCache{err: errors.New("redis fora")} // cache indisponível: cai no banco
	h.Idempotency = cache
	notified := false
	h.OnCreated = func() { notified = true }

	rec := do(mux, http.MethodPost, "/donations", validBody, map[string]string{"Idempotency-Key": "k2"})
	if rec.Code != http.StatusCreated || rec.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("esperava replay 201, veio %d", rec.Code)
	}
	if notified {
		t.Error("replay não deveria acordar o relay")
	}
}

func TestCreateInvalidIdempotencyKey(t *testing.T) {
	_, mux := newHandler(&fakeStore{})
	rec := do(mux, http.MethodPost, "/donations", validBody, map[string]string{"Idempotency-Key": "com espaço"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, esperado 400", rec.Code)
	}
}

func TestCreateStoreError(t *testing.T) {
	_, mux := newHandler(&fakeStore{err: errors.New("db down")})
	rec := do(mux, http.MethodPost, "/donations", validBody, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, esperado 500", rec.Code)
	}
}

func TestListPagination(t *testing.T) {
	store := &fakeStore{list: []Donation{{ID: 5}, {ID: 4}, {ID: 3}}}
	_, mux := newHandler(store)

	rec := do(mux, http.MethodGet, "/donations?limit=2", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got := rec.Header().Get("X-Next-Before"); got != "4" {
		t.Errorf("X-Next-Before = %q, esperado 4", got)
	}

	for _, q := range []string{"limit=0", "limit=201", "limit=abc", "before=-1"} {
		if rec := do(mux, http.MethodGet, "/donations?"+q, "", nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, esperado 400", q, rec.Code)
		}
	}
}

func TestEvents(t *testing.T) {
	h, mux := newHandler(&fakeStore{donation: Donation{ID: 3}})

	rec := do(mux, http.MethodGet, "/donations/3/events", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"worker_tracking":"unavailable"`) {
		t.Fatalf("sem Redis: status %d body %s", rec.Code, rec.Body)
	}

	now := time.Now().UTC()
	h.Processed = fakeProcessed{at: &now}
	rec = do(mux, http.MethodGet, "/donations/3/events", "", nil)
	var evt EventStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &evt)
	if evt.WorkerTracking != "redis" || evt.ProcessedAt == nil {
		t.Errorf("esperava processed_at preenchido: %+v", evt)
	}

	if rec := do(mux, http.MethodGet, "/donations/4/events", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("status %d, esperado 404", rec.Code)
	}
}

func TestGet(t *testing.T) {
	_, mux := newHandler(&fakeStore{donation: Donation{ID: 3}})
	if rec := do(mux, http.MethodGet, "/donations/3", "", nil); rec.Code != http.StatusOK {
		t.Errorf("status %d, esperado 200", rec.Code)
	}
	if rec := do(mux, http.MethodGet, "/donations/4", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("status %d, esperado 404", rec.Code)
	}
	if rec := do(mux, http.MethodGet, "/donations/abc", "", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, esperado 400", rec.Code)
	}
}
