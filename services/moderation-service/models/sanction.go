package models

import "time"

type UserSanction struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	Level     string     `json:"level"`
	ReportID  *string    `json:"report_id"`
	IssuedBy  string     `json:"issued_by"`
	Reason    string     `json:"reason"`
	StartsAt  time.Time  `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	CreatedAt time.Time  `json:"created_at"`
}
