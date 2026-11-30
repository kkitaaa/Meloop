package outbox

import (
	"testing"
	"time"
)

func TestRetryDelayProgressionAndCap(t *testing.T) {
	t.Setenv(MaxRetryDelayEnv, "")
	want := []time.Duration{5, 15, 30, 60, 120, 120}
	for attempt, seconds := range want {
		if got := RetryDelay(attempt); got != seconds*time.Second {
			t.Errorf("RetryDelay(%d) = %s, want %s", attempt, got, seconds*time.Second)
		}
	}
}

func TestRetryDelayUsesConfiguredMaximum(t *testing.T) {
	t.Setenv(MaxRetryDelayEnv, "45s")
	if got := RetryDelay(4); got != 45*time.Second {
		t.Fatalf("RetryDelay(4) = %s, want 45s", got)
	}
	t.Setenv(MaxRetryDelayEnv, "5m")
	if got := RetryDelay(6); got != 5*time.Minute {
		t.Fatalf("RetryDelay(6) = %s, want 5m", got)
	}
}
