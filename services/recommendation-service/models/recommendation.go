package models

import "time"

type Interaction struct {
	Type     string `json:"type"`
	TargetID string `json:"target_id"`
}

type UserProfile struct {
	Genres           []string `json:"genres"`
	Artists          []string `json:"artists"`
	Songs            []string `json:"songs"`
	InteractionCount int      `json:"-"`
}

type PopularContent struct {
	Type       string
	ID         string
	Name       string
	UsageCount int64
}

type RecommendationRequest struct {
	UserID            string             `json:"user_id"`
	Limit             int                `json:"limit"`
	Type              string             `json:"type,omitempty"`
	Preferences       []string           `json:"preferences"`
	Profile           UserProfile        `json:"profile"`
	Interactions      []Interaction      `json:"interactions"`
	LikedItems        []MusicCatalogItem `json:"liked_items,omitempty"`
	CandidateProfiles []CandidateProfile `json:"candidate_profiles,omitempty"`
	Catalog           []MusicCatalogItem `json:"catalog,omitempty"`
}

type CandidateProfile struct {
	UserID  string      `json:"user_id"`
	Profile UserProfile `json:"profile"`
}

type MusicCatalogItem struct {
	ItemID  string      `json:"item_id"`
	Profile UserProfile `json:"profile"`
}

type RecommendationItem struct {
	ItemID  string  `json:"item_id,omitempty"`
	ItemKey string  `json:"item_key,omitempty"`
	Type    string  `json:"type,omitempty"`
	Name    string  `json:"name,omitempty"`
	Score   float64 `json:"score"`
	Reason  string  `json:"reason"`
}

type RecommendationResponse struct {
	UserID           string               `json:"user_id"`
	Recommendations  []RecommendationItem `json:"recommendations"`
	Model            string               `json:"model"`
	ModelVersion     string               `json:"model_version"`
	InteractionCount int                  `json:"interaction_count"`
	CalculatedAt     time.Time            `json:"calculated_at,omitempty"`
	FromBackup       bool                 `json:"from_backup"`
}
