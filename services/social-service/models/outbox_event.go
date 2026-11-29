package models

import "time"

type OutboxEvent struct {
	EventID       string
	Producer      string
	RoutingKey    string
	Payload       []byte
	CreatedAt     time.Time
	PublishedAt   *time.Time
	Attempts      int
	NextAttemptAt time.Time
	LastError     string
}
