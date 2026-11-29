package tests

import (
	"encoding/json"
	"net/http"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *PostAndFeedSuite) TestUpdatePost_PST09_At23HoursAllowed() {
	authorID := s.seedUser("", "autor_edicion_23h")

	createRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Contenido original dentro de ventana"
	}`)
	s.assertStatus(createRec, http.StatusCreated)

	var created map[string]any
	require.NoError(s.T(), json.Unmarshal(createRec.Body.Bytes(), &created))
	postID := created["id"].(string)

	// Simulamos que la publicación fue creada hace exactamente 23 horas (< 24h)
	_, err := s.sqlDB.Exec(`
		UPDATE publicacion
		SET fecha_creacion = NOW() - INTERVAL '23 hours'
		WHERE id_publicacion = $1
	`, postID)
	require.NoError(s.T(), err)

	editRec := s.performJSON(http.MethodPut, "/api/v1/posts/"+postID, authorID, `{
		"content": "Contenido editado a las 23 horas"
	}`)
	s.assertStatus(editRec, http.StatusOK)

	var updatedText string
	err = s.sqlDB.QueryRow(`SELECT texto FROM publicacion WHERE id_publicacion = $1`, postID).Scan(&updatedText)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), "Contenido editado a las 23 horas", updatedText)
}

func (s *PostAndFeedSuite) TestUpdatePost_PST09_At25HoursForbidden() {
	authorID := s.seedUser("", "autor_edicion_25h")

	createRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Contenido inmutable tras 24h"
	}`)
	s.assertStatus(createRec, http.StatusCreated)

	var created map[string]any
	require.NoError(s.T(), json.Unmarshal(createRec.Body.Bytes(), &created))
	postID := created["id"].(string)

	// Simulamos que la publicación fue creada hace 25 horas (> 24h)
	_, err := s.sqlDB.Exec(`
		UPDATE publicacion
		SET fecha_creacion = NOW() - INTERVAL '25 hours'
		WHERE id_publicacion = $1
	`, postID)
	require.NoError(s.T(), err)

	editRec := s.performJSON(http.MethodPut, "/api/v1/posts/"+postID, authorID, `{
		"content": "Intento de edición fuera de plazo"
	}`)
	s.assertStatus(editRec, http.StatusForbidden)

	var storedText string
	err = s.sqlDB.QueryRow(`SELECT texto FROM publicacion WHERE id_publicacion = $1`, postID).Scan(&storedText)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), "Contenido inmutable tras 24h", storedText)
}

func (s *PostAndFeedSuite) TestUpdatePost_PST09_ByThirdPartyForbidden() {
	authorID := s.seedUser("", "autor_legitimo")
	intruderID := s.seedUser("", "usuario_tercero")

	createRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Publicación protegida por autoría"
	}`)
	s.assertStatus(createRec, http.StatusCreated)

	var created map[string]any
	require.NoError(s.T(), json.Unmarshal(createRec.Body.Bytes(), &created))
	postID := created["id"].(string)

	editRec := s.performJSON(http.MethodPut, "/api/v1/posts/"+postID, intruderID, `{
		"content": "Intento de edición por un tercero"
	}`)
	s.assertStatus(editRec, http.StatusForbidden)

	var storedText string
	err := s.sqlDB.QueryRow(`SELECT texto FROM publicacion WHERE id_publicacion = $1`, postID).Scan(&storedText)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), "Publicación protegida por autoría", storedText)
}
