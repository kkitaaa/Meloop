package tests

import (
	"encoding/json"
	"net/http"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *PostAndFeedSuite) TestLikes_P06_DoubleLikeCreatesSingleRecord() {
	authorID := s.seedUser("", "autor_post_like")
	likerID := s.seedUser("", "usuario_liker")

	createRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Publicación para probar idempotencia de likes"
	}`)
	s.assertStatus(createRec, http.StatusCreated)

	var created map[string]any
	require.NoError(s.T(), json.Unmarshal(createRec.Body.Bytes(), &created))
	postID := created["id"].(string)

	// Primer like -> 201 Created, contador = 1
	firstLike := s.performJSON(http.MethodPost, "/posts/"+postID+"/likes", likerID, "")
	s.assertStatus(firstLike, http.StatusCreated)

	var firstBody map[string]any
	require.NoError(s.T(), json.Unmarshal(firstLike.Body.Bytes(), &firstBody))
	assert.Equal(s.T(), false, firstBody["already_liked"])
	assert.EqualValues(s.T(), 1, firstBody["like_count"])

	// Segundo like del mismo usuario -> idempotente (200 OK), sigue existiendo un solo registro
	secondLike := s.performJSON(http.MethodPost, "/posts/"+postID+"/likes", likerID, "")
	s.assertStatus(secondLike, http.StatusOK)

	var secondBody map[string]any
	require.NoError(s.T(), json.Unmarshal(secondLike.Body.Bytes(), &secondBody))
	assert.Equal(s.T(), true, secondBody["already_liked"])
	assert.EqualValues(s.T(), 1, secondBody["like_count"])

	var dbLikes int
	err := s.sqlDB.QueryRow(`
		SELECT COUNT(*)
		FROM interaccion
		WHERE id_publicacion = $1 AND id_usuario = $2 AND LOWER(tipo) = 'like'
	`, postID, likerID).Scan(&dbLikes)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), 1, dbLikes, "Un doble like debe mantener exactamente un registro en la base de datos")
}

func (s *PostAndFeedSuite) TestLikes_P06_LikeAndUnlike() {
	authorID := s.seedUser("", "autor_post_unlike")
	likerID := s.seedUser("", "usuario_unlike")

	createRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Publicación para dar y retirar like"
	}`)
	s.assertStatus(createRec, http.StatusCreated)

	var created map[string]any
	require.NoError(s.T(), json.Unmarshal(createRec.Body.Bytes(), &created))
	postID := created["id"].(string)

	// Dar like
	likeRec := s.performJSON(http.MethodPost, "/v1/posts/"+postID+"/like", likerID, "")
	s.assertStatus(likeRec, http.StatusCreated)

	// Retirar like
	unlikeRec := s.performJSON(http.MethodDelete, "/v1/posts/"+postID+"/like", likerID, "")
	s.assertStatus(unlikeRec, http.StatusOK)

	var unlikeBody map[string]any
	require.NoError(s.T(), json.Unmarshal(unlikeRec.Body.Bytes(), &unlikeBody))
	assert.EqualValues(s.T(), 0, unlikeBody["like_count"])

	var dbLikes int
	err := s.sqlDB.QueryRow(`
		SELECT COUNT(*)
		FROM interaccion
		WHERE id_publicacion = $1 AND LOWER(tipo) = 'like'
	`, postID).Scan(&dbLikes)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), 0, dbLikes)

	// Intentar retirar nuevamente debe retornar 404 Not Found
	secondUnlike := s.performJSON(http.MethodDelete, "/v1/posts/"+postID+"/like", likerID, "")
	s.assertStatus(secondUnlike, http.StatusNotFound)
}
