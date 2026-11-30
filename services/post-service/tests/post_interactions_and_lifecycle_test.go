package tests

import (
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *PostAndFeedSuite) TestPostLifecycle_ReadSearchAndDelete() {
	authorID := s.seedUser("", "autor_ciclo")
	otherUserID := s.seedUser("", "lector_ciclo")

	post, err := s.postService.CreatePost(context.Background(), authorID, "Publicación sobre jazz fusión", nil)
	require.NoError(s.T(), err)

	// GET /api/v1/posts/:id (existente y no existente)
	getRec := s.performJSON(http.MethodGet, "/api/v1/posts/"+post.ID, otherUserID, "")
	s.assertStatus(getRec, http.StatusOK)

	notFoundRec := s.performJSON(http.MethodGet, "/api/v1/posts/id-inexistente", otherUserID, "")
	s.assertStatus(notFoundRec, http.StatusNotFound)

	// GET /api/v1/posts/author/:authorId
	byAuthorRec := s.performJSON(http.MethodGet, "/api/v1/posts/author/"+authorID+"?limit=5&offset=0", otherUserID, "")
	s.assertStatus(byAuthorRec, http.StatusOK)
	var authorPosts []map[string]any
	require.NoError(s.T(), json.Unmarshal(byAuthorRec.Body.Bytes(), &authorPosts))
	require.Len(s.T(), authorPosts, 1)

	// GET /api/v1/posts/search
	searchRec := s.performJSON(http.MethodGet, "/api/v1/posts/search?q=jazz&limit=5&offset=0", otherUserID, "")
	s.assertStatus(searchRec, http.StatusOK)
	var searched []map[string]any
	require.NoError(s.T(), json.Unmarshal(searchRec.Body.Bytes(), &searched))
	require.Len(s.T(), searched, 1)

	// DELETE /api/v1/posts/:id por un tercero -> 403 Forbidden
	forbiddenDel := s.performJSON(http.MethodDelete, "/api/v1/posts/"+post.ID, otherUserID, "")
	s.assertStatus(forbiddenDel, http.StatusForbidden)

	// DELETE /api/v1/posts/:id sin autenticación -> 401 Unauthorized
	unauthDel := s.performJSON(http.MethodDelete, "/api/v1/posts/"+post.ID, "", "")
	s.assertStatus(unauthDel, http.StatusUnauthorized)

	// DELETE /api/v1/posts/:id por el autor -> 200 OK
	okDel := s.performJSON(http.MethodDelete, "/api/v1/posts/"+post.ID, authorID, "")
	s.assertStatus(okDel, http.StatusOK)
}

func (s *PostAndFeedSuite) TestComments_GetThreadedCommentsAndValidation() {
	authorID := s.seedUser("", "autor_hilo")
	replierID := s.seedUser("", "respondedor_hilo")

	post, err := s.postService.CreatePost(context.Background(), authorID, "Post con comentarios paginados", nil)
	require.NoError(s.T(), err)

	// Validaciones de entrada vacía / sin autor
	badBodyRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/comments", authorID, `{invalid`)
	s.assertStatus(badBodyRec, http.StatusBadRequest)

	noAuthorRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/comments", "", `{"content":"sin autor"}`)
	s.assertStatus(noAuthorRec, http.StatusUnauthorized)

	emptyTextRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/comments", authorID, `{"content":"   "}`)
	s.assertStatus(emptyTextRec, http.StatusBadRequest)

	// Crear comentario raíz y respuesta
	rootRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/comments", authorID, `{"content":"Primer comentario"}`)
	s.assertStatus(rootRec, http.StatusCreated)
	var root models.Comment
	require.NoError(s.T(), json.Unmarshal(rootRec.Body.Bytes(), &root))

	replyRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/comments/"+root.ID+"/replies", replierID, `{"content":"Respuesta al comentario"}`)
	s.assertStatus(replyRec, http.StatusCreated)

	// GET /api/v1/posts/:id/comments
	listRec := s.performJSON(http.MethodGet, "/api/v1/posts/"+post.ID+"/comments", authorID, "")
	s.assertStatus(listRec, http.StatusOK)

	var threaded models.PaginatedCommentsResponse
	require.NoError(s.T(), json.Unmarshal(listRec.Body.Bytes(), &threaded))
	require.Len(s.T(), threaded.Comments, 1)
	assert.Equal(s.T(), "Primer comentario", threaded.Comments[0].Content)
	require.Len(s.T(), threaded.Comments[0].Replies, 1)
	assert.Equal(s.T(), "Respuesta al comentario", threaded.Comments[0].Replies[0].Content)
}

func (s *PostAndFeedSuite) TestCommentLikesAndSavedShareInteractions() {
	authorID := s.seedUser("", "autor_interacciones")
	fanID := s.seedUser("", "fan_interacciones")

	post, err := s.postService.CreatePost(context.Background(), authorID, "Post para likes de comentario e interacciones", nil)
	require.NoError(s.T(), err)

	rootRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/comments", authorID, `{"content":"Comentario destacable"}`)
	s.assertStatus(rootRec, http.StatusCreated)
	var root models.Comment
	require.NoError(s.T(), json.Unmarshal(rootRec.Body.Bytes(), &root))

	// Like y doble like sobre comentario
	cLike1 := s.performJSON(http.MethodPost, "/comments/"+root.ID+"/likes", fanID, "")
	s.assertStatus(cLike1, http.StatusCreated)

	cLike2 := s.performJSON(http.MethodPost, "/comments/"+root.ID+"/likes", fanID, "")
	s.assertStatus(cLike2, http.StatusOK)
	assert.True(s.T(), s.commentLikeRepo.HasLiked(root.ID, fanID))
	assert.Equal(s.T(), 1, s.commentLikeRepo.CountLikes(root.ID))

	// Retirar like de comentario
	cUnlike := s.performJSON(http.MethodDelete, "/comments/"+root.ID+"/likes/"+fanID, fanID, "")
	s.assertStatus(cUnlike, http.StatusOK)
	assert.False(s.T(), s.commentLikeRepo.HasLiked(root.ID, fanID))

	// Guardar, listar guardados, quitar de guardados y compartir
	saveRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/save?user_id="+fanID, fanID, "")
	s.assertStatus(saveRec, http.StatusOK)

	savedListRec := s.performJSON(http.MethodGet, "/api/v1/users/me/saved?user_id="+fanID, fanID, "")
	s.assertStatus(savedListRec, http.StatusOK)

	unsaveRec := s.performJSON(http.MethodDelete, "/api/v1/posts/"+post.ID+"/save?user_id="+fanID, fanID, "")
	s.assertStatus(unsaveRec, http.StatusOK)

	shareRec := s.performJSON(http.MethodPost, "/api/v1/posts/"+post.ID+"/share", fanID, `{"target_user_id":"`+authorID+`","platform":"internal"}`)
	s.assertStatus(shareRec, http.StatusOK)
}

func (s *PostAndFeedSuite) TestValidationEdgeCasesAndOutboxState() {
	authorID := s.seedUser("", "autor_validaciones")

	// Validaciones HTTP de autenticación y payload
	unauthCreate := s.performJSON(http.MethodPost, "/api/v1/posts", "", `{"content":"sin auth"}`)
	s.assertStatus(unauthCreate, http.StatusUnauthorized)

	badCreate := s.performJSON(http.MethodPost, "/api/v1/posts", authorID, `{}`)
	s.assertStatus(badCreate, http.StatusBadRequest)

	unauthFeed := s.performJSON(http.MethodGet, "/v1/feed", "", "")
	s.assertStatus(unauthFeed, http.StatusUnauthorized)

	badFeedLimit := s.performJSON(http.MethodGet, "/v1/feed?limit=not-a-number", authorID, "")
	s.assertStatus(badFeedLimit, http.StatusBadRequest)

	// Upload sin multipart file -> 400 Bad Request
	noMediaRec := s.performJSON(http.MethodPost, "/api/v1/posts/media", authorID, "")
	s.assertStatus(noMediaRec, http.StatusBadRequest)

	// Validación directa de servicios de media y referencias musicales
	unsupportedHeader := &multipart.FileHeader{
		Filename: "script.exe",
		Size:     1024,
		Header:   textproto.MIMEHeader{"Content-Type": []string{"application/octet-stream"}},
	}
	_, err := services.UploadMedia(nil, unsupportedHeader)
	require.Error(s.T(), err)

	oversizedImage := &multipart.FileHeader{
		Filename: "huge.png",
		Size:     10 << 20,
		Header:   textproto.MIMEHeader{"Content-Type": []string{"image/png"}},
	}
	_, err = services.UploadMedia(nil, oversizedImage)
	require.Error(s.T(), err)

	err = services.ValidateMusicReferences([]models.MusicReference{
		{Provider: "youtube", ReferenceID: "dQw4w9WgXcQ", ReferenceType: models.TrackReference},
	})
	require.NoError(s.T(), err)

	err = services.ValidateMusicReferences([]models.MusicReference{
		{Provider: "unknown", ReferenceID: "123", ReferenceType: models.TrackReference},
	})
	require.Error(s.T(), err)

	// Outbox generado al crear publicación y ciclo de entrega/fallo
	_, err = s.postService.CreatePost(context.Background(), authorID, "Post con evento outbox", nil)
	require.NoError(s.T(), err)

	ctx := context.Background()
	pending, err := s.commentRepo.ListPendingOutbox(ctx, 10)
	require.NoError(s.T(), err)
	require.NotEmpty(s.T(), pending)

	eventID := pending[0].EventID
	require.NoError(s.T(), s.commentRepo.RecordOutboxFailure(ctx, eventID, "broker temporalmente inaccesible"))
	require.NoError(s.T(), s.commentRepo.MarkOutboxPublished(ctx, eventID))

	// Repositorio en memoria de likes y repositorio GORM de posts
	memLikes := repositories.NewMemoryLikeRepository()
	require.NoError(s.T(), memLikes.AddLike(models.Like{PostID: "p1", UserID: "u1", CreatedAt: time.Now()}))
	assert.True(s.T(), memLikes.HasLiked("p1", "u1"))
	assert.Equal(s.T(), 1, memLikes.CountLikes("p1"))
	require.NoError(s.T(), memLikes.RemoveLike("p1", "u1"))
	assert.False(s.T(), memLikes.HasLiked("p1", "u1"))

	gormPostRepo := repositories.NewPostgresPostRepository(s.db)
	createdViaGorm, err := gormPostRepo.Create(models.Post{
		AuthorID: authorID,
		Content:  "Post creado vía GORM repository",
	})
	require.NoError(s.T(), err)
	assert.NotEmpty(s.T(), createdViaGorm.ID)
	assert.False(s.T(), s.likeService.HasLiked(createdViaGorm.ID, authorID))
}
