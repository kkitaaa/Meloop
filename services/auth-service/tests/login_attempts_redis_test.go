package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/auth-service/config"
	"github.com/meloop/auth-service/controllers"
	"github.com/meloop/auth-service/models"
	"github.com/meloop/auth-service/repositories"
	"github.com/meloop/auth-service/services"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// Estas pruebas usan un servidor Redis real. La variable REDIS_TEST_URL debe
// apuntar a una base de datos dedicada, por ejemplo:
// redis://:<password>@localhost:6379/15
func newTestRedisClient(t *testing.T) *redis.Client {
	t.Helper()
	redisURL := os.Getenv("REDIS_TEST_URL")
	if redisURL == "" {
		t.Fatal("REDIS_TEST_URL no está configurada; las pruebas de integración requieren Redis real")
	}
	opts, err := redis.ParseURL(redisURL)
	require.NoError(t, err, "REDIS_TEST_URL no es válida")
	client := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, client.Ping(ctx).Err(), "no se pudo conectar a Redis real")
	require.NoError(t, client.FlushDB(ctx).Err())
	t.Cleanup(func() {
		_ = client.FlushDB(context.Background())
		_ = client.Close()
	})
	return client
}

type redisTestApp struct {
	cfg         *config.Config
	client      *redis.Client
	limiter     repositories.LoginAttemptRepository
	userRepo    *MockUserRepository
	sessionRepo *MockSessionRepository
	authSrv     services.AuthService
	router      *gin.Engine
}

func redisTestConfig(window, block time.Duration, accountLimit, ipLimit int) *config.Config {
	return &config.Config{
		PasswordMinLength:     8,
		SessionTTL:            24 * time.Hour,
		LoginAccountThreshold: accountLimit,
		LoginIPThreshold:      ipLimit,
		LoginWindow:           window,
		LoginBlockDuration:    block,
	}
}

const redisTestGatewayToken = "test-gateway-token-0123456789abcdef"

func signClientIPWithSecret(secret, ip string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(ip))
	return hex.EncodeToString(mac.Sum(nil))
}

func signTestClientIP(ip string) string {
	return signClientIPWithSecret(redisTestGatewayToken, ip)
}

func setupRedisTestApp(t *testing.T, cfg *config.Config) *redisTestApp {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("INTERNAL_GATEWAY_TOKEN", redisTestGatewayToken)

	client := newTestRedisClient(t)
	limiter := repositories.NewLoginAttemptRepository(
		client,
		cfg.LoginAccountThreshold,
		cfg.LoginIPThreshold,
		cfg.LoginWindow,
		cfg.LoginBlockDuration,
	)
	userRepo := NewMockUserRepository()
	sessionRepo := NewMockSessionRepository()
	recoveryRepo := NewMockPasswordRecoveryRepository()
	emailService := NewMockEmailService()

	authSrv := services.NewAuthService(cfg, userRepo, sessionRepo, recoveryRepo, emailService, limiter)
	authCtrl := controllers.NewAuthController(authSrv)
	router := gin.New()
	router.POST("/auth/login", authCtrl.Login)

	return &redisTestApp{
		cfg:         cfg,
		client:      client,
		limiter:     limiter,
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
		authSrv:     authSrv,
		router:      router,
	}
}

func (app *redisTestApp) addUser(t *testing.T, username, email, password string) {
	t.Helper()
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	require.NoError(t, err)
	app.userRepo.Users[username] = &models.Usuario{
		IDUsuario:      "user-" + username,
		Username:       username,
		Correo:         email,
		ContrasenaHash: string(hashed),
	}
}

func (app *redisTestApp) login(t *testing.T, email, password, ip string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	return performRequest(app.router, http.MethodPost, "/auth/login", models.LoginRequest{
		Email:    email,
		Password: password,
	}, map[string]string{
		"X-Client-IP":           ip,
		"X-Client-IP-Signature": signTestClientIP(ip),
	})
}

func errorCode(resp map[string]interface{}) string {
	if resp == nil {
		return ""
	}
	errObj, ok := resp["error"].(map[string]interface{})
	if !ok {
		return ""
	}
	code, _ := errObj["code"].(string)
	return code
}

func errorMessage(resp map[string]interface{}) string {
	if resp == nil {
		return ""
	}
	errObj, ok := resp["error"].(map[string]interface{})
	if !ok {
		return ""
	}
	message, _ := errObj["message"].(string)
	return message
}

func retryAfterSeconds(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	value := w.Header().Get("Retry-After")
	require.NotEmpty(t, value, "falta el encabezado Retry-After")
	seconds, err := strconv.Atoi(value)
	require.NoError(t, err, "Retry-After debe ser un número entero de segundos")
	require.Greater(t, seconds, 0, "Retry-After debe ser positivo")
	return seconds
}

// performLoginWithRemoteAddr permite fijar la IP peer de la conexión para
// comprobar que las cabeceras aportadas por el cliente no se consideran
// confiables sin la firma del Gateway.
func performLoginWithRemoteAddr(
	router *gin.Engine,
	req models.LoginRequest,
	headers map[string]string,
	remoteAddr string,
) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(req)
	httpReq := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(payload))
	httpReq.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		httpReq.Header.Set(key, value)
	}
	httpReq.RemoteAddr = remoteAddr

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httpReq)
	return w
}

// blockBeforeFinalizeLimiter simula que otro intento crea el bloqueo justo después
// de la revisión final de credenciales y antes de finalizar el login.
type blockBeforeFinalizeLimiter struct {
	repositories.LoginAttemptRepository
	client   *redis.Client
	blockKey string
	mu       sync.Mutex
	calls    int
}

func (l *blockBeforeFinalizeLimiter) CheckBlocks(
	ctx context.Context,
	email string,
	clientIP string,
) (*repositories.LoginAttemptDecision, error) {
	l.mu.Lock()
	l.calls++
	finalCheck := l.calls == 2
	l.mu.Unlock()

	decision, err := l.LoginAttemptRepository.CheckBlocks(ctx, email, clientIP)
	if err != nil || !finalCheck || decision.Blocked {
		return decision, err
	}
	if err := l.client.Set(ctx, l.blockKey, "blocked", time.Minute).Err(); err != nil {
		return nil, err
	}
	return decision, nil
}

// controlledFinalizeLimiter fuerza un fallo (o un bloqueo) en la fase final del
// login, después de que MockSessionRepository haya creado la sesión.
type controlledFinalizeLimiter struct {
	repositories.LoginAttemptRepository
	err     error
	blocked bool
}

func (l *controlledFinalizeLimiter) FinalizeLogin(
	ctx context.Context,
	email string,
	clientIP string,
) (*repositories.LoginAttemptDecision, error) {
	if l.err != nil {
		return nil, l.err
	}
	if l.blocked {
		return &repositories.LoginAttemptDecision{
			Blocked:    true,
			RetryAfter: 5 * time.Second,
		}, nil
	}
	return l.LoginAttemptRepository.FinalizeLogin(ctx, email, clientIP)
}

// blocksBeforeFinalizeLimiter crea bloqueos justo antes de delegar la
// finalización para reproducir de forma determinista una carrera entre un
// intento fallido concurrente y un login válido.
type blocksBeforeFinalizeLimiter struct {
	repositories.LoginAttemptRepository
	client          *redis.Client
	accountBlockKey string
	ipBlockKey      string
	accountTTL      time.Duration
	ipTTL           time.Duration
}

func (l *blocksBeforeFinalizeLimiter) FinalizeLogin(
	ctx context.Context,
	email string,
	clientIP string,
) (*repositories.LoginAttemptDecision, error) {
	if l.accountBlockKey != "" {
		if err := l.client.Set(ctx, l.accountBlockKey, "blocked", l.accountTTL).Err(); err != nil {
			return nil, err
		}
	}
	if l.ipBlockKey != "" {
		if err := l.client.Set(ctx, l.ipBlockKey, "blocked", l.ipTTL).Err(); err != nil {
			return nil, err
		}
	}
	return l.LoginAttemptRepository.FinalizeLogin(ctx, email, clientIP)
}

func accountWindowCard(t *testing.T, client *redis.Client, email string) int64 {
	t.Helper()
	card, err := client.ZCard(context.Background(), "auth:fail:acct:"+repositories.HashLoginEmail(email)).Result()
	require.NoError(t, err)
	return card
}

func ipWindowCard(t *testing.T, client *redis.Client, ip string) int64 {
	t.Helper()
	card, err := client.ZCard(context.Background(), "auth:fail:ip:"+ip).Result()
	require.NoError(t, err)
	return card
}

func TestRedisLoginLimit_AccountSixthAttemptReturns429(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "account-user", "account@meloop.test", "CorrectPassword123!")

	for i := 1; i <= 5; i++ {
		w, resp := app.login(t, "account@meloop.test", "WrongPassword123!", "198.51.100.10")
		require.Equal(t, http.StatusUnauthorized, w.Code, "intento %d", i)
		assert.Equal(t, "UNAUTHORIZED", errorCode(resp))
		assert.Empty(t, w.Header().Get("Retry-After"))
	}

	w, resp := app.login(t, "account@meloop.test", "WrongPassword123!", "198.51.100.10")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
	assert.LessOrEqual(t, retryAfterSeconds(t, w), 900)
	assert.EqualValues(t, 5, accountWindowCard(t, app.client, "account@meloop.test"))

	blockKey := "auth:fail:acct:" + repositories.HashLoginEmail("account@meloop.test") + ":block"
	ttl := app.client.PTTL(context.Background(), blockKey).Val()
	assert.Greater(t, ttl, time.Duration(0), "debe existir bloqueo con TTL")
}

func TestRedisLoginLimit_IPTwentyFirstAttemptReturns429(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 1000, 20)
	app := setupRedisTestApp(t, cfg)

	for i := 1; i <= 20; i++ {
		email := "ip-user-" + strconv.Itoa(i) + "@meloop.test"
		w, resp := app.login(t, email, "WrongPassword123!", "203.0.113.20")
		require.Equal(t, http.StatusUnauthorized, w.Code, "intento %d", i)
		assert.Equal(t, "UNAUTHORIZED", errorCode(resp))
	}

	w, resp := app.login(t, "ip-user-21@meloop.test", "WrongPassword123!", "203.0.113.20")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
	assert.LessOrEqual(t, retryAfterSeconds(t, w), 900)
	assert.EqualValues(t, 20, ipWindowCard(t, app.client, "203.0.113.20"))
}

func TestRedisLoginLimit_RetryAfterUsesMaximumRemainingBlock(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 20)
	app := setupRedisTestApp(t, cfg)

	// Dos bloqueos activos con TTL distinto: el de IP debe predominar.
	ctx := context.Background()
	accountBlockKey := "auth:fail:acct:" + repositories.HashLoginEmail("max@meloop.test") + ":block"
	ipBlockKey := "auth:fail:ip:203.0.113.30:block"
	require.NoError(t, app.client.Set(ctx, accountBlockKey, "blocked", 3*time.Second).Err())
	require.NoError(t, app.client.Set(ctx, ipBlockKey, "blocked", 10*time.Second).Err())

	w, resp := app.login(t, "max@meloop.test", "WrongPassword123!", "203.0.113.30")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
	seconds := retryAfterSeconds(t, w)
	assert.GreaterOrEqual(t, seconds, 9, "debe usar el bloqueo con mayor tiempo restante")
	assert.LessOrEqual(t, seconds, 10)

	// Un intento durante el bloqueo no debe extender ninguno de los TTL.
	ttlBefore := app.client.PTTL(ctx, ipBlockKey).Val()
	_, _ = app.login(t, "max@meloop.test", "WrongPassword123!", "203.0.113.30")
	ttlAfter := app.client.PTTL(ctx, ipBlockKey).Val()
	assert.LessOrEqual(t, ttlAfter, ttlBefore, "el bloqueo no debe extenderse durante un intento")
}

func TestRedisLoginLimit_CorrectPasswordDuringBlockReturns429(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "blocked-user", "blocked@meloop.test", "CorrectPassword123!")

	for i := 0; i < 5; i++ {
		w, _ := app.login(t, "blocked@meloop.test", "WrongPassword123!", "198.51.100.40")
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}

	// El quinto fallo creó el bloqueo; el sexto ya responde 429.
	w, _ := app.login(t, "blocked@meloop.test", "WrongPassword123!", "198.51.100.40")
	require.Equal(t, http.StatusTooManyRequests, w.Code)

	w, resp := app.login(t, "blocked@meloop.test", "CorrectPassword123!", "198.51.100.40")
	require.Equal(t, http.StatusTooManyRequests, w.Code, "la contraseña correcta no debe eludir el bloqueo")
	assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
	retryAfterSeconds(t, w)
	assert.Empty(t, app.sessionRepo.Sessions, "no debe crearse sesión durante el bloqueo")
}

func TestRedisLoginLimit_WindowAndBlockExpiry(t *testing.T) {
	cfg := redisTestConfig(300*time.Millisecond, 300*time.Millisecond, 2, 1000)
	app := setupRedisTestApp(t, cfg)

	for i := 0; i < 3; i++ {
		w, _ := app.login(t, "expiry@meloop.test", "WrongPassword123!", "198.51.100.50")
		if i < 2 {
			require.Equal(t, http.StatusUnauthorized, w.Code)
		} else {
			require.Equal(t, http.StatusTooManyRequests, w.Code)
		}
	}

	time.Sleep(350 * time.Millisecond)
	w, _ := app.login(t, "expiry@meloop.test", "WrongPassword123!", "198.51.100.50")
	require.Equal(t, http.StatusUnauthorized, w.Code, "el bloqueo debe expirar")

	time.Sleep(350 * time.Millisecond)
	w, _ = app.login(t, "expiry@meloop.test", "WrongPassword123!", "198.51.100.50")
	require.Equal(t, http.StatusUnauthorized, w.Code, "la ventana debe expirar y reiniciar el conteo")

	w, _ = app.login(t, "expiry@meloop.test", "WrongPassword123!", "198.51.100.50")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	w, _ = app.login(t, "expiry@meloop.test", "WrongPassword123!", "198.51.100.50")
	require.Equal(t, http.StatusTooManyRequests, w.Code, "el nuevo ciclo debe bloquear tras dos fallos")
}

func TestRedisLoginLimit_NonexistentEmailAndWrongPasswordAreEquivalent(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "existing-user", "existing@meloop.test", "CorrectPassword123!")

	_, wrongPassword := app.login(t, "existing@meloop.test", "WrongPassword123!", "198.51.100.60")
	_, unknownEmail := app.login(t, "missing@meloop.test", "WrongPassword123!", "198.51.100.61")

	require.NotNil(t, wrongPassword)
	require.NotNil(t, unknownEmail)
	assert.Equal(t, errorCode(wrongPassword), errorCode(unknownEmail))
	assert.Equal(t, errorMessage(wrongPassword), errorMessage(unknownEmail))
	assert.EqualValues(t, 1, accountWindowCard(t, app.client, "existing@meloop.test"))
	assert.EqualValues(t, 1, accountWindowCard(t, app.client, "missing@meloop.test"))
}

func TestRedisLoginLimit_FinalizeLoginOnlyAfterSuccessfulLogin(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 3, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "reset-user", "reset@meloop.test", "CorrectPassword123!")

	for i := 0; i < 2; i++ {
		w, _ := app.login(t, "reset@meloop.test", "WrongPassword123!", "198.51.100.70")
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
	require.EqualValues(t, 2, accountWindowCard(t, app.client, "reset@meloop.test"))
	require.EqualValues(t, 2, ipWindowCard(t, app.client, "198.51.100.70"))

	w, resp := app.login(t, "reset@meloop.test", "CorrectPassword123!", "198.51.100.70")
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, resp["success"].(bool))

	assert.EqualValues(t, 0, accountWindowCard(t, app.client, "reset@meloop.test"), "el contador de cuenta debe reiniciarse")
	assert.EqualValues(t, 2, ipWindowCard(t, app.client, "198.51.100.70"), "el contador por IP no debe reiniciarse")
}

func TestRedisLoginLimit_ConcurrentInstancesShareCounters(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	client := newTestRedisClient(t)
	userRepo := NewMockUserRepository()
	hashed, err := bcrypt.GenerateFromPassword([]byte("CorrectPassword123!"), bcrypt.DefaultCost)
	require.NoError(t, err)
	userRepo.Users["concurrent-user"] = &models.Usuario{
		IDUsuario:      "user-concurrent",
		Username:       "concurrent-user",
		Correo:         "concurrent@meloop.test",
		ContrasenaHash: string(hashed),
	}

	// Dos instancias independientes del servicio, como dos réplicas del deployment.
	makeService := func() services.AuthService {
		limiter := repositories.NewLoginAttemptRepository(
			client,
			cfg.LoginAccountThreshold,
			cfg.LoginIPThreshold,
			cfg.LoginWindow,
			cfg.LoginBlockDuration,
		)
		return services.NewAuthService(
			cfg,
			userRepo,
			NewMockSessionRepository(),
			NewMockPasswordRecoveryRepository(),
			NewMockEmailService(),
			limiter,
		)
	}
	instances := []services.AuthService{makeService(), makeService()}

	const failures = 5
	var wg sync.WaitGroup
	errs := make([]error, failures)
	for i := 0; i < failures; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = instances[index%len(instances)].Login(
				context.Background(),
				&models.LoginRequest{Email: "concurrent@meloop.test", Password: "WrongPassword123!"},
				"203.0.113.80",
			)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		require.ErrorIs(t, err, services.ErrInvalidCredentials, "fallo concurrente %d", i)
	}
	assert.EqualValues(t, failures, accountWindowCard(t, client, "concurrent@meloop.test"))

	_, err = instances[0].Login(
		context.Background(),
		&models.LoginRequest{Email: "concurrent@meloop.test", Password: "WrongPassword123!"},
		"203.0.113.80",
	)
	var tooMany *services.TooManyAttemptsError
	require.ErrorAs(t, err, &tooMany)
	assert.Greater(t, tooMany.RetryAfter, time.Duration(0))
}

func TestRedisLoginLimit_RedisUnavailableReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 20)
	userRepo := NewMockUserRepository()
	hashed, err := bcrypt.GenerateFromPassword([]byte("CorrectPassword123!"), bcrypt.DefaultCost)
	require.NoError(t, err)
	userRepo.Users["unavailable-user"] = &models.Usuario{
		IDUsuario:      "user-unavailable",
		Username:       "unavailable-user",
		Correo:         "unavailable@meloop.test",
		ContrasenaHash: string(hashed),
	}

	limiter := repositories.NewLoginAttemptRepository(nil, 5, 20, 15*time.Minute, 15*time.Minute)
	authSrv := services.NewAuthService(
		cfg,
		userRepo,
		NewMockSessionRepository(),
		NewMockPasswordRecoveryRepository(),
		NewMockEmailService(),
		limiter,
	)
	authCtrl := controllers.NewAuthController(authSrv)
	router := gin.New()
	router.POST("/auth/login", authCtrl.Login)

	w, resp := performRequest(router, http.MethodPost, "/auth/login", models.LoginRequest{
		Email:    "unavailable@meloop.test",
		Password: "CorrectPassword123!",
	}, map[string]string{"X-Client-IP": "203.0.113.90"})

	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "SERVICE_UNAVAILABLE", errorCode(resp))
	assert.Empty(t, w.Header().Get("Retry-After"), "503 no es un bloqueo, no debe llevar Retry-After")
}

func TestRedisLoginLimit_BlockCreatedWhenThresholdIsReached(t *testing.T) {
	ctx := context.Background()

	t.Run("account", func(t *testing.T) {
		cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 3, 1000)
		app := setupRedisTestApp(t, cfg)
		blockKey := "auth:fail:acct:" + repositories.HashLoginEmail("threshold@meloop.test") + ":block"

		for i := 1; i <= 2; i++ {
			w, _ := app.login(t, "threshold@meloop.test", "WrongPassword123!", "198.51.100.100")
			require.Equal(t, http.StatusUnauthorized, w.Code, "intento %d", i)
			assert.Empty(t, w.Header().Get("Retry-After"))
			assert.LessOrEqual(t, app.client.PTTL(ctx, blockKey).Val(), time.Duration(0), "no debe haber bloqueo antes del umbral")
		}

		w, _ := app.login(t, "threshold@meloop.test", "WrongPassword123!", "198.51.100.100")
		require.Equal(t, http.StatusUnauthorized, w.Code, "el fallo del umbral sigue siendo 401")
		assert.Greater(t, app.client.PTTL(ctx, blockKey).Val(), time.Duration(0), "el bloqueo se crea en el tercer fallo")

		w, resp := app.login(t, "threshold@meloop.test", "WrongPassword123!", "198.51.100.100")
		require.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
		retryAfterSeconds(t, w)
	})

	t.Run("ip", func(t *testing.T) {
		cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 1000, 3)
		app := setupRedisTestApp(t, cfg)
		blockKey := "auth:fail:ip:198.51.100.101:block"

		for i := 1; i <= 2; i++ {
			email := "threshold-ip-" + strconv.Itoa(i) + "@meloop.test"
			w, _ := app.login(t, email, "WrongPassword123!", "198.51.100.101")
			require.Equal(t, http.StatusUnauthorized, w.Code, "intento %d", i)
			assert.LessOrEqual(t, app.client.PTTL(ctx, blockKey).Val(), time.Duration(0), "no debe haber bloqueo antes del umbral")
		}

		email := "threshold-ip-3@meloop.test"
		w, _ := app.login(t, email, "WrongPassword123!", "198.51.100.101")
		require.Equal(t, http.StatusUnauthorized, w.Code, "el fallo del umbral sigue siendo 401")
		assert.Greater(t, app.client.PTTL(ctx, blockKey).Val(), time.Duration(0), "el bloqueo por IP se crea en el tercer fallo")

		w, resp := app.login(t, "threshold-ip-4@meloop.test", "WrongPassword123!", "198.51.100.101")
		require.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
		retryAfterSeconds(t, w)
	})
}

func TestRedisLoginLimit_CorrectPasswordImmediatelyAfterFifthFailure(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "immediate-user", "immediate@meloop.test", "CorrectPassword123!")

	for i := 1; i <= 5; i++ {
		w, _ := app.login(t, "immediate@meloop.test", "WrongPassword123!", "198.51.100.110")
		require.Equal(t, http.StatusUnauthorized, w.Code, "intento %d", i)
		assert.Empty(t, w.Header().Get("Retry-After"), "el quinto fallo activa el bloqueo pero responde 401")
	}

	w, resp := app.login(t, "immediate@meloop.test", "CorrectPassword123!", "198.51.100.110")
	require.Equal(t, http.StatusTooManyRequests, w.Code, "la contraseña correcta no debe eludir el bloqueo recién creado")
	assert.Equal(t, "TOO_MANY_REQUESTS", errorCode(resp))
	retryAfterSeconds(t, w)
	assert.Empty(t, app.sessionRepo.Sessions)
}

func TestRedisLoginLimit_ConcurrentSuccessAndFailureKeepSessionsConsistent(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 2, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "race-user", "race@meloop.test", "CorrectPassword123!")

	type outcome struct {
		token string
		err   error
	}
	results := make([]outcome, 4)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		password := "WrongPassword123!"
		if i == 0 {
			password = "CorrectPassword123!"
		}
		go func(index int, pass string) {
			defer wg.Done()
			res, err := app.authSrv.Login(
				context.Background(),
				&models.LoginRequest{Email: "race@meloop.test", Password: pass},
				"198.51.100.120",
			)
			if err == nil && res != nil {
				results[index].token = res.SessionToken
			}
			results[index].err = err
		}(i, password)
	}
	wg.Wait()

	successes := 0
	for i, result := range results {
		if result.err == nil {
			successes++
			require.NotEmpty(t, result.token, "resultado %d", i)
			user, err := app.sessionRepo.Get(context.Background(), result.token)
			require.NoError(t, err)
			require.NotNil(t, user, "toda sesión devuelta debe existir en el repositorio")
			continue
		}
		require.Empty(t, result.token, "un error no debe entregar token al cliente")
		require.True(t,
			errors.Is(result.err, services.ErrInvalidCredentials) ||
				errors.As(result.err, new(*services.TooManyAttemptsError)),
			"resultado %d: error inesperado %v", i, result.err,
		)
	}

	require.Len(t, app.sessionRepo.Sessions, successes, "no deben quedar sesiones no entregadas")
	assert.Greater(
		t,
		app.client.PTTL(context.Background(), "auth:fail:acct:"+repositories.HashLoginEmail("race@meloop.test")+":block").Val(),
		time.Duration(0),
		"un login exitoso concurrente no debe eliminar el bloqueo creado por los fallos",
	)
}

func TestRedisLoginLimit_BlockSurvivesConcurrentSuccessfulLogin(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)
	app.addUser(t, "survive-user", "survive@meloop.test", "CorrectPassword123!")

	ctx := context.Background()
	accountWindowKey := "auth:fail:acct:" + repositories.HashLoginEmail("survive@meloop.test")
	blockKey := accountWindowKey + ":block"
	require.NoError(t, app.client.ZAdd(ctx, accountWindowKey, redis.Z{
		Score:  float64(time.Now().UnixMilli()),
		Member: "intento-previo",
	}).Err())

	guarded := &blockBeforeFinalizeLimiter{
		LoginAttemptRepository: app.limiter,
		client:                 app.client,
		blockKey:               blockKey,
	}
	srv := services.NewAuthService(
		app.cfg,
		app.userRepo,
		app.sessionRepo,
		NewMockPasswordRecoveryRepository(),
		NewMockEmailService(),
		guarded,
	)

	_, err := srv.Login(ctx, &models.LoginRequest{
		Email:    "survive@meloop.test",
		Password: "CorrectPassword123!",
	}, "198.51.100.130")

	var tooMany *services.TooManyAttemptsError
	require.ErrorAs(t, err, &tooMany, "el bloqueo creado antes de finalizar debe impedir la autorización")
	assert.Greater(t, tooMany.RetryAfter, time.Duration(0))
	assert.Greater(t, app.client.PTTL(ctx, blockKey).Val(), time.Duration(0), "el bloqueo no debe borrarse")
	assert.EqualValues(t, 1, accountWindowCard(t, app.client, "survive@meloop.test"), "el reinicio no debe ejecutarse con bloqueo activo")
	assert.Empty(t, app.sessionRepo.Sessions, "no debe entregarse ni conservarse sesión")
}

func TestRedisLoginLimit_IPBlockCreatedBeforeFinalizeDeniesSession(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)

	const email = "ip-race@meloop.test"
	const clientIP = "198.51.100.160"
	const password = "CorrectPassword123!"
	app.addUser(t, "ip-race-user", email, password)

	ctx := context.Background()
	for i := 0; i < 2; i++ {
		w, _ := app.login(t, email, "WrongPassword123!", clientIP)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
	require.EqualValues(t, 2, accountWindowCard(t, app.client, email))
	require.EqualValues(t, 2, ipWindowCard(t, app.client, clientIP))

	ipBlockKey := "auth:fail:ip:" + clientIP + ":block"
	guarded := &blocksBeforeFinalizeLimiter{
		LoginAttemptRepository: app.limiter,
		client:                 app.client,
		ipBlockKey:             ipBlockKey,
		ipTTL:                  time.Minute,
	}
	srv := services.NewAuthService(
		app.cfg,
		app.userRepo,
		app.sessionRepo,
		NewMockPasswordRecoveryRepository(),
		NewMockEmailService(),
		guarded,
	)

	res, err := srv.Login(ctx, &models.LoginRequest{Email: email, Password: password}, clientIP)

	var tooMany *services.TooManyAttemptsError
	require.ErrorAs(t, err, &tooMany, "un bloqueo IP creado antes de finalizar debe impedir la autorización")
	assert.True(t, tooMany.IPBlocked)
	assert.False(t, tooMany.AccountBlocked)
	assert.Greater(t, tooMany.RetryAfter, time.Duration(0))
	assert.Nil(t, res, "no debe entregarse sesión")
	assert.Empty(t, app.sessionRepo.Sessions, "no debe permanecer ninguna sesión")
	assert.Greater(t, app.client.PTTL(ctx, ipBlockKey).Val(), time.Duration(0), "el bloqueo IP no debe borrarse")
	assert.EqualValues(t, 2, accountWindowCard(t, app.client, email), "no debe reiniciarse el contador de cuenta")
	assert.EqualValues(t, 2, ipWindowCard(t, app.client, clientIP), "no debe modificarse el contador de IP")
}

func TestRedisLoginLimit_SimultaneousBlocksDuringFinalizeUseLargestRetryAfter(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)

	const email = "simultaneous@meloop.test"
	const clientIP = "198.51.100.161"
	const password = "CorrectPassword123!"
	app.addUser(t, "simultaneous-user", email, password)

	ctx := context.Background()
	accountWindowKey := "auth:fail:acct:" + repositories.HashLoginEmail(email)
	require.NoError(t, app.client.ZAdd(ctx, accountWindowKey, redis.Z{
		Score:  float64(time.Now().UnixMilli()),
		Member: "intento-previo",
	}).Err())

	accountBlockKey := accountWindowKey + ":block"
	ipBlockKey := "auth:fail:ip:" + clientIP + ":block"
	guarded := &blocksBeforeFinalizeLimiter{
		LoginAttemptRepository: app.limiter,
		client:                 app.client,
		accountBlockKey:        accountBlockKey,
		ipBlockKey:             ipBlockKey,
		accountTTL:             10 * time.Second,
		ipTTL:                  3 * time.Second,
	}
	srv := services.NewAuthService(
		app.cfg,
		app.userRepo,
		app.sessionRepo,
		NewMockPasswordRecoveryRepository(),
		NewMockEmailService(),
		guarded,
	)

	res, err := srv.Login(ctx, &models.LoginRequest{Email: email, Password: password}, clientIP)

	var tooMany *services.TooManyAttemptsError
	require.ErrorAs(t, err, &tooMany)
	assert.True(t, tooMany.AccountBlocked)
	assert.True(t, tooMany.IPBlocked)
	assert.GreaterOrEqual(t, tooMany.RetryAfter, 9*time.Second, "debe usar el bloqueo con mayor tiempo restante")
	assert.LessOrEqual(t, tooMany.RetryAfter, 10*time.Second)
	assert.Nil(t, res)
	assert.Empty(t, app.sessionRepo.Sessions)
	assert.Greater(t, app.client.PTTL(ctx, accountBlockKey).Val(), time.Duration(0))
	assert.Greater(t, app.client.PTTL(ctx, ipBlockKey).Val(), time.Duration(0))
	assert.EqualValues(t, 1, accountWindowCard(t, app.client, email), "la ventana de cuenta no debe reiniciarse con bloqueos activos")
}

func TestRedisLoginLimit_NoResidualSessionWhenFinalizationFails(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		blocked bool
	}{
		{name: "finalize_error", err: repositories.ErrLoginLimiterUnavailable},
		{name: "finalize_blocked", blocked: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
			app := setupRedisTestApp(t, cfg)
			app.addUser(t, "cleanup-user", "cleanup@meloop.test", "CorrectPassword123!")

			var deletedTokens []string
			app.sessionRepo.DeleteFunc = func(_ context.Context, token string) error {
				deletedTokens = append(deletedTokens, token)
				delete(app.sessionRepo.Sessions, token)
				return nil
			}

			limiter := &controlledFinalizeLimiter{
				LoginAttemptRepository: app.limiter,
				err:                    tc.err,
				blocked:                tc.blocked,
			}
			srv := services.NewAuthService(
				app.cfg,
				app.userRepo,
				app.sessionRepo,
				NewMockPasswordRecoveryRepository(),
				NewMockEmailService(),
				limiter,
			)

			res, err := srv.Login(context.Background(), &models.LoginRequest{
				Email:    "cleanup@meloop.test",
				Password: "CorrectPassword123!",
			}, "198.51.100.140")

			require.Nil(t, res, "un fallo al finalizar no debe devolver sesión")
			if tc.err != nil {
				require.ErrorIs(t, err, services.ErrLimiterUnavailable)
			} else {
				var tooMany *services.TooManyAttemptsError
				require.ErrorAs(t, err, &tooMany)
			}
			require.Len(t, deletedTokens, 1, "la sesión creada debe eliminarse")
			assert.Empty(t, app.sessionRepo.Sessions)
		})
	}
}

func TestRedisLoginLimit_ClientIPHeaderRequiresValidSignature(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)

	const peerIP = "192.0.2.140"
	const forgedIP = "198.51.100.150"
	const email = "ip-signature@meloop.test"

	// Cabeceras manipuladas por el cliente sin la firma del Gateway: se usa la IP peer.
	w := performLoginWithRemoteAddr(app.router, models.LoginRequest{
		Email:    email,
		Password: "WrongPassword123!",
	}, map[string]string{
		"X-Client-IP":           forgedIP,
		"X-Client-IP-Signature": "forged",
		"X-Forwarded-For":       forgedIP,
		"X-Real-IP":             forgedIP,
	}, peerIP+":54321")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	assert.EqualValues(t, 1, ipWindowCard(t, app.client, peerIP))
	assert.EqualValues(t, 0, ipWindowCard(t, app.client, forgedIP), "la IP falsificada no debe contabilizarse")

	// Con firma válida del Gateway sí se usa la IP aportada.
	w = performLoginWithRemoteAddr(app.router, models.LoginRequest{
		Email:    email,
		Password: "WrongPassword123!",
	}, map[string]string{
		"X-Client-IP":           forgedIP,
		"X-Client-IP-Signature": signTestClientIP(forgedIP),
		"X-Forwarded-For":       "203.0.113.199",
		"X-Real-IP":             "203.0.113.199",
	}, peerIP+":54321")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	assert.EqualValues(t, 1, ipWindowCard(t, app.client, forgedIP), "la IP firmada debe contabilizarse")
	assert.EqualValues(t, 1, ipWindowCard(t, app.client, peerIP), "el contador de la IP peer no debe crecer")
}

func TestRedisLoginLimit_ClientIPHeaderRejectsOtherSecretAndInsecureToken(t *testing.T) {
	cfg := redisTestConfig(15*time.Minute, 15*time.Minute, 5, 1000)
	app := setupRedisTestApp(t, cfg)

	const peerIP = "192.0.2.141"
	const forgedIP = "198.51.100.151"
	const email = "ip-other-secret@meloop.test"
	const otherToken = "other-gateway-token-0123456789abcdef"

	// Firma calculada con otro secreto válido: Auth Service debe usar la IP peer.
	w := performLoginWithRemoteAddr(app.router, models.LoginRequest{
		Email:    email,
		Password: "WrongPassword123!",
	}, map[string]string{
		"X-Client-IP":           forgedIP,
		"X-Client-IP-Signature": signClientIPWithSecret(otherToken, forgedIP),
	}, peerIP+":54321")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	assert.EqualValues(t, 1, ipWindowCard(t, app.client, peerIP))
	assert.EqualValues(t, 0, ipWindowCard(t, app.client, forgedIP), "una firma de otro secreto no debe contabilizarse")

	// Un secreto inseguro conocido tampoco debe aceptarse, aunque la firma coincida.
	const insecureToken = "meloop-dev-gateway-token"
	t.Setenv("INTERNAL_GATEWAY_TOKEN", insecureToken)
	w = performLoginWithRemoteAddr(app.router, models.LoginRequest{
		Email:    email,
		Password: "WrongPassword123!",
	}, map[string]string{
		"X-Client-IP":           forgedIP,
		"X-Client-IP-Signature": signClientIPWithSecret(insecureToken, forgedIP),
	}, peerIP+":54321")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	assert.EqualValues(t, 2, ipWindowCard(t, app.client, peerIP))
	assert.EqualValues(t, 0, ipWindowCard(t, app.client, forgedIP), "un secreto inseguro no debe aceptarse")
}
