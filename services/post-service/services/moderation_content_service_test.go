package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meloop/post-service/models"
)

type moderationContentRepositoryFake struct {
	content models.ModerationContent
	err     error
}

func (r moderationContentRepositoryFake) GetPostModerationContent(context.Context, string, string) (models.ModerationContent, error) {
	return r.content, r.err
}

func (r moderationContentRepositoryFake) GetCommentModerationContent(context.Context, string, string) (models.ModerationContent, error) {
	return r.content, r.err
}

type moderationBlockedUsersFake struct {
	cachedIDs []string
	freshIDs  []string
	freshUsed bool
	err       error
}

func (p *moderationBlockedUsersFake) BlockedWith(context.Context, string) ([]string, error) {
	return p.cachedIDs, nil
}

func (p *moderationBlockedUsersFake) BlockedWithFresh(context.Context, string) ([]string, error) {
	p.freshUsed = true
	return p.freshIDs, p.err
}

func TestModerationContentUsesFreshBlocksAndRetainsDeletedSnapshot(t *testing.T) {
	createdAt := time.Date(2026, time.October, 20, 10, 0, 0, 0, time.UTC)
	repository := moderationContentRepositoryFake{content: models.ModerationContent{
		Exists:   true,
		AuthorID: "author",
		Deleted:  true,
		Snapshot: models.ModerationContentSnapshot{
			Text:      "reported text",
			MediaURLs: []string{},
			CreatedAt: createdAt,
		},
	}}
	blockedUsers := &moderationBlockedUsersFake{cachedIDs: []string{"author"}, freshIDs: []string{}}
	service := NewModerationContentService(repository, blockedUsers)

	content, err := service.GetContent(context.Background(), "post", "post-id", "viewer")
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}
	if !blockedUsers.freshUsed {
		t.Fatal("GetContent() did not request fresh block data")
	}
	if !content.Exists || !content.Deleted || content.VisibleToViewer {
		t.Fatalf("content state = %+v, want retained deleted content that is not visible", content)
	}
	if content.Snapshot.Text != "reported text" || !content.Snapshot.CreatedAt.Equal(createdAt) {
		t.Fatalf("snapshot = %+v, want original content", content.Snapshot)
	}
}

func TestModerationContentChecksBlockedCommentAuthorAndPostAuthor(t *testing.T) {
	tests := []struct {
		name        string
		content     models.ModerationContent
		blockedIDs  []string
		wantVisible bool
	}{
		{
			name: "comment author blocked",
			content: models.ModerationContent{
				Exists: true, AuthorID: "comment-author", ParentAuthorID: "post-author", VisibleToViewer: true,
			},
			blockedIDs: []string{"comment-author"},
		},
		{
			name: "post author blocked",
			content: models.ModerationContent{
				Exists: true, AuthorID: "comment-author", ParentAuthorID: "post-author", VisibleToViewer: true,
			},
			blockedIDs: []string{"post-author"},
		},
		{
			name: "no blocked author",
			content: models.ModerationContent{
				Exists: true, AuthorID: "comment-author", ParentAuthorID: "post-author", VisibleToViewer: true,
			},
			wantVisible: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewModerationContentService(
				moderationContentRepositoryFake{content: tt.content},
				&moderationBlockedUsersFake{freshIDs: tt.blockedIDs},
			)
			content, err := service.GetContent(context.Background(), "comment", "comment-id", "viewer")
			if err != nil {
				t.Fatalf("GetContent() error = %v", err)
			}
			if content.VisibleToViewer != tt.wantVisible {
				t.Fatalf("VisibleToViewer = %v, want %v", content.VisibleToViewer, tt.wantVisible)
			}
		})
	}
}

func TestModerationContentPropagatesBlockLookupErrors(t *testing.T) {
	wantErr := errors.New("social service unavailable")
	service := NewModerationContentService(
		moderationContentRepositoryFake{content: models.ModerationContent{Exists: true}},
		&moderationBlockedUsersFake{err: wantErr},
	)
	if _, err := service.GetContent(context.Background(), "post", "post-id", "viewer"); !errors.Is(err, wantErr) {
		t.Fatalf("GetContent() error = %v, want %v", err, wantErr)
	}
}
