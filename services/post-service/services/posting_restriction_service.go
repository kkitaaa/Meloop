package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/meloop/services/common/logging"
	"github.com/redis/go-redis/v9"
)

const (
	restrictionCacheTTL     = 60 * time.Second
	restrictionHTTPTimeout  = 400 * time.Millisecond
	restrictionRedisTimeout = 150 * time.Millisecond
	restrictionKeyPrefix    = "posting:restriction:"
)

// RestrictionStatus representa la restricción activa de publicación de un usuario.
type RestrictionStatus struct {
	Restricted bool       `json:"restricted"`
	Until      *time.Time `json:"until,omitempty"`
	UntilRaw   string     `json:"until_raw,omitempty"`
}

type userRestrictionsResponse struct {
	PostingRestrictedUntil *string `json:"posting_restricted_until"`
}

type cachedRestrictionPayload struct {
	HasUntil bool   `json:"has_until"`
	UntilRFC string `json:"until_rfc,omitempty"`
}

type restrictionLogger interface {
	Warn(msg string, args ...any)
}

// PostingRestrictionChecker verifica si un usuario tiene restricción temporal de publicación (RN-13).
type PostingRestrictionChecker struct {
	userServiceURL string
	httpClient     *http.Client
	redisClient    *redis.Client
	logger         restrictionLogger
	nowFunc        func() time.Time
}

func NewPostingRestrictionChecker(userServiceURL string, redisClient *redis.Client) *PostingRestrictionChecker {
	baseURL := strings.TrimSpace(userServiceURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("USER_SERVICE_URL"))
	}
	if baseURL == "" {
		baseURL = "http://localhost:8081"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	return &PostingRestrictionChecker{
		userServiceURL: baseURL,
		httpClient: &http.Client{
			Timeout: restrictionHTTPTimeout,
		},
		redisClient: redisClient,
		logger:      logging.New("post-service"),
		nowFunc:     func() time.Time { return time.Now().UTC() },
	}
}

func (c *PostingRestrictionChecker) cacheKey(userID string) string {
	return restrictionKeyPrefix + strings.TrimSpace(userID)
}

// CheckPostingAllowed retorna nil si el usuario puede publicar/comentar/responder/compartir,
// o un *RestrictionStatus con Restricted=true si está restringido hasta una fecha futura.
// Si user-service no responde o falla, aplica fail-open (permite la acción y registra WARN por RNF-05).
func (c *PostingRestrictionChecker) CheckPostingAllowed(ctx context.Context, userID string) (*RestrictionStatus, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}

	now := c.nowFunc()

	if status, hit := c.readFromCache(ctx, userID, now); hit {
		if status.Restricted {
			return status, nil
		}
		return nil, nil
	}

	status, ok := c.fetchFromUserService(ctx, userID, now)
	if !ok {
		// Decisión RNF-05: priorizar disponibilidad ante caída o timeout de user-service (fail-open).
		c.logger.Warn("posting_restriction_check_fallback_allow", "user_id", userID, "reason", "user_service_unavailable")
		return nil, nil
	}

	c.writeToCache(ctx, userID, status)

	if status.Restricted {
		return status, nil
	}
	return nil, nil
}

// InvalidateUserRestriction elimina del caché de Redis el estado de restricción del usuario.
func (c *PostingRestrictionChecker) InvalidateUserRestriction(ctx context.Context, userID string) {
	userID = strings.TrimSpace(userID)
	if c == nil || c.redisClient == nil || userID == "" {
		return
	}

	rCtx, cancel := context.WithTimeout(ctx, restrictionRedisTimeout)
	defer cancel()

	if err := c.redisClient.Del(rCtx, c.cacheKey(userID)).Err(); err != nil {
		c.logger.Warn("posting_restriction_cache_invalidate_failed", "user_id", userID, "error", err.Error())
	}
}

func (c *PostingRestrictionChecker) readFromCache(ctx context.Context, userID string, now time.Time) (*RestrictionStatus, bool) {
	if c.redisClient == nil {
		return nil, false
	}

	rCtx, cancel := context.WithTimeout(ctx, restrictionRedisTimeout)
	defer cancel()

	raw, err := c.redisClient.Get(rCtx, c.cacheKey(userID)).Result()
	if err != nil {
		if err != redis.Nil {
			c.logger.Warn("posting_restriction_cache_get_failed", "user_id", userID, "error", err.Error())
		}
		return nil, false
	}

	var payload cachedRestrictionPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, false
	}

	return buildStatusFromUntilString(payload.UntilRFC, now), true
}

func (c *PostingRestrictionChecker) writeToCache(ctx context.Context, userID string, status *RestrictionStatus) {
	if c.redisClient == nil {
		return
	}

	payload := cachedRestrictionPayload{}
	if status != nil && status.Until != nil {
		payload.HasUntil = true
		payload.UntilRFC = status.Until.UTC().Format(time.RFC3339Nano)
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}

	rCtx, cancel := context.WithTimeout(ctx, restrictionRedisTimeout)
	defer cancel()

	if err := c.redisClient.Set(rCtx, c.cacheKey(userID), encoded, restrictionCacheTTL).Err(); err != nil {
		c.logger.Warn("posting_restriction_cache_set_failed", "user_id", userID, "error", err.Error())
	}
}

func (c *PostingRestrictionChecker) fetchFromUserService(ctx context.Context, userID string, now time.Time) (*RestrictionStatus, bool) {
	reqCtx, cancel := context.WithTimeout(ctx, restrictionHTTPTimeout)
	defer cancel()

	endpoint := fmt.Sprintf("%s/internal/v1/users/%s/restrictions", c.userServiceURL, url.PathEscape(userID))
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		c.logger.Warn("posting_restriction_request_build_failed", "user_id", userID, "error", err.Error())
		return nil, false
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logger.Warn("posting_restriction_request_failed", "user_id", userID, "error", err.Error())
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		c.logger.Warn("posting_restriction_unexpected_status", "user_id", userID, "status", resp.StatusCode)
		return nil, false
	}

	var body userRestrictionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		c.logger.Warn("posting_restriction_decode_failed", "user_id", userID, "error", err.Error())
		return nil, false
	}

	if body.PostingRestrictedUntil == nil || strings.TrimSpace(*body.PostingRestrictedUntil) == "" {
		return &RestrictionStatus{Restricted: false}, true
	}

	return buildStatusFromUntilString(strings.TrimSpace(*body.PostingRestrictedUntil), now), true
}

func buildStatusFromUntilString(raw string, now time.Time) *RestrictionStatus {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &RestrictionStatus{Restricted: false}
	}

	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return &RestrictionStatus{Restricted: false}
	}

	untilUTC := parsed.UTC()
	if !untilUTC.After(now) {
		// Restricción ya vencida: se considera levantada/expirada.
		return &RestrictionStatus{Restricted: false}
	}

	return &RestrictionStatus{
		Restricted: true,
		Until:      &untilUTC,
		UntilRaw:   raw,
	}
}
