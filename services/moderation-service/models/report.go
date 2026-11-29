package models

import (
	"encoding/json"
	"time"
)

type ModeratorAssignment struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type ReportListItem struct {
	ID                string               `json:"id"`
	Reason            string               `json:"reason"`
	TargetType        string               `json:"target_type"`
	Status            string               `json:"status"`
	Preview           string               `json:"preview"`
	CreatedAt         time.Time            `json:"created_at"`
	DueAt             time.Time            `json:"due_at"`
	Overdue           bool                 `json:"overdue"`
	AssignedModerator *ModeratorAssignment `json:"assigned_moderator"`
	CanAct            bool                 `json:"can_act"`
}

type ReportList struct {
	Reports    []ReportListItem `json:"reports"`
	Limit      int              `json:"limit"`
	NextCursor string           `json:"next_cursor,omitempty"`
}

type Reporter struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type Sanction struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type StatusChange struct {
	PreviousStatus *string   `json:"previous_status"`
	Status         string    `json:"status"`
	ModeratorID    *string   `json:"moderator_id"`
	Note           string    `json:"note"`
	ChangedAt      time.Time `json:"changed_at"`
}

type ReportDetail struct {
	ID                string               `json:"id"`
	Reason            string               `json:"reason"`
	ReporterDetails   string               `json:"reporter_details,omitempty"`
	Reporter          Reporter             `json:"reporter"`
	TargetType        string               `json:"target_type"`
	Status            string               `json:"status"`
	Resolution        *string              `json:"resolution,omitempty"`
	Snapshot          json.RawMessage      `json:"snapshot"`
	OtherReportsCount int                  `json:"other_reports_count"`
	ReportedUserID    *string              `json:"reported_user_id,omitempty"`
	AssignedModerator *ModeratorAssignment `json:"assigned_moderator"`
	CreatedAt         time.Time            `json:"created_at"`
	DueAt             time.Time            `json:"due_at"`
	SanctionHistory   []Sanction           `json:"sanction_history"`
	StatusHistory     []StatusChange       `json:"status_history"`
}

type ReportStatusResult struct {
	ID         string  `json:"id"`
	Status     string  `json:"status"`
	Resolution *string `json:"resolution,omitempty"`
}

type EscalatedReport struct {
	ID string `json:"report_id"`
}

type ModerationAction struct {
	ID          string    `json:"id"`
	ReportID    string    `json:"report_id"`
	ModeratorID string    `json:"moderator_id"`
	Action      string    `json:"action"`
	TargetType  string    `json:"target_type"`
	TargetID    string    `json:"target_id"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"created_at"`
}

// ModerationActionEvent is the privacy-safe public event persisted in the outbox.
type ModerationActionEvent struct {
	AffectedUserID string     `json:"affected_user_id"`
	Action         string     `json:"action"`
	Severity       string     `json:"severity"`
	Reason         string     `json:"reason"`
	ContentRef     string     `json:"content_ref"`
	EndsAt         *time.Time `json:"ends_at"`
	ReportID       string     `json:"report_id"`
}
