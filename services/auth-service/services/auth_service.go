package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/meloop/auth-service/config"
	"github.com/meloop/auth-service/models"
	"github.com/meloop/auth-service/repositories"
	"github.com/meloop/services/common/authz"
	"github.com/meloop/services/common/logging"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrUsernameExists     = errors.New("USERNAME_EXISTS")
	ErrEmailExists        = errors.New("EMAIL_EXISTS")
	ErrInvalidCredentials = errors.New("INVALID_CREDENTIALS")
	ErrInvalidSession     = errors.New("INVALID_SESSION")
	ErrTooManyAttempts    = errors.New("TOO_MANY_ATTEMPTS")
	ErrLimiterUnavailable = errors.New("LIMITER_UNAVAILABLE")
	ErrTokenNotFound      = errors.New("TOKEN_NOT_FOUND")
	ErrTokenExpired       = errors.New("TOKEN_EXPIRED")
	ErrTokenAlreadyUsed   = errors.New("TOKEN_ALREADY_USED")
	ErrUserNotFound       = repositories.ErrUserNotFound
	ErrAccountSuspended   = repositories.ErrAccountSuspended
)

// TooManyAttemptsError transporta el tiempo restante de bloqueo y el tipo de
// bloqueo hasta el controlador, que debe emitir el encabezado Retry-After.
type TooManyAttemptsError struct {
	RetryAfter     time.Duration
	AccountBlocked bool
	IPBlocked      bool
}

func (e *TooManyAttemptsError) Error() string {
	return ErrTooManyAttempts.Error()
}

// Is mantiene compatibilidad con errors.Is(err, ErrTooManyAttempts).
func (e *TooManyAttemptsError) Is(target error) bool {
	return target == ErrTooManyAttempts
}

var authLogger = logging.New("auth-service")

// dummyPasswordHash es un hash bcrypt válido con bcrypt.DefaultCost. Se usa
// para igualar el coste computacional cuando el correo no existe (RF-02).
const dummyPasswordHash = "$2a$10$u5aTafv1cHntNLusF9sfju7Hbf5.xq07ehlxI7KslHfSK4rQIHsXW"

func logNewLoginBlocks(decision *repositories.LoginAttemptDecision) {
	if decision == nil || (!decision.NewAccountBlock && !decision.NewIPBlock) {
		return
	}
	blockType := "ip"
	if decision.NewAccountBlock && decision.NewIPBlock {
		blockType = "account_and_ip"
	} else if decision.NewAccountBlock {
		blockType = "account"
	}
	authLogger.Info(
		"login_block_created",
		"block_type", blockType,
		"duration_seconds", decision.RetryAfter.Seconds(),
		"duration_ms", decision.RetryAfter.Milliseconds(),
	)
}

type ValidationError struct {
	Field   string `json:"field"`
	Issue   string `json:"issue"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string {
	return e.Message
}

type AuthService interface {
	Register(ctx context.Context, req *models.RegisterRequest) (*models.RegisterResponse, error)
	Login(ctx context.Context, req *models.LoginRequest, clientIP string) (*models.LoginResponse, error)
	Logout(ctx context.Context, token string) error
	ValidateSession(ctx context.Context, token string) (*models.SessionUser, error)
	GetRoleByID(ctx context.Context, userID string) (string, error)
	RefreshSession(ctx context.Context, token string) (*models.LoginResponse, error)
	ChangePassword(ctx context.Context, userID string, req *models.ChangePasswordRequest) error
	RequestPasswordRecovery(ctx context.Context, req *models.PasswordRecoveryRequest) error
	ResetPassword(ctx context.Context, req *models.ResetPasswordRequest) error
}

type authService struct {
	config        *config.Config
	repo          repositories.UserRepository
	sessionRepo   repositories.SessionRepository
	recoveryRepo  repositories.PasswordRecoveryRepository
	emailService  EmailService
	loginAttempts repositories.LoginAttemptRepository
}

func NewAuthService(
	cfg *config.Config,
	repo repositories.UserRepository,
	sessionRepo repositories.SessionRepository,
	recoveryRepo repositories.PasswordRecoveryRepository,
	emailService EmailService,
	loginAttempts repositories.LoginAttemptRepository,
) AuthService {
	return &authService{
		config:        cfg,
		repo:          repo,
		sessionRepo:   sessionRepo,
		recoveryRepo:  recoveryRepo,
		emailService:  emailService,
		loginAttempts: loginAttempts,
	}
}

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

func (s *authService) Register(ctx context.Context, req *models.RegisterRequest) (*models.RegisterResponse, error) {
	if req.Username == "" {
		return nil, &ValidationError{Field: "username", Issue: "required", Message: "El nombre de usuario es obligatorio"}
	}
	if len(req.Username) > 50 {
		return nil, &ValidationError{Field: "username", Issue: "too_long", Message: "El nombre de usuario no puede superar los 50 caracteres"}
	}

	if req.Email == "" {
		return nil, &ValidationError{Field: "email", Issue: "required", Message: "El correo electrónico es obligatorio"}
	}
	if len(req.Email) > 255 {
		return nil, &ValidationError{Field: "email", Issue: "too_long", Message: "El correo electrónico no puede superar los 255 caracteres"}
	}
	if !emailRegex.MatchString(req.Email) {
		return nil, &ValidationError{Field: "email", Issue: "invalid_format", Message: "El correo electrónico no tiene un formato válido"}
	}

	if req.Password == "" {
		return nil, &ValidationError{Field: "password", Issue: "required", Message: "La contraseña es obligatoria"}
	}
	if len(req.Password) > 72 {
		return nil, &ValidationError{Field: "password", Issue: "too_long", Message: "La contraseña no puede superar los 72 caracteres"}
	}
	if len(req.Password) < s.config.PasswordMinLength {
		return nil, &ValidationError{
			Field:   "password",
			Issue:   "too_short",
			Message: fmt.Sprintf("La contraseña debe tener al menos %d caracteres", s.config.PasswordMinLength),
		}
	}

	// RN-08: Edad mínima de 13 años
	if birthDateStr := req.GetBirthDate(); birthDateStr != "" {
		parsedDate, err := time.Parse("2006-01-02", birthDateStr)
		if err != nil {
			return nil, &ValidationError{
				Field:   "fecha_nacimiento",
				Issue:   "invalid_format",
				Message: "La fecha de nacimiento no tiene un formato válido (YYYY-MM-DD)",
			}
		}
		now := time.Now().UTC()
		thirteenthBirthday := parsedDate.AddDate(13, 0, 0)
		if thirteenthBirthday.After(now) {
			return nil, &ValidationError{
				Field:   "fecha_nacimiento",
				Issue:   "underage",
				Message: "Debes tener al menos 13 años para registrarte (RN-08)",
			}
		}
	}

	existingUser, err := s.repo.GetByUsername(ctx, req.Username)
	if err != nil {
		return nil, err
	}
	if existingUser != nil {
		return nil, ErrUsernameExists
	}

	existingEmail, err := s.repo.GetByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}
	if existingEmail != nil {
		return nil, ErrEmailExists
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	usuario := &models.Usuario{
		Username:       req.Username,
		Correo:         req.Email,
		ContrasenaHash: string(hashed),
		IDNivel:        nil,
		Experiencia:    0,
	}

	if err := s.repo.Create(ctx, usuario); err != nil {
		if isUniqueViolation(err) {
			errStr := strings.ToLower(err.Error())
			if strings.Contains(errStr, "username") {
				return nil, ErrUsernameExists
			}
			if strings.Contains(errStr, "correo") || strings.Contains(errStr, "email") {
				return nil, ErrEmailExists
			}
			return nil, errors.New("el nombre de usuario o correo ya está registrado")
		}
		return nil, err
	}

	return &models.RegisterResponse{
		ID:       usuario.IDUsuario,
		Username: usuario.Username,
		Email:    usuario.Correo,
	}, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	errStr := strings.ToLower(err.Error())
	return strings.Contains(errStr, "23505") || strings.Contains(errStr, "unique constraint") || strings.Contains(errStr, "duplicate key")
}

func limiterError(err error) error {
	if errors.Is(err, repositories.ErrLoginLimiterUnavailable) {
		return ErrLimiterUnavailable
	}
	return fmt.Errorf("login attempt storage: %w", err)
}

func tooManyAttemptsError(decision *repositories.LoginAttemptDecision) error {
	return &TooManyAttemptsError{
		RetryAfter:     decision.RetryAfter,
		AccountBlocked: decision.AccountBlocked,
		IPBlocked:      decision.IPBlocked,
	}
}

// recordFailedLogin contabiliza el fallo en Redis. El fallo que alcanza el
// umbral crea el bloqueo y se registra en logs, pero sigue respondiendo 401;
// el siguiente intento ya encontrará el bloqueo activo y responderá 429.
func (s *authService) recordFailedLogin(ctx context.Context, email, clientIP string) (*models.LoginResponse, error) {
	decision, err := s.loginAttempts.RecordFailure(ctx, email, clientIP)
	if err != nil {
		return nil, limiterError(err)
	}
	if decision.Blocked {
		logNewLoginBlocks(decision)
		if decision.NewAccountBlock || decision.NewIPBlock {
			return nil, ErrInvalidCredentials
		}
		return nil, tooManyAttemptsError(decision)
	}
	return nil, ErrInvalidCredentials
}

// discardSession evita dejar una sesión creada si la finalización del login falla.
func (s *authService) discardSession(ctx context.Context, token string) {
	if err := s.sessionRepo.Delete(ctx, token); err != nil {
		authLogger.Warn("login_session_cleanup_failed", "error", err)
	}
}

func (s *authService) Login(
	ctx context.Context,
	req *models.LoginRequest,
	clientIP string,
) (*models.LoginResponse, error) {
	if req.Email == "" {
		return nil, &ValidationError{Field: "email", Issue: "required", Message: "El correo electrónico es obligatorio"}
	}
	if req.Password == "" {
		return nil, &ValidationError{Field: "password", Issue: "required", Message: "La contraseña es obligatoria"}
	}

	// RF-02: comprobar ambos bloqueos antes de consultar la cuenta o validar
	// la contraseña. Con bloqueo activo, una contraseña correcta también se
	// rechaza con 429.
	decision, err := s.loginAttempts.CheckBlocks(ctx, req.Email, clientIP)
	if err != nil {
		return nil, limiterError(err)
	}
	if decision.Blocked {
		return nil, tooManyAttemptsError(decision)
	}

	usuario, err := s.repo.GetByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}

	if usuario == nil {
		// Mismo coste bcrypt que una contraseña real para no revelar si la cuenta existe.
		_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(req.Password))
		return s.recordFailedLogin(ctx, req.Email, clientIP)
	}

	err = bcrypt.CompareHashAndPassword([]byte(usuario.ContrasenaHash), []byte(req.Password))
	if err != nil {
		return s.recordFailedLogin(ctx, req.Email, clientIP)
	}

	if err := s.repo.UpdateLastLogin(ctx, usuario.IDUsuario); err != nil {
		return nil, fmt.Errorf("failed to update last login: %w", err)
	}

	// Revisión final antes de autorizar: otro intento concurrente pudo crear
	// un bloqueo mientras se validaban las credenciales.
	finalCheck, err := s.loginAttempts.CheckBlocks(ctx, req.Email, clientIP)
	if err != nil {
		return nil, limiterError(err)
	}
	if finalCheck.Blocked {
		return nil, tooManyAttemptsError(finalCheck)
	}

	token, err := generateSessionToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate session token: %w", err)
	}

	sessionUser := &models.SessionUser{
		ID:       usuario.IDUsuario,
		Username: usuario.Username,
		Email:    usuario.Correo,
	}

	if err := s.sessionRepo.Create(ctx, token, sessionUser, s.config.SessionTTL); err != nil {
		return nil, fmt.Errorf("failed to save session in redis: %w", err)
	}

	// Finalización condicional y atómica: comprueba de nuevo ambos bloqueos y
	// borra solo la ventana de cuenta. No elimina bloqueos creados entre la
	// revisión final y este momento, y no modifica la ventana por IP.
	finalizeDecision, err := s.loginAttempts.FinalizeLogin(ctx, req.Email, clientIP)
	if err != nil {
		s.discardSession(ctx, token)
		return nil, limiterError(err)
	}
	if finalizeDecision.Blocked {
		s.discardSession(ctx, token)
		return nil, tooManyAttemptsError(finalizeDecision)
	}

	expiresInSeconds := int(s.config.SessionTTL.Seconds())

	return &models.LoginResponse{
		SessionToken: token,
		ExpiresIn:    expiresInSeconds,
		User:         *sessionUser,
	}, nil
}

func (s *authService) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.sessionRepo.Delete(ctx, token)
}

func (s *authService) ValidateSession(ctx context.Context, token string) (*models.SessionUser, error) {
	if token == "" {
		return nil, ErrInvalidSession
	}
	user, err := s.sessionRepo.Get(ctx, token)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrInvalidSession
	}
	return user, nil
}

// GetRoleByID consulta el rol vigente en PostgreSQL y devuelve solo valores
// canónicos. Los roles desconocidos se traducen a cadena vacía para no
// conceder permisos.
func (s *authService) GetRoleByID(ctx context.Context, userID string) (string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", nil
	}
	if s.repo == nil {
		return "", errors.New("user repository is not initialized")
	}

	rawRole, err := s.repo.GetRoleByID(ctx, userID)
	if err != nil {
		return "", err
	}
	role, ok := authz.NormalizeRole(rawRole)
	if !ok {
		return "", nil
	}
	return role, nil
}

func (s *authService) RefreshSession(
	ctx context.Context,
	token string,
) (*models.LoginResponse, error) {
	if token == "" {
		return nil, ErrInvalidSession
	}

	user, err := s.sessionRepo.Get(ctx, token)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrInvalidSession
	}

	renewed, err := s.sessionRepo.Renew(ctx, token, user.ID, s.config.SessionTTL)
	if err != nil {
		return nil, err
	}
	if !renewed {
		return nil, ErrInvalidSession
	}

	return &models.LoginResponse{
		SessionToken: token,
		ExpiresIn:    int(s.config.SessionTTL.Seconds()),
		User:         *user,
	}, nil
}

func generateSessionToken() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ChangePassword actualiza la contraseña del usuario tras validar las credenciales actuales
func (s *authService) ChangePassword(ctx context.Context, userID string, req *models.ChangePasswordRequest) error {
	if userID == "" {
		return ErrInvalidCredentials
	}
	if req == nil {
		return &ValidationError{
			Field:   "current_password",
			Issue:   "required",
			Message: "La contraseña actual es obligatoria",
		}
	}
	if req.CurrentPassword == "" {
		return &ValidationError{
			Field:   "current_password",
			Issue:   "required",
			Message: "La contraseña actual es obligatoria",
		}
	}
	if req.NewPassword == "" {
		return &ValidationError{
			Field:   "new_password",
			Issue:   "required",
			Message: "La nueva contraseña es obligatoria",
		}
	}
	if len(req.NewPassword) < s.config.PasswordMinLength {
		return &ValidationError{
			Field:   "new_password",
			Issue:   "too_short",
			Message: fmt.Sprintf("La nueva contraseña debe tener al menos %d caracteres", s.config.PasswordMinLength),
		}
	}
	if len(req.NewPassword) > 72 {
		return &ValidationError{
			Field:   "new_password",
			Issue:   "too_long",
			Message: "La nueva contraseña no puede superar los 72 caracteres",
		}
	}
	if req.NewPassword == req.CurrentPassword {
		return &ValidationError{
			Field:   "new_password",
			Issue:   "same_as_current",
			Message: "La nueva contraseña no puede ser igual a la contraseña actual",
		}
	}

	usuario, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if usuario == nil {
		return ErrInvalidCredentials
	}

	err = bcrypt.CompareHashAndPassword([]byte(usuario.ContrasenaHash), []byte(req.CurrentPassword))
	if err != nil {
		return ErrInvalidCredentials
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("fallo al generar hash de contraseña: %w", err)
	}

	return s.repo.UpdatePassword(ctx, userID, string(hashed))
}

var (
	lowercaseRegex = regexp.MustCompile(`[a-z]`)
	uppercaseRegex = regexp.MustCompile(`[A-Z]`)
	digitRegex     = regexp.MustCompile(`[0-9]`)
)

// validatePasswordPolicy valida las reglas de seguridad de contraseña según RN-19
func validatePasswordPolicy(password, fieldName string, minLength int, username, email string) error {
	if password == "" {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "required",
			Message: "La contraseña es obligatoria",
		}
	}
	if len(password) < minLength {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "too_short",
			Message: fmt.Sprintf("La contraseña debe tener al menos %d caracteres", minLength),
		}
	}
	if len(password) > 72 {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "too_long",
			Message: "La contraseña no puede superar los 72 caracteres",
		}
	}
	if !lowercaseRegex.MatchString(password) {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "missing_lowercase",
			Message: "La contraseña debe contener al menos una letra minúscula",
		}
	}
	if !uppercaseRegex.MatchString(password) {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "missing_uppercase",
			Message: "La contraseña debe contener al menos una letra mayúscula",
		}
	}
	if !digitRegex.MatchString(password) {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "missing_digit",
			Message: "La contraseña debe contener al menos un dígito",
		}
	}
	if username != "" && strings.EqualFold(password, username) {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "matches_username",
			Message: "La contraseña no puede coincidir con el nombre de usuario",
		}
	}
	if email != "" && strings.EqualFold(password, email) {
		return &ValidationError{
			Field:   fieldName,
			Issue:   "matches_email",
			Message: "La contraseña no puede coincidir con el correo registrado",
		}
	}
	return nil
}

// ValidatePasswordPolicy exporta la validación de políticas de contraseña según RN-19
func ValidatePasswordPolicy(password, fieldName string, minLength int, username, email string) error {
	return validatePasswordPolicy(password, fieldName, minLength, username, email)
}

func generateSecureToken(byteLength int) (string, error) {
	b := make([]byte, byteLength)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// RequestPasswordRecovery implementa la solicitud de recuperación de acceso (RF-04)
func (s *authService) RequestPasswordRecovery(ctx context.Context, req *models.PasswordRecoveryRequest) error {
	if req == nil || req.Email == "" {
		return &ValidationError{
			Field:   "email",
			Issue:   "required",
			Message: "El correo electrónico es obligatorio",
		}
	}
	if len(req.Email) > 255 {
		return &ValidationError{
			Field:   "email",
			Issue:   "too_long",
			Message: "El correo electrónico no puede superar los 255 caracteres",
		}
	}
	if !emailRegex.MatchString(req.Email) {
		return &ValidationError{
			Field:   "email",
			Issue:   "invalid_format",
			Message: "El correo electrónico no tiene un formato válido",
		}
	}

	user, err := s.repo.GetByEmail(ctx, req.Email)
	if err != nil {
		return err
	}

	// Seguridad: No revelar si el correo está registrado o no (respuesta idéntica)
	if user == nil {
		_ = hashToken(req.Email)
		return nil
	}

	rawToken, err := generateSecureToken(32)
	if err != nil {
		return fmt.Errorf("failed to generate recovery token: %w", err)
	}

	tokenHash := hashToken(rawToken)
	recoveryID, err := generateSecureToken(16)
	if err != nil {
		recoveryID = rawToken[:32]
	}

	now := time.Now()
	recoveryRecord := &models.PasswordRecoveryToken{
		IDRecuperacion: recoveryID,
		IDUsuario:      user.IDUsuario,
		TokenHash:      tokenHash,
		ExpiraEn:       now.Add(s.config.RecoveryTokenTTL),
		Usado:          false,
		CreadoEn:       now,
	}

	if s.recoveryRepo != nil {
		if err := s.recoveryRepo.CreateToken(ctx, recoveryRecord); err != nil {
			return fmt.Errorf("failed to persist recovery token: %w", err)
		}
	}

	recoveryLink := fmt.Sprintf("%s%s", s.config.RecoveryURLBase, rawToken)
	if s.emailService != nil {
		if err := s.emailService.SendPasswordRecoveryEmail(ctx, user.Correo, recoveryLink); err != nil {
			return fmt.Errorf("failed to send recovery email: %w", err)
		}
	}

	return nil
}

// ResetPassword implementa el restablecimiento de contraseña utilizando el token de recuperación (RF-04)
func (s *authService) ResetPassword(ctx context.Context, req *models.ResetPasswordRequest) error {
	if req == nil {
		return &ValidationError{
			Field:   "token",
			Issue:   "required",
			Message: "El token de recuperación es obligatorio",
		}
	}
	trimmedToken := strings.TrimSpace(req.Token)
	if trimmedToken == "" {
		return &ValidationError{
			Field:   "token",
			Issue:   "required",
			Message: "El token de recuperación es obligatorio",
		}
	}
	if req.NewPassword == "" {
		return &ValidationError{
			Field:   "new_password",
			Issue:   "required",
			Message: "La nueva contraseña es obligatoria",
		}
	}

	if s.recoveryRepo == nil {
		return errors.New("recovery repository is not initialized")
	}

	tokenHash := hashToken(trimmedToken)
	record, err := s.recoveryRepo.GetTokenByHash(ctx, tokenHash)
	if err != nil {
		return err
	}
	if record == nil {
		return ErrTokenNotFound
	}

	if record.Usado {
		return ErrTokenAlreadyUsed
	}

	if record.ExpiraEn.Before(time.Now()) {
		return ErrTokenExpired
	}

	user, err := s.repo.GetByID(ctx, record.IDUsuario)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrInvalidCredentials
	}

	// Validar política de seguridad de contraseñas RN-19
	if err := validatePasswordPolicy(req.NewPassword, "new_password", s.config.PasswordMinLength, user.Username, user.Correo); err != nil {
		return err
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	if err := s.repo.UpdatePassword(ctx, user.IDUsuario, string(hashed)); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	if err := s.recoveryRepo.MarkTokenAsUsed(ctx, record.IDRecuperacion); err != nil {
		return fmt.Errorf("failed to mark recovery token as used: %w", err)
	}

	// Invalidar todas las sesiones anteriores activas del usuario
	if s.sessionRepo != nil {
		if err := s.sessionRepo.DeleteByUserID(ctx, user.IDUsuario); err != nil {
			return fmt.Errorf("failed to invalidate active sessions: %w", err)
		}
	}

	return nil
}
