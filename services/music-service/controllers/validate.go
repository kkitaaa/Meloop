package controllers

import (
	"context"
	"net/http"
	"strings"

	"github.com/meloop/music-service/services"
)

type TrackEnsurer interface {
	EnsureTrack(context.Context, string) error
}

type MusicValidationController struct {
	spotify services.SpotifyValidator
	tracks  TrackEnsurer
}

func NewMusicValidationController(spotify services.SpotifyValidator, tracks TrackEnsurer) *MusicValidationController {
	return &MusicValidationController{spotify: spotify, tracks: tracks}
}

func (c *MusicValidationController) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método no permitido")
		return
	}
	if strings.TrimSpace(r.URL.Query().Get("type")) != "track" || strings.TrimSpace(r.URL.Query().Get("id")) == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Se requiere type=track e id")
		return
	}
	if c.spotify == nil {
		writeError(w, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE", "Spotify no está disponible")
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	exists, err := c.spotify.Exists(r.Context(), "track", id)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE", "Spotify no está disponible")
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "MUSIC_NOT_FOUND", "La canción no existe en Spotify")
		return
	}
	if c.tracks == nil || c.tracks.EnsureTrack(r.Context(), id) != nil {
		writeError(w, http.StatusServiceUnavailable, "MUSIC_UNAVAILABLE", "No se pudo guardar la canción")
		return
	}
	w.WriteHeader(http.StatusOK)
}
