package services

import (
	"time"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

type LikeEventPublisher func(userID, postID string) error

type LikeService struct {
	repository repositories.LikeRepository
}

func NewLikeService(repository repositories.LikeRepository) *LikeService {
	return &LikeService{repository: repository}
}

func NewLikeServiceWithPublishers(
	repository repositories.LikeRepository,
	publishLiked LikeEventPublisher,
	publishUnliked LikeEventPublisher,
) *LikeService {
	// Event publication is handled by the transactional outbox in the repository.
	_ = publishLiked
	_ = publishUnliked
	return NewLikeService(repository)
}

func (s *LikeService) AddLike(postID, userID string) (*models.Like, int, error) {
	like := models.Like{
		PostID:    postID,
		UserID:    userID,
		CreatedAt: time.Now().UTC(),
	}

	err := s.repository.AddLike(like)
	if err != nil {
		return nil, 0, err
	}

	count := s.repository.CountLikes(postID)

	return &like, count, nil
}

func (s *LikeService) RemoveLike(postID, userID string) (int, error) {
	if err := s.repository.RemoveLike(postID, userID); err != nil {
		return 0, err
	}
	return s.repository.CountLikes(postID), nil
}

func (s *LikeService) HasLiked(postID, userID string) bool {
	return s.repository.HasLiked(postID, userID)
}

func (s *LikeService) CountLikes(postID string) int {
	return s.repository.CountLikes(postID)
}
