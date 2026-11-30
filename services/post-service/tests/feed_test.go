package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type feedEnvelope struct {
	Limit      int    `json:"limit"`
	NextCursor string `json:"next_cursor"`
	Data       []struct {
		ID        string    `json:"id"`
		Content   string    `json:"content"`
		AuthorID  string    `json:"author_id"`
		CreatedAt time.Time `json:"created_at"`
	} `json:"data"`
}

func (s *PostAndFeedSuite) seedDatedPost(authorID, content string, createdAt time.Time) string {
	postID := uuid.NewString()
	_, err := s.sqlDB.Exec(`
		INSERT INTO publicacion (id_publicacion, id_usuario, texto, fecha_creacion)
		VALUES ($1, $2, $3, $4)
	`, postID, authorID, content, createdAt.UTC())
	require.NoError(s.T(), err)
	return postID
}

func (s *PostAndFeedSuite) TestFeed_P07_P08_ExcludesBlockedUsersAndAvoidsDuplicates() {
	viewerID := s.seedUser("", "viewer_feed")
	friendID := s.seedUser("", "amigo_feed")
	publicUserID := s.seedUser("", "publico_feed")
	blockedByViewerID := s.seedUser("", "bloqueado_por_viewer")
	blockedViewerID := s.seedUser("", "bloqueo_al_viewer")
	privateStrangerID := s.seedUser("", "privado_no_amigo")

	s.seedPrivacy(friendID, "AMIGOS")
	s.seedPrivacy(publicUserID, "PUBLICO")
	s.seedPrivacy(privateStrangerID, "AMIGOS")

	// Amistad aceptada entre viewer y friend
	s.seedFriendship(viewerID, friendID, "ACEPTADA")

	// Bloqueo bidireccional en ambos sentidos
	s.seedBlock(viewerID, blockedByViewerID)
	s.seedBlock(blockedViewerID, viewerID)

	now := time.Now().UTC()
	ownPostID := s.seedDatedPost(viewerID, "Post propio", now.Add(-1*time.Minute))
	friendPostID := s.seedDatedPost(friendID, "Post de amigo", now.Add(-2*time.Minute))
	publicPostID := s.seedDatedPost(publicUserID, "Post público", now.Add(-3*time.Minute))
	_ = s.seedDatedPost(blockedByViewerID, "Post de usuario que bloqueé", now.Add(-4*time.Minute))
	_ = s.seedDatedPost(blockedViewerID, "Post de usuario que me bloqueó", now.Add(-5*time.Minute))
	_ = s.seedDatedPost(privateStrangerID, "Post privado de desconocido", now.Add(-6*time.Minute))

	// Agregamos múltiples likes y comentarios para verificar que el feed no duplica filas
	for i := 0; i < 3; i++ {
		liker := s.seedUser("", fmt.Sprintf("liker_feed_%d", i))
		_, err := s.sqlDB.Exec(`
			INSERT INTO interaccion (id_interaccion, id_usuario, id_publicacion, tipo)
			VALUES ($1, $2, $3, 'like')
		`, uuid.NewString(), liker, publicPostID)
		require.NoError(s.T(), err)

		_, err = s.sqlDB.Exec(`
			INSERT INTO comentario (id_comentario, id_publicacion, id_usuario, texto)
			VALUES ($1, $2, $3, $4)
		`, uuid.NewString(), publicPostID, liker, "Comentario en post público")
		require.NoError(s.T(), err)
	}

	rec := s.performJSON(http.MethodGet, "/v1/feed?mode=recent&page=1&limit=20", viewerID, "")
	s.assertStatus(rec, http.StatusOK)

	var body feedEnvelope
	require.NoError(s.T(), json.Unmarshal(rec.Body.Bytes(), &body))
	seenIDs := make(map[string]struct{})
	var gotIDs []string
	for _, item := range body.Data {
		_, duplicated := seenIDs[item.ID]
		assert.False(s.T(), duplicated, "El feed no debe contener publicaciones duplicadas (%s)", item.ID)
		seenIDs[item.ID] = struct{}{}
		gotIDs = append(gotIDs, item.ID)
	}

	assert.ElementsMatch(s.T(), []string{ownPostID, friendPostID, publicPostID}, gotIDs)
}

func (s *PostAndFeedSuite) TestFeed_P07_P08_RecentModeOrdersChronologically() {
	viewerID := s.seedUser("", "viewer_orden")
	authorID := s.seedUser("", "autor_orden")

	base := time.Now().UTC().Add(-10 * time.Minute)
	oldestID := s.seedDatedPost(authorID, "Más antiguo", base)
	middleID := s.seedDatedPost(authorID, "Intermedio", base.Add(3*time.Minute))
	newestID := s.seedDatedPost(authorID, "Más reciente", base.Add(6*time.Minute))

	rec := s.performJSON(http.MethodGet, "/v1/feed?mode=recent&page=1&limit=10", viewerID, "")
	s.assertStatus(rec, http.StatusOK)

	var body feedEnvelope
	require.NoError(s.T(), json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(s.T(), body.Data, 3)

	assert.Equal(s.T(), newestID, body.Data[0].ID)
	assert.Equal(s.T(), middleID, body.Data[1].ID)
	assert.Equal(s.T(), oldestID, body.Data[2].ID)
	assert.False(s.T(), body.Data[0].CreatedAt.Before(body.Data[1].CreatedAt))
	assert.False(s.T(), body.Data[1].CreatedAt.Before(body.Data[2].CreatedAt))
}

func (s *PostAndFeedSuite) TestFeed_P07_P08_PaginationWithoutRepeats() {
	viewerID := s.seedUser("", "viewer_paginacion")
	authorID := s.seedUser("", "autor_paginacion")

	// Creamos 7 publicaciones, incluyendo varias con exactamente el mismo timestamp para validar desempate determinista
	sameTimestamp := time.Now().UTC().Truncate(time.Second)
	expectedIDs := make(map[string]struct{})
	for i := 0; i < 4; i++ {
		id := s.seedDatedPost(authorID, fmt.Sprintf("Post empate %d", i), sameTimestamp)
		expectedIDs[id] = struct{}{}
	}
	for i := 0; i < 3; i++ {
		id := s.seedDatedPost(authorID, fmt.Sprintf("Post anterior %d", i), sameTimestamp.Add(-time.Duration(i+1)*time.Minute))
		expectedIDs[id] = struct{}{}
	}

	collected := make(map[string]struct{})
	cursor := ""
	for page := 1; page <= 3; page++ {
		path := "/v1/feed?limit=3"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		rec := s.performJSON(http.MethodGet, path, viewerID, "")
		s.assertStatus(rec, http.StatusOK)

		var body feedEnvelope
		require.NoError(s.T(), json.Unmarshal(rec.Body.Bytes(), &body))

		for _, post := range body.Data {
			_, alreadySeen := collected[post.ID]
			assert.False(s.T(), alreadySeen, "La publicación %s se repitió en la página %d", post.ID, page)
			collected[post.ID] = struct{}{}
		}
		cursor = body.NextCursor
		if cursor == "" {
			break
		}
	}

	assert.Equal(s.T(), expectedIDs, collected, "Las 3 páginas deben devolver exactamente las 7 publicaciones únicas sin repetir ni omitir")
}
