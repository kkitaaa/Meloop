package config

import (
	"testing"
	"time"
)

func TestLoadLoginLimiterDefaults(t *testing.T) {
	t.Setenv("AUTH_LOGIN_MAX_ACCOUNT_FAILURES", "")
	t.Setenv("AUTH_LOGIN_MAX_IP_FAILURES", "")
	t.Setenv("AUTH_LOGIN_WINDOW_MINUTES", "")
	t.Setenv("AUTH_LOGIN_BLOCK_MINUTES", "")

	cfg := Load()
	if cfg.LoginAccountThreshold != 5 {
		t.Errorf("LoginAccountThreshold = %d, want 5", cfg.LoginAccountThreshold)
	}
	if cfg.LoginIPThreshold != 20 {
		t.Errorf("LoginIPThreshold = %d, want 20", cfg.LoginIPThreshold)
	}
	if cfg.LoginWindow != 15*time.Minute {
		t.Errorf("LoginWindow = %s, want 15m", cfg.LoginWindow)
	}
	if cfg.LoginBlockDuration != 15*time.Minute {
		t.Errorf("LoginBlockDuration = %s, want 15m", cfg.LoginBlockDuration)
	}
}

func TestLoadLoginLimiterValidatedOverrides(t *testing.T) {
	t.Setenv("AUTH_LOGIN_MAX_ACCOUNT_FAILURES", "3")
	t.Setenv("AUTH_LOGIN_MAX_IP_FAILURES", "9")
	t.Setenv("AUTH_LOGIN_WINDOW_MINUTES", "0.25")
	t.Setenv("AUTH_LOGIN_BLOCK_MINUTES", "0.5")

	cfg := Load()
	if cfg.LoginAccountThreshold != 3 || cfg.LoginIPThreshold != 9 {
		t.Errorf("umbrales = %d/%d, want 3/9", cfg.LoginAccountThreshold, cfg.LoginIPThreshold)
	}
	if cfg.LoginWindow != 15*time.Second {
		t.Errorf("LoginWindow = %s, want 15s", cfg.LoginWindow)
	}
	if cfg.LoginBlockDuration != 30*time.Second {
		t.Errorf("LoginBlockDuration = %s, want 30s", cfg.LoginBlockDuration)
	}
}

func TestLoadLoginLimiterRejectsInvalidValues(t *testing.T) {
	t.Setenv("AUTH_LOGIN_MAX_ACCOUNT_FAILURES", "0")
	t.Setenv("AUTH_LOGIN_MAX_IP_FAILURES", "-4")
	t.Setenv("AUTH_LOGIN_WINDOW_MINUTES", "abc")
	t.Setenv("AUTH_LOGIN_BLOCK_MINUTES", "0")

	cfg := Load()
	if cfg.LoginAccountThreshold != 5 || cfg.LoginIPThreshold != 20 {
		t.Errorf("valores inválidos no deben aplicarse: %d/%d", cfg.LoginAccountThreshold, cfg.LoginIPThreshold)
	}
	if cfg.LoginWindow != 15*time.Minute || cfg.LoginBlockDuration != 15*time.Minute {
		t.Errorf("duraciones inválidas no deben aplicarse: %s/%s", cfg.LoginWindow, cfg.LoginBlockDuration)
	}
}
