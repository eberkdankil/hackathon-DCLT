package outbox

import (
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	cases := map[int]time.Duration{
		0:   time.Second,
		1:   time.Second,
		2:   2 * time.Second,
		3:   4 * time.Second,
		9:   256 * time.Second,
		10:  5 * time.Minute,
		100: 5 * time.Minute,
	}
	for attempt, want := range cases {
		if got := Backoff(attempt); got != want {
			t.Errorf("Backoff(%d) = %v, esperado %v", attempt, got, want)
		}
	}
}
