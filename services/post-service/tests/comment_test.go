package tests

import (
	"encoding/json"
	"net/http"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *PostAndFeedSuite) TestComments_FED01_MaxDepthEnforced() {
	authorID := s.seedUser("", "autor_post_comentarios")
	commenterID := s.seedUser("", "usuario_comentarista")

	postRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{
		"content": "Publicación con hilo de comentarios anidados"
	}`)
	s.assertStatus(postRec, http.StatusCreated)

	var post map[string]any
	require.NoError(s.T(), json.Unmarshal(postRec.Body.Bytes(), &post))
	postID := post["id"].(string)

	// Nivel 0: Comentario raíz -> 201 Created
	rootRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+postID+"/comments", commenterID, `{
		"author_id": "`+commenterID+`",
		"content": "Comentario raíz (nivel 0)"
	}`)
	s.assertStatus(rootRec, http.StatusCreated)
	var rootComment map[string]any
	require.NoError(s.T(), json.Unmarshal(rootRec.Body.Bytes(), &rootComment))
	rootID := rootComment["id"].(string)

	// Nivel 1: Respuesta al comentario raíz -> 201 Created
	reply1Rec := s.performJSON(http.MethodPost, "/api/v1/posts/"+postID+"/comments/"+rootID+"/replies", authorID, `{
		"author_id": "`+authorID+`",
		"content": "Respuesta directa (nivel 1)"
	}`)
	s.assertStatus(reply1Rec, http.StatusCreated)
	var reply1 map[string]any
	require.NoError(s.T(), json.Unmarshal(reply1Rec.Body.Bytes(), &reply1))
	reply1ID := reply1["id"].(string)

	// Nivel 2: Sub-respuesta (profundidad máxima permitida = 2) -> 201 Created
	reply2Rec := s.performJSON(http.MethodPost, "/api/v1/posts/"+postID+"/comments/"+reply1ID+"/replies", commenterID, `{
		"author_id": "`+commenterID+`",
		"content": "Sub-respuesta (nivel 2)"
	}`)
	s.assertStatus(reply2Rec, http.StatusCreated)
	var reply2 map[string]any
	require.NoError(s.T(), json.Unmarshal(reply2Rec.Body.Bytes(), &reply2))
	reply2ID := reply2["id"].(string)

	// Nivel 3: Excede la profundidad máxima -> 422 Unprocessable Entity
	reply3Rec := s.performJSON(http.MethodPost, "/api/v1/posts/"+postID+"/comments/"+reply2ID+"/replies", authorID, `{
		"author_id": "`+authorID+`",
		"content": "Respuesta que excede la profundidad máxima"
	}`)
	s.assertStatus(reply3Rec, http.StatusUnprocessableEntity)

	var totalComments int
	err := s.sqlDB.QueryRow(`SELECT COUNT(*) FROM comentario WHERE id_publicacion = $1`, postID).Scan(&totalComments)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), 3, totalComments, "Solo deben persistirse comentarios hasta la profundidad máxima")
}

func (s *PostAndFeedSuite) TestComments_FED01_ParentFromDifferentPostReturns422() {
	authorID := s.seedUser("", "autor_dos_posts")
	commenterID := s.seedUser("", "comentarista_cruzado")

	// Creamos Publicación A y Publicación B
	postARec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{"content": "Publicación A"}`)
	s.assertStatus(postARec, http.StatusCreated)
	var postA map[string]any
	require.NoError(s.T(), json.Unmarshal(postARec.Body.Bytes(), &postA))
	postAID := postA["id"].(string)

	postBRec := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{"content": "Publicación B"}`)
	s.assertStatus(postBRec, http.StatusCreated)
	var postB map[string]any
	require.NoError(s.T(), json.Unmarshal(postBRec.Body.Bytes(), &postB))
	postBID := postB["id"].(string)

	// Creamos comentario padre en Publicación A
	commentARec := s.performJSON(http.MethodPost, "/api/v1/posts/"+postAID+"/comments", commenterID, `{
		"author_id": "`+commenterID+`",
		"content": "Comentario perteneciente a la publicación A"
	}`)
	s.assertStatus(commentARec, http.StatusCreated)
	var commentA map[string]any
	require.NoError(s.T(), json.Unmarshal(commentARec.Body.Bytes(), &commentA))
	commentAID := commentA["id"].(string)

	// Intentamos responder a commentA dentro de la URL de Publicación B -> 422 Unprocessable Entity
	crossReplyRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+postBID+"/comments/"+commentAID+"/replies", authorID, `{
		"author_id": "`+authorID+`",
		"content": "Respuesta cruzada inválida"
	}`)
	s.assertStatus(crossReplyRec, http.StatusUnprocessableEntity)
}
