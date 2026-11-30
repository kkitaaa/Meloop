package models

import (
	"testing"

	"github.com/google/uuid"
)

func TestModelTableNamesAndPostUUIDHook(t *testing.T) {
	if (Post{}).TableName() != "publicacion" || (Like{}).TableName() != "interaccion" ||
		(Comment{}).TableName() != "comentario" || (CommentLike{}).TableName() != "comentario_megusta" ||
		(OutboxEvent{}).TableName() != "event_outbox" {
		t.Fatal("model table name does not match the database schema")
	}
	post := &Post{}
	if err := post.BeforeCreate(nil); err != nil {
		t.Fatalf("BeforeCreate: %v", err)
	}
	if _, err := uuid.Parse(post.ID); err != nil {
		t.Fatalf("generated post ID %q is not a UUID: %v", post.ID, err)
	}
	post.ID = "provided-id"
	if err := post.BeforeCreate(nil); err != nil || post.ID != "provided-id" {
		t.Fatalf("BeforeCreate changed provided ID: %q, %v", post.ID, err)
	}
}
