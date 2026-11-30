package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func TestCheckPostingAllowed_RestrictedFutureDateAndExpiredDate(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	futureStr := now.Add(2 * time.Hour).Format(time.RFC3339)
	pastStr := now.Add(-2 * time.Hour).Format(time.RFC3339)

	var mode atomic.Value
	mode.Store("restricted")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode.Load().(string) {
		case "restricted":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"posting_restricted_until": futureStr,
			})
		case "expired":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"posting_restricted_until": pastStr,
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"posting_restricted_until": nil,
			})
		}
	}))
	defer srv.Close()

	checker := NewPostingRestrictionChecker(srv.URL, nil)
	checker.nowFunc = func() time.Time { return now }

	// 1. Restringido -> bloqueado con fecha hasta
	status, err := checker.CheckPostingAllowed(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if status == nil || !status.Restricted {
		t.Fatalf("se esperaba restricción activa, obtenido: %+v", status)
	}
	if status.Until == nil || !status.Until.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("fecha until esperada %s, obtenida %v", now.Add(2*time.Hour), status.Until)
	}

	// 2. Fecha pasada -> permitido
	mode.Store("expired")
	statusExpired, err := checker.CheckPostingAllowed(context.Background(), "user-2")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if statusExpired != nil {
		t.Fatalf("se esperaba permitido con fecha pasada, obtenido: %+v", statusExpired)
	}
}

func TestCheckPostingAllowed_RedisCache60sAndImmediateEventInvalidation(t *testing.T) {
	rawURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
	if rawURL == "" {
		rawURL = "redis://127.0.0.1:6379/0"
	}
	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		opts = &redis.Options{Addr: rawURL}
	}
	if pwd := strings.TrimSpace(os.Getenv("REDIS_PASSWORD")); pwd != "" {
		opts.Password = pwd
	}

	rdb := redis.NewClient(opts)
	defer rdb.Close()

	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis local no disponible para prueba de invalidación (%v)", err)
	}

	userID := "rn13-test-user-" + time.Now().Format("150405.000000")
	defer rdb.Del(ctx, restrictionKeyPrefix+userID)

	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	futureStr := now.Add(1 * time.Hour).Format(time.RFC3339)

	var restricted atomic.Bool
	restricted.Store(true)
	var httpCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if restricted.Load() {
			_ = json.NewEncoder(w).Encode(map[string]any{"posting_restricted_until": futureStr})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"posting_restricted_until": nil})
		}
	}))
	defer srv.Close()

	checker := NewPostingRestrictionChecker(srv.URL, rdb)
	checker.nowFunc = func() time.Time { return now }

	// 1. Primera consulta: va a user-service, bloquea y guarda en Redis con TTL ~60s
	st1, err := checker.CheckPostingAllowed(ctx, userID)
	if err != nil || st1 == nil || !st1.Restricted {
		t.Fatalf("primera consulta debía restringir, obtenido st=%+v err=%v", st1, err)
	}
	if httpCalls.Load() != 1 {
		t.Fatalf("se esperaba 1 llamada HTTP, hubo %d", httpCalls.Load())
	}

	ttl, err := rdb.TTL(ctx, restrictionKeyPrefix+userID).Result()
	if err != nil || ttl <= 0 || ttl > 60*time.Second {
		t.Fatalf("TTL esperado en (0, 60s], obtenido %v (err=%v)", ttl, err)
	}

	// 2. Segunda consulta dentro de los 60s: responde desde Redis sin llamar a user-service
	st2, err := checker.CheckPostingAllowed(ctx, userID)
	if err != nil || st2 == nil || !st2.Restricted {
		t.Fatalf("segunda consulta debía leer restricción desde caché, obtenido st=%+v err=%v", st2, err)
	}
	if httpCalls.Load() != 1 {
		t.Fatalf("se esperaba cache hit sin llamadas HTTP extra, hubo %d", httpCalls.Load())
	}

	// 3. Se levanta la restricción y llega evento user.restriction.lifted -> invalidación inmediata
	restricted.Store(false)
	checker.InvalidateUserRestriction(ctx, userID)

	st3, err := checker.CheckPostingAllowed(ctx, userID)
	if err != nil || st3 != nil {
		t.Fatalf("tras invalidación por evento debía permitir de inmediato, obtenido st=%+v err=%v", st3, err)
	}
	if httpCalls.Load() != 2 {
		t.Fatalf("se esperaba segunda llamada HTTP tras invalidación, hubo %d", httpCalls.Load())
	}
}

func TestCheckPostingAllowed_FailOpenWhenUserServiceUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	checker := NewPostingRestrictionChecker(srv.URL, nil)
	status, err := checker.CheckPostingAllowed(context.Background(), "user-down")
	if err != nil {
		t.Fatalf("fail-open no debe retornar error: %v", err)
	}
	if status != nil {
		t.Fatalf("fail-open debe permitir la acción cuando user-service no responde, obtenido: %+v", status)
	}
}

func TestEnforcePostingAllowedHTTPResponse_403PostingRestricted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	until := now.Add(30 * time.Minute)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		s := until.Format(time.RFC3339)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"posting_restricted_until": s,
		})
	}))
	defer srv.Close()

	checker := NewPostingRestrictionChecker(srv.URL, nil)
	checker.nowFunc = func() time.Time { return now }

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/posts", nil)

	allowed := func() bool {
		status, err := checker.CheckPostingAllowed(c.Request.Context(), "u-restricted")
		if err == nil && status != nil && status.Restricted {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "POSTING_RESTRICTED",
				"until": status.Until.UTC().Format(time.RFC3339),
			})
			return false
		}
		return true
	}()

	if allowed {
		t.Fatal("se esperaba que la acción fuera bloqueada")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status esperado 403, obtenido %d", rec.Code)
	}

	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("error decodificando JSON: %v", err)
	}
	if resp["error"] != "POSTING_RESTRICTED" {
		t.Fatalf("error esperado POSTING_RESTRICTED, obtenido %q", resp["error"])
	}
	if resp["until"] != until.Format(time.RFC3339) {
		t.Fatalf("until esperado %q, obtenido %q", until.Format(time.RFC3339), resp["until"])
	}
}
