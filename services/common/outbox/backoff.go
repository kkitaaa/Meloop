package outbox

import (
	"os"
	"time"
)

const MaxRetryDelayEnv = "OUTBOX_MAX_RETRY_DELAY"

var progressiveDelays = [...]time.Duration{
	5 * time.Second,
	15 * time.Second,
	30 * time.Second,
	60 * time.Second,
	120 * time.Second,
}

func RetryDelay(failedAttempts int) time.Duration {
	maxDelay := 120 * time.Second
	if raw := os.Getenv(MaxRetryDelayEnv); raw != "" {
		if configured, err := time.ParseDuration(raw); err == nil && configured > 0 {
			maxDelay = configured
		}
	}
	if failedAttempts < 0 {
		failedAttempts = 0
	}
	var delay time.Duration
	if failedAttempts < len(progressiveDelays) {
		delay = progressiveDelays[failedAttempts]
	} else {
		delay = progressiveDelays[len(progressiveDelays)-1]
		for i := len(progressiveDelays); i <= failedAttempts && delay < maxDelay; i++ {
			if delay > maxDelay/2 {
				delay = maxDelay
				break
			}
			delay *= 2
		}
	}
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}
