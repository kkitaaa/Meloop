package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/meloop/notification-service/models"
)

type Repository interface {
	ResolvePostOwner(context.Context, string) (string, error)
	ResolveInteractionOwner(context.Context, string) (string, error)
	ResolveReportOwner(context.Context, string) (string, error)
	ListAdminIDs(context.Context) ([]string, error)
	Create(context.Context, models.Notification) error
}

type Processor struct {
	repository Repository
}

const (
	eventPostLiked               = "post.liked"
	eventCommentLiked            = "comment.liked"
	eventCommentCreated          = "comment.created"
	eventCommentCommented        = "comment.commented"
	eventCommentReplied          = "comment.replied"
	eventFriendRequested         = "friend.requested"
	eventFriendAccepted          = "friend.accepted"
	eventMessageSent             = "message.sent"
	eventReportCreated           = "report.created"
	eventModerationAction        = "moderation.action"
	eventModerationActionApplied = "moderation.action.applied"
	eventReportResolved          = "report.resolved"
	eventReportEscalated         = "report.escalated"
	eventUserLevelUp             = "user.level_up"
	eventRewardUnlocked          = "reward.unlocked"
	eventLikeCreated             = "like.created"
)

type notificationFields struct {
	actor     string
	recipient string
	targetID  string
}

type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

func IsPermanent(err error) bool {
	var target permanentError
	if errors.As(err, &target) || errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		// Invalid references, null values, and check/unique violations cannot
		// recover by endlessly requeueing the same event.
		switch databaseError.Code {
		case "23502", "23503", "23505", "23514":
			return true
		}
	}
	return false
}

func NewProcessor(repository Repository) *Processor {
	return &Processor{repository: repository}
}

func (p *Processor) Process(ctx context.Context, routingKey, messageID string, body []byte) error {
	var event models.Event
	if err := json.Unmarshal(body, &event); err != nil {
		return permanentError{fmt.Errorf("decode event: %w", err)}
	}

	typeName := normalizeEventName(routingKey)
	if typeName == "" {
		typeName = normalizeEventName(event.Name)
	}
	// The post service uses comment.created for both top-level comments and replies.
	// Its targetType distinguishes the two cases.
	if typeName == eventCommentCreated && event.TargetType == "comment" {
		typeName = eventCommentReplied
	}
	if !supportedEvents[typeName] {
		return permanentError{fmt.Errorf("unsupported notification event %q", typeName)}
	}

	// The affected user must never receive the reporter's identity. Since the
	// original payload is stored as notification data, reject the whole event
	// if that field is present instead of merely ignoring it during processing.
	if typeName == eventModerationActionApplied && event.ContainsReporterID {
		return permanentError{errors.New("moderation.action.applied must not contain reporter_id")}
	}

	eventID := firstNonEmpty(messageID, event.EventID, event.ID)
	if eventID == "" {
		digest := sha256.Sum256(append([]byte(typeName+":"), body...))
		eventID = hex.EncodeToString(digest[:])
	}

	preference := preferenceType(typeName)
	if preference == "" {
		return permanentError{fmt.Errorf("notification event %q has no preference mapping", typeName)}
	}

	// Escalation is a fan-out event: one notification per active administrator.
	// The recipient is part of the idempotency key so every admin gets one row.
	if typeName == eventReportEscalated {
		if event.ReportID == "" {
			return permanentError{errors.New("report.escalated is missing report_id")}
		}
		adminIDs, err := p.repository.ListAdminIDs(ctx)
		if err != nil {
			return fmt.Errorf("resolve active administrators: %w", err)
		}
		if len(adminIDs) == 0 {
			return fmt.Errorf("report.escalated has no active administrators; retry after administrator configuration is corrected")
		}
		for _, adminID := range adminIDs {
			adminID = firstNonEmpty(adminID)
			if adminID == "" {
				continue
			}
			targetID := event.ReportID
			notification := models.Notification{
				EventID:        eventID + ":" + adminID,
				Recipient:      adminID,
				Type:           typeName,
				PreferenceType: preference,
				TargetID:       &targetID,
				Data:           body,
			}
			if err := p.repository.Create(ctx, notification); err != nil {
				return fmt.Errorf("create escalation notification for administrator %q: %w", adminID, err)
			}
		}
		return nil
	}

	fields, err := p.resolveFields(ctx, typeName, event)
	if err != nil {
		return err
	}
	if fields.actor != "" && fields.actor == fields.recipient {
		return nil
	}

	notificationType := typeName
	if typeName == eventLikeCreated {
		switch event.TargetType {
		case "post":
			notificationType = eventPostLiked
		case "comment":
			notificationType = eventCommentLiked
		}
	}

	notification := models.Notification{
		EventID:        eventID,
		Recipient:      fields.recipient,
		Type:           notificationType,
		PreferenceType: preference,
		Data:           body,
	}
	if fields.actor != "" {
		notification.Actor = &fields.actor
	}
	if fields.targetID != "" {
		notification.TargetID = &fields.targetID
	}
	return p.repository.Create(ctx, notification)
}

func preferenceType(eventType string) string {
	switch eventType {
	case eventPostLiked, eventCommentLiked, eventLikeCreated:
		return "LIKE"
	case eventCommentCreated, eventCommentCommented:
		return "COMENTARIO"
	case eventCommentReplied:
		return "RESPUESTA"
	case eventFriendRequested:
		return "SOLICITUD_AMISTAD"
	case eventFriendAccepted:
		return "SOLICITUD_AMISTAD_ACEPTADA"
	case eventMessageSent:
		return "MENSAJE"
	case eventReportCreated, eventModerationAction, eventModerationActionApplied, eventReportResolved, eventReportEscalated:
		return "ACCION_MODERACION"
	case eventUserLevelUp:
		return "SUBIDA_NIVEL"
	case eventRewardUnlocked:
		return "RECOMPENSA_DESBLOQUEADA"
	default:
		return ""
	}
}

func (p *Processor) resolveFields(ctx context.Context, typeName string, event models.Event) (notificationFields, error) {
	fields := notificationFields{
		actor:     firstNonEmpty(event.ActorID, event.ModeratorID),
		recipient: firstNonEmpty(event.RecipientID, event.TargetUserID, event.AffectedUserID),
	}
	switch typeName {
	case eventPostLiked, eventCommentCreated, eventCommentCommented:
		fields.actor = firstNonEmpty(event.ActorID, event.CommentAuthorID, event.UserID)
		fields.recipient = firstNonEmpty(fields.recipient, validTargetAuthor(event.TargetAuthorID))

		objectID := firstNonEmpty(event.PostID, event.TargetID)
		fields.targetID = objectID

		if typeName == eventCommentCreated && event.TargetType == "comment" {
			fields.targetID = firstNonEmpty(event.TargetID, event.CommentID)
			return p.resolveOwner(
				ctx,
				fields,
				event.TargetID,
				p.repository.ResolveInteractionOwner,
				"comment",
			)
		}

		return p.resolveOwner(
			ctx,
			fields,
			objectID,
			p.repository.ResolvePostOwner,
			"post",
		)
	case eventLikeCreated:
		fields.actor = firstNonEmpty(event.LikerID, event.UserID, event.ActorID)
		fields.recipient = firstNonEmpty(fields.recipient, validTargetAuthor(event.TargetAuthorID))
		fields.targetID = event.TargetID

		if event.TargetType != "post" && event.TargetType != "comment" {
			return notificationFields{}, permanentError{fmt.Errorf("like.created has unsupported target type %q", event.TargetType)}
		}
		if fields.actor == "" {
			return notificationFields{}, permanentError{errors.New("like.created is missing liker_id")}
		}
		if fields.recipient == "" {
			return notificationFields{}, permanentError{errors.New("like.created is missing target_author_id")}
		}
		if fields.targetID == "" {
			return notificationFields{}, permanentError{errors.New("like.created is missing target_id")}
		}
		return fields, nil
	case eventCommentLiked:
		fields.actor = firstNonEmpty(event.ActorID, event.UserID)
		fields.recipient = firstNonEmpty(fields.recipient, validTargetAuthor(event.TargetAuthorID))
		fields.targetID = event.CommentID
		return p.resolveOwner(ctx, fields, event.CommentID, p.repository.ResolveInteractionOwner, "comment")
	case eventCommentReplied:
		fields.actor = firstNonEmpty(event.ActorID, event.UserID, event.CommentAuthorID)
		fields.recipient = firstNonEmpty(fields.recipient, validTargetAuthor(event.TargetAuthorID))
		fields.targetID = firstNonEmpty(event.TargetID, event.CommentID)
		return p.resolveOwner(ctx, fields, firstNonEmpty(event.TargetID, event.CommentID), p.repository.ResolveInteractionOwner, "comment")
	case eventFriendRequested:
		fields.actor = firstNonEmpty(event.SenderID, fields.actor)
		fields.recipient = firstNonEmpty(fields.recipient, event.ReceiverID)
		fields.targetID = event.SenderID
	case eventFriendAccepted:
		fields.actor = firstNonEmpty(event.ReceiverID, fields.actor)
		fields.recipient = firstNonEmpty(fields.recipient, event.SenderID)
		fields.targetID = event.SenderID
	case eventMessageSent:
		fields.actor = firstNonEmpty(event.SenderID, fields.actor)
		fields.recipient = firstNonEmpty(fields.recipient, event.ReceiverID)
		fields.targetID = event.MessageID
	case eventUserLevelUp, eventRewardUnlocked:
		fields.recipient = firstNonEmpty(fields.recipient, event.UserID)
	case eventReportResolved:
		if event.ReportID == "" {
			return notificationFields{}, permanentError{errors.New("report.resolved is missing report_id")}
		}
		reporterID, err := p.repository.ResolveReportOwner(ctx, event.ReportID)
		if err != nil {
			return notificationFields{}, fmt.Errorf("resolve report author: %w", err)
		}
		fields.recipient = reporterID
		fields.targetID = event.ReportID
	case eventModerationActionApplied:
		// The event's contract identifies the affected user. Do not accept a
		// generic recipient field that could redirect the private notice.
		fields.actor = firstNonEmpty(event.ModeratorID, event.ActorID)
		fields.recipient = event.AffectedUserID
		fields.targetID = firstNonEmpty(event.ContentRef, event.ReportID)
	case eventReportCreated, eventModerationAction:
		fields.actor = firstNonEmpty(event.ModeratorID, fields.actor)
	}
	if fields.recipient == "" {
		return notificationFields{}, permanentError{fmt.Errorf("event %q is missing recipient user ID", typeName)}
	}
	return fields, nil
}

func (p *Processor) resolveOwner(
	ctx context.Context,
	fields notificationFields,
	objectID string,
	resolve func(context.Context, string) (string, error),
	objectType string,
) (notificationFields, error) {
	if fields.actor == "" {
		return notificationFields{}, permanentError{errors.New("event is missing actor user ID")}
	}
	if fields.recipient == "" {
		if objectID == "" {
			return notificationFields{}, permanentError{fmt.Errorf("event is missing %s ID or recipient ID", objectType)}
		}
		recipient, err := resolve(ctx, objectID)
		if err != nil {
			return notificationFields{}, fmt.Errorf("resolve %s owner: %w", objectType, err)
		}
		fields.recipient = recipient
	}
	if fields.recipient == "" {
		return notificationFields{}, permanentError{fmt.Errorf("event is missing %s owner", objectType)}
	}
	return fields, nil
}

var supportedEvents = map[string]bool{
	eventPostLiked:               true,
	eventCommentLiked:            true,
	eventCommentCreated:          true,
	eventCommentCommented:        true,
	eventCommentReplied:          true,
	eventFriendRequested:         true,
	eventFriendAccepted:          true,
	eventMessageSent:             true,
	eventReportCreated:           true,
	eventModerationAction:        true,
	eventModerationActionApplied: true,
	eventReportResolved:          true,
	eventReportEscalated:         true,
	eventUserLevelUp:             true,
	eventRewardUnlocked:          true,
	eventLikeCreated:             true,
}

func normalizeEventName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.NewReplacer("_", ".", "-", ".", " ", ".").Replace(value)
	switch value {
	case "postliked":
		return "post.liked"
	case "commentcreated":
		return "comment.created"
	case "friendrequested":
		return "friend.requested"
	case "friendaccepted":
		return "friend.accepted"
	case "user.level.up", "userlevelup":
		return eventUserLevelUp
	case "rewardunlocked":
		return eventRewardUnlocked
	default:
		return value
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func validTargetAuthor(value string) string {
	value = firstNonEmpty(value)
	if strings.HasPrefix(strings.ToLower(value), "placeholder_") {
		return ""
	}
	return value
}
