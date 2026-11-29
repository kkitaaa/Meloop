package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/meloop/notification-service/models"
)

type fakeRepository struct {
	postOwner        string
	interactionOwner string
	reportOwner      string
	adminIDs         []string
	notifications    []models.Notification
}

func (r *fakeRepository) ResolvePostOwner(context.Context, string) (string, error) {
	return r.postOwner, nil
}

func (r *fakeRepository) ResolveInteractionOwner(context.Context, string) (string, error) {
	return r.interactionOwner, nil
}

func (r *fakeRepository) ResolveReportOwner(context.Context, string) (string, error) {
	return r.reportOwner, nil
}

func (r *fakeRepository) ListAdminIDs(context.Context) ([]string, error) {
	return r.adminIDs, nil
}

func (r *fakeRepository) Create(_ context.Context, notification models.Notification) error {
	r.notifications = append(r.notifications, notification)
	return nil
}

func TestProcessPostLikedResolvesPostOwner(t *testing.T) {
	repository := &fakeRepository{postOwner: "post-owner"}
	processor := NewProcessor(repository)
	body := []byte(`{"event":"PostLiked","userId":"liker","postId":"post-1"}`)

	if err := processor.Process(context.Background(), "post.liked", "event-1", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notification count = %d, want 1", len(repository.notifications))
	}
	notification := repository.notifications[0]
	if notification.Recipient != "post-owner" || notification.Type != "post.liked" || notification.EventID != "event-1" {
		t.Fatalf("unexpected notification: %+v", notification)
	}
	if notification.PreferenceType != "LIKE" {
		t.Fatalf("preference type = %q, want LIKE", notification.PreferenceType)
	}
	if notification.Actor == nil || *notification.Actor != "liker" {
		t.Fatalf("actor = %v, want liker", notification.Actor)
	}
}

func TestProcessCommentLikedResolvesCommentOwner(t *testing.T) {
	repository := &fakeRepository{interactionOwner: "comment-owner"}
	processor := NewProcessor(repository)
	body := []byte(`{"event":"CommentLiked","userId":"liker","commentId":"comment-1"}`)

	if err := processor.Process(context.Background(), "comment.liked", "comment-like-event", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notification count = %d, want 1", len(repository.notifications))
	}
	notification := repository.notifications[0]
	if notification.Recipient != "comment-owner" || notification.Type != eventCommentLiked || notification.TargetID == nil || *notification.TargetID != "comment-1" {
		t.Fatalf("unexpected comment-like notification: %+v", notification)
	}
	if notification.Actor == nil || *notification.Actor != "liker" || notification.PreferenceType != "LIKE" {
		t.Fatalf("unexpected actor or preference: %+v", notification)
	}
}

func TestProcessLikeCreatedNotifiesPostAuthor(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{
        "event_id": "like-event-1",
        "event": "like.created",
        "liker_id": "liker",
        "target_type": "post",
        "target_id": "post-103",
        "target_author_id": "post-owner"
    }`)

	if err := processor.Process(context.Background(), "like.created", "like-event-1", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notification count = %d, want 1", len(repository.notifications))
	}
	notification := repository.notifications[0]
	if notification.Recipient != "post-owner" || notification.Actor == nil || *notification.Actor != "liker" || notification.Type != eventPostLiked || notification.PreferenceType != "LIKE" || notification.TargetID == nil || *notification.TargetID != "post-103" {
		t.Fatalf("unexpected notification: %+v", notification)
	}
}

func TestProcessLikeCreatedNotifiesCommentAuthor(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{
        "event_id": "like-event-2",
        "event": "like.created",
        "liker_id": "liker",
        "target_type": "comment",
        "target_id": "comment-103",
        "target_author_id": "comment-owner"
    }`)

	if err := processor.Process(context.Background(), "like.created", "like-event-2", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notification count = %d, want 1", len(repository.notifications))
	}
	notification := repository.notifications[0]
	if notification.Recipient != "comment-owner" || notification.Actor == nil || *notification.Actor != "liker" || notification.Type != eventCommentLiked || notification.PreferenceType != "LIKE" || notification.TargetID == nil || *notification.TargetID != "comment-103" {
		t.Fatalf("unexpected notification: %+v", notification)
	}
}

func TestPreferenceTypeMapsAllSupportedEvents(t *testing.T) {
	tests := map[string]string{
		eventPostLiked:               "LIKE",
		eventCommentLiked:            "LIKE",
		eventCommentCreated:          "COMENTARIO",
		eventCommentCommented:        "COMENTARIO",
		eventCommentReplied:          "RESPUESTA",
		eventFriendRequested:         "SOLICITUD_AMISTAD",
		eventFriendAccepted:          "SOLICITUD_AMISTAD_ACEPTADA",
		eventMessageSent:             "MENSAJE",
		eventReportCreated:           "ACCION_MODERACION",
		eventModerationAction:        "ACCION_MODERACION",
		eventModerationActionApplied: "ACCION_MODERACION",
		eventReportResolved:          "ACCION_MODERACION",
		eventReportEscalated:         "ACCION_MODERACION",
		eventUserLevelUp:             "SUBIDA_NIVEL",
		eventRewardUnlocked:          "RECOMPENSA_DESBLOQUEADA",
		eventLikeCreated:             "LIKE",
	}
	for eventType, want := range tests {
		if got := preferenceType(eventType); got != want {
			t.Errorf("preferenceType(%q) = %q, want %q", eventType, got, want)
		}
	}
	for eventType := range supportedEvents {
		if preferenceType(eventType) == "" {
			t.Errorf("supported event %q has no notification preference mapping", eventType)
		}
	}
}

func TestProcessFriendAcceptedNotifiesOriginalSender(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{"event":"friend.accepted","sender_id":"requester","receiver_id":"acceptor"}`)

	if err := processor.Process(context.Background(), "friend.accepted", "", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	notification := repository.notifications[0]
	if notification.Recipient != "requester" || notification.Actor == nil || *notification.Actor != "acceptor" {
		t.Fatalf("unexpected notification: %+v", notification)
	}
	if notification.EventID == "" {
		t.Fatal("expected generated idempotency key")
	}
}

func TestProcessReportCreatedUsesReporterAndRecipientContract(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{"actor_id":"reporter","recipient_id":"moderator"}`)

	if err := processor.Process(context.Background(), "report.created", "report-event", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	notification := repository.notifications[0]
	if notification.Recipient != "moderator" || notification.Actor == nil || *notification.Actor != "reporter" || notification.PreferenceType != "ACCION_MODERACION" {
		t.Fatalf("unexpected report notification: %+v", notification)
	}
}

func TestProcessModerationActionUsesModeratorAndAffectedUserContract(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{"moderator_id":"moderator","affected_user_id":"affected"}`)

	if err := processor.Process(context.Background(), "moderation.action", "moderation-event", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	notification := repository.notifications[0]
	if notification.Recipient != "affected" || notification.Actor == nil || *notification.Actor != "moderator" || notification.PreferenceType != "ACCION_MODERACION" {
		t.Fatalf("unexpected moderation notification: %+v", notification)
	}
}

func TestProcessModerationActionAppliedNotifiesAffectedUser(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{
		"event":"moderation.action.applied",
		"event_id":"action-event-1",
		"affected_user_id":"affected-user",
		"action":"suspension",
		"severity":"high",
		"reason":"Community rules violation",
		"content_ref":"post-123",
		"ends_at":"2026-12-01T12:00:00Z",
		"report_id":"report-123"
	}`)

	if err := processor.Process(context.Background(), eventModerationActionApplied, "action-event-1", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notification count = %d, want 1", len(repository.notifications))
	}
	notification := repository.notifications[0]
	if notification.Recipient != "affected-user" || notification.Type != eventModerationActionApplied || notification.PreferenceType != "ACCION_MODERACION" {
		t.Fatalf("unexpected moderation notification: %+v", notification)
	}
	if notification.Actor != nil {
		t.Fatalf("actor = %v, want nil when moderator is not in the contract", notification.Actor)
	}
	if notification.TargetID == nil || *notification.TargetID != "post-123" {
		t.Fatalf("target = %v, want content_ref post-123", notification.TargetID)
	}
	if strings.Contains(string(notification.Data), "reporter_id") {
		t.Fatalf("notification data unexpectedly contains reporter identity: %s", notification.Data)
	}
}

func TestProcessModerationActionAppliedRejectsReporterIDField(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{"affected_user_id":"affected-user","reporter_id":"reporter-secret"}`)

	err := processor.Process(context.Background(), eventModerationActionApplied, "action-event-private", body)
	if err == nil || !IsPermanent(err) {
		t.Fatalf("Process() error = %v, want permanent privacy-contract error", err)
	}
	if len(repository.notifications) != 0 {
		t.Fatalf("notification count = %d, want 0", len(repository.notifications))
	}
}

func TestProcessReportResolvedLooksUpReporterByReportID(t *testing.T) {
	repository := &fakeRepository{reportOwner: "reporter-user"}
	processor := NewProcessor(repository)
	body := []byte(`{"event":"report.resolved","event_id":"resolved-1","report_id":"report-123"}`)

	if err := processor.Process(context.Background(), eventReportResolved, "resolved-1", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 1 {
		t.Fatalf("notification count = %d, want 1", len(repository.notifications))
	}
	notification := repository.notifications[0]
	if notification.Recipient != "reporter-user" || notification.Type != eventReportResolved || notification.PreferenceType != "ACCION_MODERACION" {
		t.Fatalf("unexpected report-resolved notification: %+v", notification)
	}
	if notification.TargetID == nil || *notification.TargetID != "report-123" {
		t.Fatalf("target = %v, want report-123", notification.TargetID)
	}
	if notification.Actor != nil {
		t.Fatalf("actor = %v, want nil", notification.Actor)
	}
}

func TestProcessReportEscalatedNotifiesEveryActiveAdminIdempotently(t *testing.T) {
	repository := &fakeRepository{adminIDs: []string{"admin-a", "admin-b"}}
	processor := NewProcessor(repository)
	body := []byte(`{"event":"report.escalated","event_id":"escalated-1","report_id":"report-456"}`)

	if err := processor.Process(context.Background(), eventReportEscalated, "escalated-1", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(repository.notifications) != 2 {
		t.Fatalf("notification count = %d, want 2", len(repository.notifications))
	}

	seen := make(map[string]string)
	for _, notification := range repository.notifications {
		seen[notification.Recipient] = notification.EventID
		if notification.Type != eventReportEscalated || notification.PreferenceType != "ACCION_MODERACION" {
			t.Errorf("unexpected notification: %+v", notification)
		}
		if notification.TargetID == nil || *notification.TargetID != "report-456" {
			t.Errorf("target = %v, want report-456", notification.TargetID)
		}
	}
	if seen["admin-a"] != "escalated-1:admin-a" || seen["admin-b"] != "escalated-1:admin-b" {
		t.Fatalf("unexpected per-admin idempotency keys: %+v", seen)
	}
}

func TestProcessReportEscalatedRetriesWhenThereAreNoAdmins(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{"report_id":"report-456"}`)

	err := processor.Process(context.Background(), eventReportEscalated, "escalated-empty", body)
	if err == nil || IsPermanent(err) {
		t.Fatalf("Process() error = %v, want retryable configuration error", err)
	}
	if len(repository.notifications) != 0 {
		t.Fatalf("notification count = %d, want 0", len(repository.notifications))
	}
}

func TestProcessCommentReplyResolvesParentCommentOwner(t *testing.T) {
	repository := &fakeRepository{interactionOwner: "comment-owner"}
	processor := NewProcessor(repository)
	body := []byte(`{"user_id":"replier","reply_to_id":"comment-1"}`)

	if err := processor.Process(context.Background(), "comment.replied", "reply-event", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	notification := repository.notifications[0]
	if notification.Recipient != "comment-owner" || notification.Type != eventCommentReplied {
		t.Fatalf("unexpected notification: %+v", notification)
	}
}

func TestProcessUsesExplicitRecipientAndPreservesSystemEvent(t *testing.T) {
	repository := &fakeRepository{}
	processor := NewProcessor(repository)
	body := []byte(`{"user_id":"levelled-user","new_level":4}`)

	if err := processor.Process(context.Background(), "user.level_up", "event-level", body); err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if got := repository.notifications[0].Recipient; got != "levelled-user" {
		t.Fatalf("recipient = %q, want levelled-user", got)
	}
	if repository.notifications[0].Actor != nil {
		t.Fatalf("system notification actor = %v, want nil", repository.notifications[0].Actor)
	}
}

func TestProcessRejectsMalformedAndUnsupportedEvents(t *testing.T) {
	processor := NewProcessor(&fakeRepository{})
	for name, body := range map[string][]byte{
		"malformed":                []byte(`{`),
		"unsupported":              []byte(`{"event":"post.deleted"}`),
		"unsupported legacy event": []byte(`{"event":"message.sent","senderId":"sender","receiverId":"receiver"}`),
	} {
		t.Run(name, func(t *testing.T) {
			err := processor.Process(context.Background(), "", "", body)
			if err == nil || !IsPermanent(err) {
				t.Fatalf("Process() error = %v, want permanent error", err)
			}
		})
	}
}

func TestProcessPropagatesRepositoryFailureAsRetryable(t *testing.T) {
	wantErr := errors.New("database unavailable")
	repository := &errorRepository{fakeRepository: fakeRepository{postOwner: "owner"}, err: wantErr}
	processor := NewProcessor(repository)
	err := processor.Process(context.Background(), "post.liked", "event-1", []byte(`{"userId":"liker","postId":"post-1"}`))
	if !errors.Is(err, wantErr) || IsPermanent(err) {
		t.Fatalf("Process() error = %v, want retryable repository error", err)
	}
}

type errorRepository struct {
	fakeRepository
	err error
}

func (r *errorRepository) ResolvePostOwner(context.Context, string) (string, error) {
	return "", r.err
}
