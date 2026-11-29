package models

type Preference struct {
	ID        int64  `json:"id_preferencia"`
	UserID    string `json:"id_usuario"`
	Type      string `json:"type"`
	SpotifyID string `json:"spotify_id"`
}

type AddPreferenceRequest struct {
	Type      string `json:"type"`
	SpotifyID string `json:"spotify_id"`
}
