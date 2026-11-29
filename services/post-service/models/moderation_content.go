package models

import "time"

type ModerationContent struct {
	Exists          bool                      `json:"exists"`
	AuthorID        string                    `json:"author_id"`
	ParentAuthorID  string                    `json:"-"`
	Hidden          bool                      `json:"hidden"`
	Deleted         bool                      `json:"deleted"`
	VisibleToViewer bool                      `json:"visible_to_viewer"`
	PostID          string                    `json:"post_id,omitempty"`
	Snapshot        ModerationContentSnapshot `json:"snapshot"`
}

type ModerationContentSnapshot struct {
	Text      string                    `json:"text"`
	MediaURLs []string                  `json:"media_urls"`
	MusicRef  *ModerationMusicReference `json:"music_ref"`
	CreatedAt time.Time                 `json:"created_at"`
	EditedAt  *time.Time                `json:"edited_at"`
}

type ModerationMusicReference struct {
	Type      string `json:"type"`
	SpotifyID string `json:"spotify_id"`
}
