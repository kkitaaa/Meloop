package models

import "time"

const (
	FeedModePersonalized = "personalized"
	FeedModeRecent       = "recent"
)

// FeedPost representa la estructura que el frontend recibe para renderizar el feed.
type FeedPost struct {
	ID             string    `json:"id"`
	Content        string    `json:"content"`
	MediaURL       string    `json:"media_url"`
	MusicID        *string   `json:"music_id,omitempty"`
	SongTitle      string    `json:"song_title,omitempty"`
	SongArtist     string    `json:"song_artist,omitempty"`
	SongGenre      string    `json:"song_genre,omitempty"`
	SongSpotifyID  string    `json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	AuthorID       string    `json:"author_id"`
	AuthorUsername string    `json:"author_username"`
	AuthorAvatar   string    `json:"author_avatar"`
	LikesCount     int       `json:"likes_count"`
	IsLiked        bool      `json:"is_liked"`
	CommentsCount  int       `json:"comments_count"`
	Score          float64   `json:"score,omitempty"`
}

// UserMusicPreferences representa las preferencias musicales de un usuario.
type UserMusicPreferences struct {
	Genres  []string `json:"genres"`
	Artists []string `json:"artists"`
	Songs   []string `json:"songs"`
}

type FeedSnapshot struct {
	ID      string   `json:"id"`
	PostIDs []string `json:"post_ids"`
}
