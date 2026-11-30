package services

import (
	"errors"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

var ErrEmptyCommentContent = errors.New("el contenido del comentario no puede estar vacío")

type CommentService struct {
	repo repositories.CommentRepository
}

func NewCommentService(repo repositories.CommentRepository) *CommentService {
	return &CommentService{repo: repo}
}

func (s *CommentService) GetPostAuthorID(postID string) (string, error) {
	return s.repo.GetPostAuthorID(postID)
}

func (s *CommentService) GetCommentAuthorID(postID, commentID string) (string, error) {
	return s.repo.GetCommentAuthorID(postID, commentID)
}

func (s *CommentService) DeleteComment(postID, commentID, authorID string) error {
	return s.repo.Delete(postID, commentID, authorID)
}

func (s *CommentService) CreateComment(postID string, req models.CreateCommentRequest) (models.Comment, error) {
	if strings.TrimSpace(req.Content) == "" {
		return models.Comment{}, ErrEmptyCommentContent
	}
	comment := models.Comment{
		PostID:   postID,
		AuthorID: req.AuthorID,
		Content:  req.Content,
	}
	return s.repo.Create(comment)
}

func (s *CommentService) CreateCommentWithOutbox(postID string, req models.CreateCommentRequest, buildOutbox repositories.OutboxBuilder) (models.Comment, error) {
	if strings.TrimSpace(req.Content) == "" {
		return models.Comment{}, ErrEmptyCommentContent
	}
	comment := models.Comment{
		PostID:   postID,
		AuthorID: req.AuthorID,
		Content:  req.Content,
	}
	return s.repo.CreateWithOutbox(comment, buildOutbox)
}

func (s *CommentService) CreateReply(parentCommentID string, postID string, req models.CreateCommentRequest) (models.Comment, error) {
	if strings.TrimSpace(req.Content) == "" {
		return models.Comment{}, ErrEmptyCommentContent
	}
	comment := models.Comment{
		PostID:          postID,
		AuthorID:        req.AuthorID,
		Content:         req.Content,
		ParentCommentID: &parentCommentID,
	}
	return s.repo.Create(comment)
}

func (s *CommentService) CreateReplyWithOutbox(parentCommentID string, postID string, req models.CreateCommentRequest, buildOutbox repositories.OutboxBuilder) (models.Comment, error) {
	if strings.TrimSpace(req.Content) == "" {
		return models.Comment{}, ErrEmptyCommentContent
	}
	comment := models.Comment{
		PostID:          postID,
		AuthorID:        req.AuthorID,
		Content:         req.Content,
		ParentCommentID: &parentCommentID,
	}
	return s.repo.CreateWithOutbox(comment, buildOutbox)
}

func (s *CommentService) GetThreadedComments(postID string, cursor time.Time, limit int, excludedUserIDs []string) ([]models.Comment, error) {
	return s.repo.GetThreadedComments(postID, cursor, limit, excludedUserIDs)
}

func (s *CommentService) GetCommentAuthorID(commentID string) (string, error) {
	return s.repo.GetCommentAuthorID(commentID)
}

func (s *CommentService) ListCommentAuthorIDs(postID string) ([]string, error) {
	return s.repo.ListCommentAuthorIDs(postID)
}
