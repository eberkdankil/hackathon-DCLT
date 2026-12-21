package notification

import (
	"testing"
	"time"
)

func TestParseEvent(t *testing.T) {
	valid := `{"event_id":"e1","event_type":"DonationCreated","occurred_at":"2026-11-22T10:00:00Z",
		"donation":{"id":3,"ngo_id":1,"amount":50.25,"donor_name":"Ana","status":"APPROVED","created_at":"2026-11-22T10:00:00Z"}}`
	evt, err := ParseEvent([]byte(valid))
	if err != nil {
		t.Fatalf("evento válido rejeitado: %v", err)
	}
	if evt.Donation.ID != 3 || evt.Donation.Amount.String() != "50.25" {
		t.Errorf("evento decodificado incorretamente: %+v", evt)
	}

	invalid := []string{
		`lixo`,
		`{"event_id":"e1","event_type":"Outro","donation":{"id":3}}`,
		`{"event_type":"DonationCreated","donation":{"id":3}}`,
		`{"event_id":"e1","event_type":"DonationCreated","donation":{}}`,
	}
	for _, body := range invalid {
		if _, err := ParseEvent([]byte(body)); err == nil {
			t.Errorf("deveria rejeitar: %s", body)
		}
	}
}

func TestVisibilitySeconds(t *testing.T) {
	cases := map[time.Duration]int32{-time.Second: 0, 0: 0, 6 * time.Second: 6, 24 * time.Hour: 43200}
	for d, want := range cases {
		if got := visibilitySeconds(d); got != want {
			t.Errorf("visibilitySeconds(%v) = %d, esperado %d", d, got, want)
		}
	}
}

func TestRetryDelay(t *testing.T) {
	if got := RetryDelay(2*time.Second, 0); got != 2*time.Second {
		t.Errorf("receiveCount 0: %v", got)
	}
	if got := RetryDelay(2*time.Second, 3); got != 6*time.Second {
		t.Errorf("receiveCount 3: %v", got)
	}
	if got := RetryDelay(time.Minute, 100); got != 15*time.Minute {
		t.Errorf("deveria limitar em 15min: %v", got)
	}
}
