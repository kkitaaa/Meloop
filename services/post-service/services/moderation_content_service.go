package services

import (
	"context"
	"fmt"

	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

type ModerationContentService struct {
	repository   repositories.ModerationContentRepository
	blockedUsers BlockedUsersProvider
}

func NewModerationContentService(repository repositories.ModerationContentRepository, blockedUsers BlockedUsersProvider) *ModerationContentService {
	return &ModerationContentService{repository: repository, blockedUsers: blockedUsers}
}

func (s *ModerationContentService) GetContent(ctx context.Context, contentType, contentID, viewerID string) (models.ModerationContent, error) {
	var content models.ModerationContent
	var err error
	switch contentType {
	case "post":
		content, err = s.repository.GetPostModerationContent(ctx, contentID, viewerID)
	case "comment":
		content, err = s.repository.GetCommentModerationContent(ctx, contentID, viewerID)
	default:
		return models.ModerationContent{}, fmt.Errorf("unsupported content type %q", contentType)
	}
	if err != nil {
		return models.ModerationContent{}, err
	}

	if s.blockedUsers == nil {
		return models.ModerationContent{}, fmt.Errorf("blocked users provider is not configured")
	}
	var blocked []string
	if provider, ok := s.blockedUsers.(FreshBlockedUsersProvider); ok {
		blocked, err = provider.BlockedWithFresh(ctx, viewerID, []string{content.AuthorID, content.ParentAuthorID})
	} else {
		blocked, err = s.blockedUsers.BlockedWith(ctx, viewerID, []string{content.AuthorID, content.ParentAuthorID})
	}
	if err != nil {
		return models.ModerationContent{}, fmt.Errorf("load viewer blocks for moderation content: %w", err)
	}
	blockedAuthors := map[string]struct{}{}
	for _, blockedID := range blocked {
		blockedAuthors[blockedID] = struct{}{}
	}
	if _, isBlocked := blockedAuthors[content.AuthorID]; isBlocked {
		content.VisibleToViewer = false
	}
	if content.ParentAuthorID != "" {
		if _, isBlocked := blockedAuthors[content.ParentAuthorID]; isBlocked {
			content.VisibleToViewer = false
		}
	}
	return content, nil
}
