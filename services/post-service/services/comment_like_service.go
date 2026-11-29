package services

import (
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

type CommentLikeService struct {
	repository repositories.CommentLikeRepository
}

func NewCommentLikeService(repository repositories.CommentLikeRepository) *CommentLikeService {
	return &CommentLikeService{repository: repository}
}

func (s *CommentLikeService) CountLikes(commentID string) int {
	return s.repository.CountLikes(commentID)
}

func (s *CommentLikeService) AddLike(commentID, userID string) (*models.CommentLike, int, error) {
	like := models.CommentLike{
		CommentID: commentID,
		UserID:    userID,
		CreatedAt: time.Now().UTC(),
	}

	err := s.repository.AddLike(like)
	if err != nil {
		return nil, 0, err
	}

	count := s.repository.CountLikes(commentID)
	return &like, count, nil
}

func (s *CommentLikeService) RemoveLike(commentID, userID string) (int, error) {
	if err := s.repository.RemoveLike(commentID, userID); err != nil {
		return 0, err
	}
	return s.repository.CountLikes(commentID), nil
}
