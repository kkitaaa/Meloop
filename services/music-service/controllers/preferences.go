package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/meloop/music-service/models"
	"github.com/meloop/music-service/repositories"
	"github.com/meloop/music-service/services"
)

type PreferenceController struct{ service *services.PreferenceService }

func NewPreferenceController(service *services.PreferenceService) *PreferenceController {
	return &PreferenceController{service: service}
}
func (c *PreferenceController) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.Header.Get("X-Authenticated-User-ID"))
	if userID == "" {
		writeError(w, 401, "UNAUTHORIZED", "Se requiere una sesión autenticada")
		return
	}
	if strings.TrimSuffix(r.URL.Path, "/") == "/v1/users/me/music-preferences" {
		switch r.Method {
		case http.MethodPost:
			c.add(w, r, userID)
		case http.MethodGet:
			c.list(w, r, userID)
		default:
			w.Header().Set("Allow", "GET, POST")
			writeError(w, 405, "METHOD_NOT_ALLOWED", "Método no permitido")
		}
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/users/me/music-preferences/") && r.Method == http.MethodDelete {
		id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/v1/users/me/music-preferences/"), 10, 64)
		if err != nil || id < 1 {
			writeError(w, 400, "INVALID_ID", "Identificador inválido")
			return
		}
		deleted, err := c.service.Delete(r.Context(), userID, id)
		if err != nil {
			writeError(w, 500, "INTERNAL_ERROR", "No se pudo eliminar la preferencia")
			return
		}
		if !deleted {
			writeError(w, 404, "NOT_FOUND", "Preferencia no encontrada")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, 404, "NOT_FOUND", "Ruta no encontrada")
}
func (c *PreferenceController) add(w http.ResponseWriter, r *http.Request, userID string) {
	var body models.AddPreferenceRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeError(w, 400, "INVALID_REQUEST", "Cuerpo inválido")
		return
	}
	p, err := c.service.Add(r.Context(), userID, body)
	switch {
	case errors.Is(err, services.ErrInvalid):
		writeError(w, 400, "INVALID_REQUEST", "Tipo o elemento inválido")
	case errors.Is(err, services.ErrNotFound):
		writeError(w, 404, "NOT_FOUND", "El elemento no existe en Spotify")
	case errors.Is(err, repositories.ErrDuplicate):
		writeError(w, 409, "ALREADY_EXISTS", "La preferencia ya existe")
	case errors.Is(err, services.ErrLimit):
		writeError(w, 422, "PREFERENCE_LIMIT", "Se alcanzó el límite de preferencias para este tipo")
	case err != nil:
		writeError(w, 502, "DEPENDENCY_ERROR", "No se pudo validar o publicar la preferencia")
	default:
		writeJSON(w, 201, p)
	}
}
func (c *PreferenceController) list(w http.ResponseWriter, r *http.Request, userID string) {
	items, err := c.service.List(r.Context(), userID, r.URL.Query().Get("type"))
	if errors.Is(err, services.ErrInvalid) {
		writeError(w, 400, "INVALID_TYPE", "Tipo de preferencia inválido")
		return
	}
	if err != nil {
		writeError(w, 500, "INTERNAL_ERROR", "No se pudieron listar las preferencias")
		return
	}
	writeJSON(w, 200, items)
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}
