package repositories

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	loginAccountKeyPrefix = "auth:fail:acct:"
	loginIPKeyPrefix      = "auth:fail:ip:"
	loginBlockSuffix      = ":block"

	defaultAccountFailureLimit = 5
	defaultIPFailureLimit      = 20
	defaultLoginWindow         = 15 * time.Minute
	defaultLoginBlock          = 15 * time.Minute
)

// ErrLoginLimiterUnavailable indica que el limitador basado en Redis no pudo
// completar la operación. El llamador debe responder 503 sin aplicar fallback.
var ErrLoginLimiterUnavailable = errors.New("LOGIN_LIMITER_UNAVAILABLE")

// LoginAttemptDecision describe el resultado de comprobar o registrar un
// intento de login fallido.
type LoginAttemptDecision struct {
	Blocked        bool
	AccountBlocked bool
	IPBlocked      bool
	// NewAccountBlock y NewIPBlock solo son verdaderos cuando el bloqueo se
	// acaba de crear en la operación actual (no cuando ya estaba activo).
	NewAccountBlock bool
	NewIPBlock      bool
	RetryAfter      time.Duration
}

// LoginAttemptRepository contabiliza intentos fallidos y bloqueos de login en Redis.
type LoginAttemptRepository interface {
	CheckBlocks(ctx context.Context, email, clientIP string) (*LoginAttemptDecision, error)
	RecordFailure(ctx context.Context, email, clientIP string) (*LoginAttemptDecision, error)
	// FinalizeLogin comprueba atómicamente los bloqueos de cuenta e IP y borra
	// la ventana de cuenta solo cuando ambos están inactivos. Devuelve
	// Blocked=true con el mayor tiempo restante si algún bloqueo impide
	// autorizar la sesión.
	FinalizeLogin(ctx context.Context, email, clientIP string) (*LoginAttemptDecision, error)
}

// HashLoginEmail normaliza el correo y devuelve su SHA-256 en hexadecimal.
// El correo en texto plano nunca se utiliza como clave de Redis.
func HashLoginEmail(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func normalizeClientIP(ip string) string {
	trimmed := strings.TrimSpace(ip)
	if trimmed == "" {
		return ""
	}
	if parsed := net.ParseIP(trimmed); parsed != nil {
		return parsed.String()
	}
	return trimmed
}

func loginAccountWindowKey(email string) string {
	return loginAccountKeyPrefix + HashLoginEmail(email)
}

func loginAccountBlockKey(email string) string {
	return loginAccountWindowKey(email) + loginBlockSuffix
}

func loginIPWindowKey(ip string) string {
	return loginIPKeyPrefix + normalizeClientIP(ip)
}

func loginIPBlockKey(ip string) string {
	return loginIPWindowKey(ip) + loginBlockSuffix
}

// checkLoginBlocksScript devuelve {blocked, retry_ms, account_active, ip_active}.
// Solo consulta las claves de bloqueo; no modifica ninguna ventana.
var checkLoginBlocksScript = redis.NewScript(`
local accountRemaining = redis.call('PTTL', KEYS[1])
local ipRemaining = redis.call('PTTL', KEYS[2])
local accountActive = 0
local ipActive = 0
local blocked = 0
if accountRemaining > 0 then accountActive = 1; blocked = 1 end
if ipRemaining > 0 then ipActive = 1; blocked = 1 end
return {blocked, math.max(accountRemaining, ipRemaining), accountActive, ipActive}
`)

// recordLoginFailureScript limpia la ventana deslizante, registra el fallo y,
// solo después de contarlo, crea el bloqueo correspondiente cuando se alcanza
// el umbral. Así, el fallo que activa el bloqueo sigue respondiendo 401 y el
// siguiente encuentra el bloqueo ya activo. Todo ocurre en una sola operación
// atómica. Devuelve:
// {blocked, retry_ms, account_active, ip_active, account_new, ip_new}.
// Los intentos realizados durante un bloqueo activo no escriben en Redis ni
// prolongan la duración del bloqueo.
var recordLoginFailureScript = redis.NewScript(`
local time = redis.call('TIME')
local now = tonumber(time[1]) * 1000 + math.floor(tonumber(time[2]) / 1000)
local accountBlockKey = KEYS[1]
local accountWindowKey = KEYS[2]
local ipBlockKey = KEYS[3]
local ipWindowKey = KEYS[4]
local windowMs = tonumber(ARGV[1])
local accountLimit = tonumber(ARGV[2])
local ipLimit = tonumber(ARGV[3])
local blockMs = tonumber(ARGV[4])
local accountMember = ARGV[5]
local ipMember = ARGV[6]

local accountRemaining = redis.call('PTTL', accountBlockKey)
local ipRemaining = redis.call('PTTL', ipBlockKey)
if accountRemaining > 0 or ipRemaining > 0 then
	local accountActive = 0
	local ipActive = 0
	if accountRemaining > 0 then accountActive = 1 end
	if ipRemaining > 0 then ipActive = 1 end
	return {1, math.max(accountRemaining, ipRemaining), accountActive, ipActive, 0, 0}
end

local cutoff = now - windowMs
redis.call('ZREMRANGEBYSCORE', accountWindowKey, '-inf', cutoff)
redis.call('ZREMRANGEBYSCORE', ipWindowKey, '-inf', cutoff)

redis.call('ZADD', accountWindowKey, now, accountMember)
redis.call('ZADD', ipWindowKey, now, ipMember)
redis.call('PEXPIRE', accountWindowKey, windowMs)
redis.call('PEXPIRE', ipWindowKey, windowMs)

local accountCount = redis.call('ZCARD', accountWindowKey)
local ipCount = redis.call('ZCARD', ipWindowKey)

local blocked = 0
local retryMs = 0
local accountActive = 0
local ipActive = 0
local accountNew = 0
local ipNew = 0

if accountCount >= accountLimit then
	redis.call('SET', accountBlockKey, 'blocked', 'PX', blockMs)
	blocked = 1
	retryMs = blockMs
	accountActive = 1
	accountNew = 1
end
if ipCount >= ipLimit then
	redis.call('SET', ipBlockKey, 'blocked', 'PX', blockMs)
	blocked = 1
	retryMs = math.max(retryMs, blockMs)
	ipActive = 1
	ipNew = 1
end
return {blocked, retryMs, accountActive, ipActive, accountNew, ipNew}
`)

// finalizeLoginScript comprueba en una sola operación atómica los bloqueos de
// cuenta e IP antes de borrar la ventana de cuenta. Nunca elimina una clave de
// bloqueo ni toca la ventana por IP: un login concurrente no puede desactivar
// un bloqueo ya creado. Devuelve
// {blocked, retry_ms, account_active, ip_active}.
var finalizeLoginScript = redis.NewScript(`
local accountRemaining = redis.call('PTTL', KEYS[2])
local ipRemaining = redis.call('PTTL', KEYS[3])
local accountActive = 0
local ipActive = 0
local blocked = 0
if accountRemaining > 0 then accountActive = 1; blocked = 1 end
if ipRemaining > 0 then ipActive = 1; blocked = 1 end
if blocked == 1 then
	return {1, math.max(accountRemaining, ipRemaining), accountActive, ipActive}
end
redis.call('DEL', KEYS[1])
return {0, 0, 0, 0}
`)

type redisLoginAttemptRepository struct {
	client       *redis.Client
	accountLimit int
	ipLimit      int
	window       time.Duration
	block        time.Duration
}

// NewLoginAttemptRepository crea el repositorio Redis del limitador de login.
// Los valores no positivos se sustituyen por los predeterminados del servicio.
// Un cliente nil es permitido: las operaciones devuelven
// ErrLoginLimiterUnavailable para que el servicio responda 503.
func NewLoginAttemptRepository(
	client *redis.Client,
	accountLimit int,
	ipLimit int,
	window time.Duration,
	block time.Duration,
) LoginAttemptRepository {
	if accountLimit <= 0 {
		accountLimit = defaultAccountFailureLimit
	}
	if ipLimit <= 0 {
		ipLimit = defaultIPFailureLimit
	}
	if window <= 0 {
		window = defaultLoginWindow
	}
	if block <= 0 {
		block = defaultLoginBlock
	}
	return &redisLoginAttemptRepository{
		client:       client,
		accountLimit: accountLimit,
		ipLimit:      ipLimit,
		window:       window,
		block:        block,
	}
}

func newLoginMember(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + ":" + hex.EncodeToString(b)
}

func (r *redisLoginAttemptRepository) CheckBlocks(
	ctx context.Context,
	email string,
	clientIP string,
) (*LoginAttemptDecision, error) {
	if r.client == nil {
		return nil, ErrLoginLimiterUnavailable
	}

	values, err := checkLoginBlocksScript.Run(ctx, r.client, []string{
		loginAccountBlockKey(email),
		loginIPBlockKey(clientIP),
	}).Int64Slice()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrLoginLimiterUnavailable, err)
	}
	if len(values) < 4 {
		return nil, fmt.Errorf("%w: respuesta inesperada del script de Redis", ErrLoginLimiterUnavailable)
	}

	decision := &LoginAttemptDecision{
		Blocked:        values[0] == 1,
		RetryAfter:     time.Duration(values[1]) * time.Millisecond,
		AccountBlocked: values[2] == 1,
		IPBlocked:      values[3] == 1,
	}
	if !decision.Blocked {
		decision.RetryAfter = 0
		decision.AccountBlocked = false
		decision.IPBlocked = false
	}
	return decision, nil
}

func (r *redisLoginAttemptRepository) RecordFailure(
	ctx context.Context,
	email string,
	clientIP string,
) (*LoginAttemptDecision, error) {
	if r.client == nil {
		return nil, ErrLoginLimiterUnavailable
	}

	values, err := recordLoginFailureScript.Run(ctx, r.client, []string{
		loginAccountBlockKey(email),
		loginAccountWindowKey(email),
		loginIPBlockKey(clientIP),
		loginIPWindowKey(clientIP),
	},
		r.window.Milliseconds(),
		r.accountLimit,
		r.ipLimit,
		r.block.Milliseconds(),
		newLoginMember("acct"),
		newLoginMember("ip"),
	).Int64Slice()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrLoginLimiterUnavailable, err)
	}
	if len(values) < 6 {
		return nil, fmt.Errorf("%w: respuesta inesperada del script de Redis", ErrLoginLimiterUnavailable)
	}

	decision := &LoginAttemptDecision{
		Blocked:         values[0] == 1,
		RetryAfter:      time.Duration(values[1]) * time.Millisecond,
		AccountBlocked:  values[2] == 1,
		IPBlocked:       values[3] == 1,
		NewAccountBlock: values[4] == 1,
		NewIPBlock:      values[5] == 1,
	}
	if !decision.Blocked {
		decision.RetryAfter = 0
		decision.AccountBlocked = false
		decision.IPBlocked = false
	}
	return decision, nil
}

func (r *redisLoginAttemptRepository) FinalizeLogin(
	ctx context.Context,
	email string,
	clientIP string,
) (*LoginAttemptDecision, error) {
	if r.client == nil {
		return nil, ErrLoginLimiterUnavailable
	}

	values, err := finalizeLoginScript.Run(ctx, r.client, []string{
		loginAccountWindowKey(email),
		loginAccountBlockKey(email),
		loginIPBlockKey(clientIP),
	}).Int64Slice()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrLoginLimiterUnavailable, err)
	}
	if len(values) < 4 {
		return nil, fmt.Errorf("%w: respuesta inesperada del script de Redis", ErrLoginLimiterUnavailable)
	}

	return &LoginAttemptDecision{
		Blocked:        values[0] == 1,
		RetryAfter:     time.Duration(values[1]) * time.Millisecond,
		AccountBlocked: values[2] == 1,
		IPBlocked:      values[3] == 1,
	}, nil
}
