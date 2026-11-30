package controllers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/auth-service/models"
	"github.com/meloop/auth-service/services"
	"github.com/meloop/services/common/authz"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/security"
)

type AuthController struct {
	authService services.AuthService
}

func NewAuthController(srv services.AuthService) *AuthController {
	return &AuthController{authService: srv}
}

func (ctrl *AuthController) Register(c *gin.Context) {
	var req models.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	res, err := ctrl.authService.Register(c.Request.Context(), &req)
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			details := map[string]string{
				"field": valErr.Field,
				"issue": valErr.Issue,
			}
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallFieldIssue(valErr),
				valErr.Message,
				details,
			)
			return
		}

		if errors.Is(err, services.ErrUsernameExists) {
			httpresponse.ConflictGin(c, "El nombre de usuario ya está registrado")
			return
		}

		if errors.Is(err, services.ErrEmailExists) {
			httpcall := httpresponse.ConflictGin
			httpcall(c, "El correo electrónico ya está registrado")
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusCreated, res)
}

func httpcallFieldIssue(err *services.ValidationError) string {
	return httpcallValidation
}

const httpcallValidation = httpresponse.ErrValidation

// clientIPFromRequest solo acepta X-Client-IP cuando lleva una firma HMAC válida
// calculada con el secreto compartido con el Gateway. Sin secreto o con firma
// inválida se usa la IP peer: una cabecera aportada por un cliente nunca se
// considera confiable, aunque Auth Service esté expuesto directamente.
func clientIPFromRequest(c *gin.Context) string {
	secret, err := security.LoadInternalGatewayToken()
	if err != nil {
		secret = ""
	}
	value := strings.TrimSpace(c.GetHeader("X-Client-IP"))
	if secret != "" && value != "" {
		expected := signClientIP(secret, value)
		if hmac.Equal([]byte(c.GetHeader("X-Client-IP-Signature")), []byte(expected)) {
			if parsed := net.ParseIP(value); parsed != nil {
				return parsed.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err == nil {
		return host
	}
	return strings.TrimSpace(c.Request.RemoteAddr)
}

func signClientIP(secret, clientIP string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(clientIP))
	return hex.EncodeToString(mac.Sum(nil))
}

func setRetryAfterHeader(c *gin.Context, retryAfter time.Duration) {
	seconds := int(math.Ceil(retryAfter.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	c.Header("Retry-After", strconv.Itoa(seconds))
}

func (ctrl *AuthController) Login(c *gin.Context) {
	var req models.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	res, err := ctrl.authService.Login(c.Request.Context(), &req, clientIPFromRequest(c))
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			details := map[string]string{
				"field": valErr.Field,
				"issue": valErr.Issue,
			}
			httpcall := httpcallValidation
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcall,
				valErr.Message,
				details,
			)
			return
		}

		if errors.Is(err, services.ErrInvalidCredentials) {
			httpresponse.UnauthorizedGin(c, "Credenciales incorrectas")
			return
		}

		var tooMany *services.TooManyAttemptsError
		if errors.As(err, &tooMany) {
			setRetryAfterHeader(c, tooMany.RetryAfter)
		} else if errors.Is(err, services.ErrTooManyAttempts) {
			setRetryAfterHeader(c, 15*time.Minute)
		}
		if errors.As(err, &tooMany) || errors.Is(err, services.ErrTooManyAttempts) {
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusTooManyRequests,
				"TOO_MANY_REQUESTS",
				"Demasiados intentos fallidos de inicio de sesión. Cuenta o dirección IP bloqueadas temporalmente.",
				map[string]string{
					"issue": "too_many_attempts",
				},
			)
			return
		}

		if errors.Is(err, services.ErrLimiterUnavailable) {
			httpresponse.ErrorGin(
				c,
				http.StatusServiceUnavailable,
				"SERVICE_UNAVAILABLE",
				"Servicio de autenticación no disponible temporalmente",
			)
			return
		}

		httpcall := httpresponse.InternalErrorGin
		httpcall(c)
		return

	}

	httpresponse.SuccessGin(c, http.StatusOK, res)
}

// Logout handles POST /auth/logout
func (ctrl *AuthController) Logout(c *gin.Context) {
	token, exists := c.Get("session_token")
	if !exists {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión activa")
		return
	}

	err := ctrl.authService.Logout(c.Request.Context(), token.(string))
	if err != nil {
		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, gin.H{
		"message": "Sesión cerrada correctamente",
	})
}

// Validate handles GET /auth/validate
func (ctrl *AuthController) Validate(c *gin.Context) {
	userValue, exists := c.Get("user")
	if !exists {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión activa")
		return
	}
	user, ok := userValue.(*models.SessionUser)
	if !ok || user == nil {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión activa")
		return
	}

	rawRole, err := ctrl.authService.GetRoleByID(c.Request.Context(), user.ID)
	if err != nil {
		if errors.Is(err, services.ErrAccountSuspended) {
			httpresponse.ForbiddenGin(c, "Cuenta suspendida")
			return
		}
		if errors.Is(err, services.ErrUserNotFound) {
			httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
			return
		}
		httpresponse.ErrorGin(
			c,
			http.StatusServiceUnavailable,
			"DATABASE_UNAVAILABLE",
			"Servicio de usuarios no disponible",
		)
		return
	}

	role, valid := authz.NormalizeRole(rawRole)
	if !valid {
		role = ""
	}

	httpresponse.SuccessGin(c, http.StatusOK, models.ValidateResponse{
		ID:       user.ID,
		Username: user.Username,
		Email:    user.Email,
		Role:     role,
	})
}

func (ctrl *AuthController) Refresh(c *gin.Context) {
	tokenValue, exists := c.Get("session_token")
	token, isString := tokenValue.(string)
	if !exists || !isString || token == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión activa")
		return
	}

	res, err := ctrl.authService.RefreshSession(c.Request.Context(), token)
	if err != nil {
		if errors.Is(err, services.ErrInvalidSession) {
			httpresponse.UnauthorizedGin(c, "Sesión inválida o expirada")
			return
		}
		httpresponse.InternalErrorGin(c)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, res)
}

// ChangePassword maneja la petición de cambio de contraseña (POST /auth/change-password)
func (ctrl *AuthController) ChangePassword(c *gin.Context) {
	userVal, exists := c.Get("user")
	if !exists {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión activa")
		return
	}

	sessionUser, ok := userVal.(*models.SessionUser)
	if !ok || sessionUser == nil || sessionUser.ID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión activa")
		return
	}

	var req models.ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	err := ctrl.authService.ChangePassword(c.Request.Context(), sessionUser.ID, &req)
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			details := map[string]string{
				"field": valErr.Field,
				"issue": valErr.Issue,
			}
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallValidation,
				valErr.Message,
				details,
			)
			return
		}

		if errors.Is(err, services.ErrInvalidCredentials) {
			httpresponse.UnauthorizedGin(c, "La contraseña actual es incorrecta")
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, gin.H{
		"message": "Contraseña actualizada correctamente",
	})
}

// RequestPasswordRecovery maneja la petición de inicio de recuperación de contraseña (POST /auth/password-recovery)
func (ctrl *AuthController) RequestPasswordRecovery(c *gin.Context) {
	var req models.PasswordRecoveryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	err := ctrl.authService.RequestPasswordRecovery(c.Request.Context(), &req)
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			details := map[string]string{
				"field": valErr.Field,
				"issue": valErr.Issue,
			}
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallValidation,
				valErr.Message,
				details,
			)
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, gin.H{
		"message": "Si el correo electrónico está registrado, recibirás un enlace de recuperación",
	})
}

// ResetPassword maneja la petición para restablecer la contraseña mediante token (POST /auth/password-recovery/reset)
func (ctrl *AuthController) ResetPassword(c *gin.Context) {
	var req models.ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Formato JSON de petición inválido")
		return
	}

	err := ctrl.authService.ResetPassword(c.Request.Context(), &req)
	if err != nil {
		var valErr *services.ValidationError
		if errors.As(err, &valErr) {
			details := map[string]string{
				"field": valErr.Field,
				"issue": valErr.Issue,
			}
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallValidation,
				valErr.Message,
				details,
			)
			return
		}

		if errors.Is(err, services.ErrTokenNotFound) {
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallValidation,
				"El token de recuperación es inválido o no existe",
				map[string]string{
					"field": "token",
					"issue": "invalid",
				},
			)
			return
		}

		if errors.Is(err, services.ErrTokenExpired) {
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallValidation,
				"El token de recuperación ha expirado",
				map[string]string{
					"field": "token",
					"issue": "expired",
				},
			)
			return
		}

		if errors.Is(err, services.ErrTokenAlreadyUsed) {
			httpresponse.ErrorWithDetailsGin(
				c,
				http.StatusBadRequest,
				httpcallValidation,
				"El token de recuperación ya ha sido utilizado",
				map[string]string{
					"field": "token",
					"issue": "already_used",
				},
			)
			return
		}

		if errors.Is(err, services.ErrInvalidCredentials) {
			httpresponse.UnauthorizedGin(c, "Credenciales inválidas")
			return
		}

		httpresponse.InternalErrorGin(c)
		return
	}

	httpresponse.SuccessGin(c, http.StatusOK, gin.H{
		"message": "Contraseña restablecida exitosamente",
	})
}
