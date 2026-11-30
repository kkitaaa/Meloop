package models

import "time"

type Interaction struct {
	Type     string `json:"type"`
	TargetID int    `json:"target_id"`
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
	UserID       int           `json:"user_id"`
	ExcludedIDs  []string      `json:"excluded_ids,omitempty"`
	Limit        int           `json:"limit"`
	Type         string        `json:"type,omitempty"`
	Preferences  []string      `json:"preferences"`
	Profile      UserProfile   `json:"profile"`
	Interactions []Interaction `json:"interactions"`
}

type RecommendationItem struct {
	ItemID  int     `json:"item_id,omitempty"`
	ItemKey string  `json:"item_key,omitempty"`
	Type    string  `json:"type,omitempty"`
	Name    string  `json:"name,omitempty"`
	Score   float64 `json:"score"`
	Reason  string  `json:"reason"`
}

type RecommendationResponse struct {
	UserID           int                  `json:"user_id"`
	Recommendations  []RecommendationItem `json:"recommendations"`
	Model            string               `json:"model"`
	ModelVersion     string               `json:"model_version"`
	InteractionCount int                  `json:"interaction_count"`
	CalculatedAt     time.Time            `json:"calculated_at,omitempty"`
	FromBackup       bool                 `json:"from_backup"`
}

type RecommendationFeedback struct {
	ID        string    `json:"id"`
	ItemType  string    `json:"item_type"`
	ItemID    string    `json:"item_id"`
	Feedback  string    `json:"feedback"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}
