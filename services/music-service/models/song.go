package models

import "time"

// Song representa una canción almacenada en la tabla CANCION del MER
type Song struct {
	ID         string  `json:"id"`
	SpotifyID  *string `json:"spotify_id,omitempty"`
	Title      *string `json:"title,omitempty"`
	ArtistName *string `json:"artist_name,omitempty"`
	PostsCount int     `json:"posts_count"`
}

// AssociatedPost representa una publicación visible vinculada a una canción (CU-10)
type AssociatedPost struct {
	ID             string    `json:"id"`
	AuthorID       string    `json:"author_id"`
	AuthorUsername string    `json:"author_username"`
	Content        string    `json:"content"`
	UrlMultimedia  *string   `json:"url_multimedia,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	LikesCount     int       `json:"likes_count"`
}

// SongDetail devuelve el detalle de la canción junto a sus publicaciones asociadas visibles
type SongDetail struct {
	Song
	AssociatedPosts []AssociatedPost `json:"associated_posts"`
}

// SongSearchFilters encapsula los criterios de búsqueda del catálogo musical
type SongSearchFilters struct {
	Query       string
	Artist      string
	SpotifyID   string
	RequesterID string
	Limit       int
	Offset      int
}

// SongSearchPage representa la respuesta paginada de búsqueda musical
type SongSearchPage struct {
	Items  []Song `json:"items"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
	Total  int    `json:"total"`
}

// CreateSongRequest permite registrar o actualizar una canción en el catálogo local
type CreateSongRequest struct {
	ID         string `json:"id"`
	SpotifyID  string `json:"spotify_id"`
	Title      string `json:"title" binding:"required"`
	ArtistName string `json:"artist_name" binding:"required"`
}
