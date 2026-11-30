package controllers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/services"
)

// AvatarResolver resuelve claves de foto de perfil a URLs firmadas de descarga.
type AvatarResolver interface {
	ResolveProfileImageURLs(ctx context.Context, objectKeys []string) (map[string]string, error)
}

type FriendshipController struct {
	service        services.FriendshipService
	avatarResolver AvatarResolver
}

type friendshipValidator interface {
	ValidateFriendship(context.Context, string, string) error
}

func NewFriendshipController(service services.FriendshipService) *FriendshipController {
	return &FriendshipController{service: service}
const interactionUnavailable = "Interacción no disponible"

func NewFriendshipController(service services.FriendshipService, avatarResolver ...AvatarResolver) *FriendshipController {
	ctrl := &FriendshipController{service: service}
	if len(avatarResolver) > 0 {
		ctrl.avatarResolver = avatarResolver[0]
	}
	return ctrl
}

func (ctrl *FriendshipController) Send(c *gin.Context) {
	var request models.SendFriendRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		httpresponse.BadRequestGin(c, "El campo id_usuario es obligatorio")
		return
	}
	result, err := ctrl.service.SendRequest(c, c.GetString(ContextUserIDKey), request.ReceiverID)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusCreated, result)
}

func (ctrl *FriendshipController) Received(c *gin.Context) {
	result, err := ctrl.service.ReceivedRequests(c, c.GetString(ContextUserIDKey))
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *FriendshipController) Sent(c *gin.Context) {
	result, err := ctrl.service.SentRequests(c, c.GetString(ContextUserIDKey))
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *FriendshipController) Accept(c *gin.Context) {
	ctrl.process(c, func(id string, userID string) (*models.FriendRequest, error) {
		return ctrl.service.AcceptRequest(c, id, userID)
	})
}

func (ctrl *FriendshipController) Reject(c *gin.Context) {
	ctrl.process(c, func(id string, userID string) (*models.FriendRequest, error) {
		return ctrl.service.RejectRequest(c, id, userID)
	})
}

func (ctrl *FriendshipController) Cancel(c *gin.Context) {
	ctrl.process(c, func(id string, userID string) (*models.FriendRequest, error) {
		return ctrl.service.CancelRequest(c, id, userID)
	})
}

func pageLimit(c *gin.Context) (int, bool) {
	limit := 20
	if rawLimit, exists := c.GetQuery("limit"); exists {
		parsedLimit, err := strconv.Atoi(rawLimit)
		if err != nil || parsedLimit <= 0 {
			httpresponse.BadRequestGin(c, "El parámetro limit debe ser un entero positivo")
			return 0, false
		}
		limit = parsedLimit
		if limit > 50 {
			limit = 50
		}
	}

	return limit, true
}

func (ctrl *FriendshipController) ListFriends(c *gin.Context) {
	limit, ok := pageLimit(c)
	if !ok {
		return
	}
	var cursor *models.FriendCursor
	if rawCursor, exists := c.GetQuery("cursor"); exists {
		var err error
		cursor, err = decodeFriendCursor(rawCursor)
		if err != nil {
			httpresponse.ErrorGin(c, http.StatusBadRequest, "INVALID_CURSOR", "El cursor de paginación es inválido")
			return
		}
	}

	result, err := ctrl.service.ListFriends(
		c,
		c.GetString(ContextUserIDKey),
		limit,
		strings.TrimSpace(c.Query("q")),
		cursor,
	)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}

	nextCursor := ""
	if result.HasMore && len(result.Friends) > 0 {
		lastFriend := result.Friends[len(result.Friends)-1]
		nextCursor, err = encodeCursor(models.FriendCursor{
			FechaAmistad: lastFriend.FechaAmistad,
			IDAmistad:    lastFriend.IDAmistad,
		})
		if err != nil {
			httpresponse.InternalErrorGin(c)
			return
		}
	}

	if result.Friends == nil {
		result.Friends = []models.Friend{}
	}

	c.JSON(http.StatusOK, struct {
		Success    bool                    `json:"success"`
		Data       []models.Friend         `json:"data"`
		Error      *httpresponse.ErrorBody `json:"error"`
		NextCursor string                  `json:"next_cursor"`
	}{
		Success:    true,
		Data:       result.Friends,
		NextCursor: nextCursor,
	})
}

func (ctrl *FriendshipController) RemoveFriend(c *gin.Context) {
	targetID := strings.TrimSpace(c.Param("id"))
	if targetID == "" {
		httpresponse.BadRequestGin(c, "El identificador del amigo o amistad es requerido")
		return
	}
	err := ctrl.service.RemoveFriend(c, c.GetString(ContextUserIDKey), targetID)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, gin.H{"mensaje": "Amistad eliminada correctamente"})
}

func (ctrl *FriendshipController) GetFriendProfile(c *gin.Context) {
	targetID := strings.TrimSpace(c.Param("id"))
	if targetID == "" {
		httpresponse.BadRequestGin(c, "El identificador del usuario es requerido")
		return
	}
	result, err := ctrl.service.GetFriendProfile(c, c.GetString(ContextUserIDKey), targetID)
	if err != nil {
		if errors.Is(err, services.ErrBlocked) {
			httpresponse.NotFoundGin(c, "Usuario no encontrado")
			return
		}
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *FriendshipController) GetMutualFriends(c *gin.Context) {
	userID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	targetID := strings.TrimSpace(c.Param("id"))
	limit := 20
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		parsedLimit, err := strconv.Atoi(rawLimit)
		if err != nil || parsedLimit <= 0 || parsedLimit > services.MaxMutualFriendsLimit {
			httpresponse.BadRequestGin(c, "El parámetro limit debe ser un entero entre 1 y 100")
			return
		}
		limit = parsedLimit
	}

	result, err := ctrl.service.GetMutualFriends(c.Request.Context(), userID, targetID, limit, c.Query("cursor"))
	if err != nil {
		switch {
		case errors.Is(err, services.ErrSelfMutualFriends):
			httpresponse.ErrorGin(c, http.StatusBadRequest, "SELF_QUERY", "No puedes consultar amigos en común contigo mismo")
		case errors.Is(err, services.ErrUserNotFound), errors.Is(err, services.ErrBlocked):
			httpresponse.NotFoundGin(c, "Usuario no encontrado")
		case errors.Is(err, services.ErrInvalidPagination):
			httpresponse.BadRequestGin(c, "El cursor no es válido")
		default:
			ctrl.handleError(c, err)
		}
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *FriendshipController) BlockUser(c *gin.Context) {
	var request models.BlockUserRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		httpresponse.BadRequestGin(c, "El campo id_usuario es obligatorio")
		return
	}
	err := ctrl.service.BlockUser(c, c.GetString(ContextUserIDKey), request.BlockedID)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, gin.H{"mensaje": "Usuario bloqueado correctamente"})
}

func (ctrl *FriendshipController) UnblockUser(c *gin.Context) {
	blockedID := strings.TrimSpace(c.Param("id"))
	if blockedID == "" {
		httpresponse.BadRequestGin(c, "El identificador del usuario es requerido")
		return
	}
	if err := ctrl.service.UnblockUser(c, c.GetString(ContextUserIDKey), blockedID); err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, gin.H{"mensaje": "Usuario desbloqueado correctamente"})
}

func (ctrl *FriendshipController) ListBlocked(c *gin.Context) {
	limit, ok := pageLimit(c)
	if !ok {
		return
	}
	var cursor *models.BlockCursor
	if raw := c.Query("cursor"); raw != "" {
		cursor = new(models.BlockCursor)
		if decodeCursor(raw, cursor) != nil || cursor.BlockedAt.IsZero() || strings.TrimSpace(cursor.ID) == "" || len(cursor.ID) > 64 {
			httpresponse.ErrorGin(c, http.StatusBadRequest, "INVALID_CURSOR", "El cursor de paginación es inválido")
			return
		}
	}
	page, err := ctrl.service.ListBlocked(c, c.GetString(ContextUserIDKey), limit, cursor)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	ctrl.resolveBlockedAvatars(c, page.Users)
	next := ""
	if page.Next != nil {
		next, err = encodeCursor(page.Next)
		if err != nil {
			httpresponse.InternalErrorGin(c)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": page.Users, "error": nil, "next_cursor": next})
}

// resolveBlockedAvatars sustituye las claves internas por URLs firmadas. Ante ausencia o fallo,
// deja avatar_url en null; nunca expone la clave de almacenamiento.
func (ctrl *FriendshipController) resolveBlockedAvatars(ctx context.Context, users []models.BlockedUser) {
	keys := make([]string, 0, len(users))
	for _, user := range users {
		if user.AvatarURL != nil && strings.TrimSpace(*user.AvatarURL) != "" {
			keys = append(keys, strings.TrimSpace(*user.AvatarURL))
		}
	}

	urls := map[string]string{}
	if len(keys) > 0 && ctrl.avatarResolver != nil {
		resolved, err := ctrl.avatarResolver.ResolveProfileImageURLs(ctx, keys)
		if err == nil {
			urls = resolved
		}
	}

	for i := range users {
		key := ""
		if users[i].AvatarURL != nil {
			key = strings.TrimSpace(*users[i].AvatarURL)
		}
		url := urls[key]
		if key == "" || url == "" {
			users[i].AvatarURL = nil
			continue
		}
		users[i].AvatarURL = &url
	}
}

func (ctrl *FriendshipController) GetFriendsCount(c *gin.Context) {
	userID := strings.TrimSpace(c.Param("id"))
	if userID == "" {
		httpresponse.BadRequestGin(c, "El identificador del usuario es requerido")
		return
	}
	count, err := ctrl.service.GetFriendsCount(c.Request.Context(), userID)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, gin.H{"count": count})
}

func (ctrl *FriendshipController) ValidateInteraction(c *gin.Context) {
	userID := c.GetString(ContextUserIDKey)
	targetID := strings.TrimSpace(c.Query("id_usuario"))
	if targetID == "" {
		targetID = strings.TrimSpace(c.Query("target_user_id"))
	}
	if targetID == "" {
		var req models.BlockUserRequest
		if err := c.ShouldBindJSON(&req); err == nil {
			targetID = strings.TrimSpace(req.BlockedID)
		}
	}
	if targetID == "" {
		httpresponse.BadRequestGin(c, "El identificador del usuario objetivo es requerido")
		return
	}

	err := ctrl.service.ValidateInteraction(c, userID, targetID)
	if err != nil {
		if errors.Is(err, services.ErrBlocked) {
			httpresponse.ForbiddenGin(c, interactionUnavailable)
			return
		}
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, models.InteractionValidationResponse{
		Allowed: true,
	})
}

func (ctrl *FriendshipController) ValidateFriendship(c *gin.Context) {
	var request struct {
		FriendID string `json:"friend_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		httpresponse.BadRequestGin(c, "El campo friend_id es obligatorio")
		return
	}
	friendID := strings.TrimSpace(request.FriendID)
	if friendID == "" {
		httpresponse.BadRequestGin(c, "El campo friend_id es obligatorio")
		return
	}

	validator, ok := ctrl.service.(friendshipValidator)
	if !ok {
		httpresponse.InternalErrorGin(c)
		return
	}
	err := validator.ValidateFriendship(c.Request.Context(), c.GetString(ContextUserIDKey), friendID)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrBlocked):
			httpresponse.ForbiddenGin(c, "No se puede compartir con un usuario bloqueado")
		case errors.Is(err, services.ErrNotFriends):
			httpresponse.ForbiddenGin(c, "El usuario destinatario no es tu amigo")
		default:
			ctrl.handleError(c, err)
		}
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, gin.H{"friend_id": friendID, "is_friend": true})
}

func (ctrl *FriendshipController) GetFriendSuggestions(c *gin.Context) {
	userID := strings.TrimSpace(c.GetString(ContextUserIDKey))
	if userID == "" {
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
		return
	}
	result, err := ctrl.service.GetFriendSuggestions(c.Request.Context(), userID)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	if result == nil {
		result = []models.FriendSuggestion{}
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *FriendshipController) ExcludeBlockedInternal(c *gin.Context) {
	var req models.ExcludeBlockedRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpresponse.BadRequestGin(c, "Payload JSON inválido: "+err.Error())
		return
	}

	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		userID = strings.TrimSpace(req.IDUsuario)
	}
	if userID == "" {
		httpresponse.BadRequestGin(c, "El identificador del usuario de referencia (user_id) es requerido")
		return
	}

	candidateIDs := req.CandidateIDs
	if len(candidateIDs) == 0 && len(req.Candidatos) > 0 {
		candidateIDs = req.Candidatos
	}
	if candidateIDs == nil {
		candidateIDs = []string{}
	}

	filtered, err := ctrl.service.ExcludeBlocked(c.Request.Context(), userID, candidateIDs)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	if filtered == nil {
		filtered = []string{}
	}

	blocked, err := ctrl.service.GetBlockedCandidateIDs(c.Request.Context(), userID, candidateIDs)
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	if blocked == nil {
		blocked = []string{}
	}

	httpresponse.SuccessGin(c, http.StatusOK, models.ExcludeBlockedResponse{
		CandidateIDs: filtered,
		ExcludedIDs:  blocked,
	})
}

func (ctrl *FriendshipController) process(c *gin.Context, action func(string, string) (*models.FriendRequest, error)) {
	requestID := strings.TrimSpace(c.Param("id"))
	if requestID == "" {
		httpresponse.BadRequestGin(c, "El identificador de la solicitud no es válido")
		return
	}
	result, err := action(requestID, c.GetString(ContextUserIDKey))
	if err != nil {
		ctrl.handleError(c, err)
		return
	}
	httpresponse.SuccessGin(c, http.StatusOK, result)
}

func (ctrl *FriendshipController) handleError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrSelfRequest):
		httpresponse.BadRequestGin(c, "No puedes enviarte una solicitud de amistad a ti mismo")
	case errors.Is(err, services.ErrSelfBlock):
		httpresponse.BadRequestGin(c, "No puedes bloquearte a ti mismo")
	case errors.Is(err, services.ErrInvalidUser):
		httpresponse.UnauthorizedGin(c, "No se encontró sesión de usuario autenticada")
	case errors.Is(err, services.ErrNoMusicalPreferences):
		httpresponse.BadRequestGin(c, "La cuenta no posee preferencias musicales registradas para realizar el cruce")
	case errors.Is(err, services.ErrInsufficientCandidates), errors.Is(err, services.ErrNoCandidates):
		httpresponse.NotFoundGin(c, "No se encontraron candidatos disponibles para sugerencias de amistad")
	case errors.Is(err, services.ErrRequestConflict):
		httpresponse.ConflictGin(c, "Ya existe una solicitud o amistad entre estos usuarios")
	case errors.Is(err, services.ErrBlocked):
		httpresponse.ForbiddenGin(c, interactionUnavailable)
	case errors.Is(err, services.ErrBlockNotFound):
		httpresponse.NotFoundGin(c, "Recurso no encontrado")
	case errors.Is(err, services.ErrRequestNotFound):
		httpresponse.NotFoundGin(c, "Solicitud de amistad no encontrada")
	case errors.Is(err, services.ErrFriendshipNotFound):
		httpresponse.NotFoundGin(c, "Relación de amistad no encontrada")
	case errors.Is(err, services.ErrUserNotFound):
		httpresponse.NotFoundGin(c, "Usuario no encontrado")
	case errors.Is(err, services.ErrNotFriends):
		httpresponse.ForbiddenGin(c, "No existe una relación de amistad con este usuario")
	case errors.Is(err, services.ErrNotReceiver), errors.Is(err, services.ErrNotSender), errors.Is(err, services.ErrNotAuthorized):
		httpresponse.ForbiddenGin(c, "No tienes autorización para realizar esta acción")
	case errors.Is(err, services.ErrRequestProcessed):
		httpresponse.ConflictGin(c, "La solicitud de amistad ya fue procesada")
	default:
		httpresponse.InternalErrorGin(c)
	}
}
