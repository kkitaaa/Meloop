package tests

import (
	"encoding/json"
	"net/http"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *PostAndFeedSuite) TestCreatePost_PST01_TextOnly() {
	authorID := s.seedUser("", "autor_texto")

	rec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Publicación de solo texto en Meloop"
	}`)
	s.assertStatus(rec, http.StatusCreated)

	var resp map[string]any
	require.NoError(s.T(), json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.NotEmpty(s.T(), resp["id"])
	assert.Equal(s.T(), authorID, resp["author_id"])
	assert.Equal(s.T(), "Publicación de solo texto en Meloop", resp["content"])

	var count int
	err := s.sqlDB.QueryRow(`SELECT COUNT(*) FROM publicacion WHERE id_usuario = $1`, authorID).Scan(&count)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)
}

func (s *PostAndFeedSuite) TestCreatePost_PST01_WithAttachments() {
	authorID := s.seedUser("", "autor_media")
	mediaURL := "http://localhost:9000/meloop-media/portada-album.jpg"

	rec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Publicación con imagen adjunta",
		"media_urls": ["`+mediaURL+`"]
	}`)
	s.assertStatus(rec, http.StatusCreated)

	var resp map[string]any
	require.NoError(s.T(), json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(s.T(), mediaURL, resp["url_multimedia"])
	assert.Empty(s.T(), s.mediaSpy.Deleted(), "No deben eliminarse adjuntos cuando la inserción es exitosa")
}

func (s *PostAndFeedSuite) TestCreatePost_PST01_WithValidMusic() {
	authorID := s.seedUser("", "autor_musica_valida")
	songID := s.seedSong("", "4cOdK2wGLETKBW3PvgPWqT", "Never Gonna Give You Up", "Rick Astley")

	rec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Escuchando este clásico",
		"music_id": "`+songID+`",
		"music_references": [
			{
				"provider": "spotify",
				"reference_id": "4cOdK2wGLETKBW3PvgPWqT",
				"reference_type": "track",
				"title": "Never Gonna Give You Up"
			}
		]
	}`)
	s.assertStatus(rec, http.StatusCreated)

	var storedSongID string
	err := s.sqlDB.QueryRow(`SELECT id_cancion FROM publicacion WHERE id_usuario = $1`, authorID).Scan(&storedSongID)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), songID, storedSongID)
}

func (s *PostAndFeedSuite) TestCreatePost_PST01_WithInvalidMusic() {
	authorID := s.seedUser("", "autor_musica_invalida")

	// Caso A: referencia musical con spotify_id inválido (menos de 22 caracteres)
	recRef := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Post con referencia inválida",
		"music_references": [
			{
				"provider": "spotify",
				"reference_id": "id-corto-invalido",
				"reference_type": "track"
			}
		]
	}`)
	s.assertStatus(recRef, http.StatusBadRequest)

	// Caso B: music_id inexistente en el catálogo CANCION
	recID := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Post con canción inexistente",
		"music_id": "cancion-inexistente-999"
	}`)
	s.assertStatus(recID, http.StatusBadRequest)

	var count int
	err := s.sqlDB.QueryRow(`SELECT COUNT(*) FROM publicacion WHERE id_usuario = $1`, authorID).Scan(&count)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), 0, count, "No debe persistirse ninguna publicación con música inválida")
}

func (s *PostAndFeedSuite) TestCreatePost_PST01_InsertFailureDeletesAttachments() {
	// Usuario inexistente fuerza un fallo real de integridad referencial (FK) al insertar en publicacion
	nonExistentAuthor := "usuario-inexistente-fk-fail"
	attachedURL := "http://localhost:9000/meloop-media/audio-fallido.mp3"

	rec := s.performJSON(http.MethodPost, "/api/v1/posts", nonExistentAuthor, `{
		"content": "Publicación que fallará al insertar en BD",
		"media_urls": ["`+attachedURL+`"]
	}`)
	s.assertStatus(rec, http.StatusInternalServerError)

	deleted := s.mediaSpy.Deleted()
	require.Len(s.T(), deleted, 1, "Los archivos adjuntos deben eliminarse cuando falla la inserción en BD")
	assert.Equal(s.T(), attachedURL, deleted[0])

	var count int
	err := s.sqlDB.QueryRow(`SELECT COUNT(*) FROM publicacion`).Scan(&count)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), 0, count)
}
