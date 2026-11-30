package services

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/minio/minio-go/v7"
)

type mediaCleanupStore interface {
	ListPendingMediaCleanup(context.Context, int) ([]models.OutboxEvent, error)
	MarkMediaCleanupComplete(context.Context, string) error
	MarkMediaCleanupRejected(context.Context, string, string) error
	RecordMediaCleanupFailure(context.Context, string, string) error
}

type mediaCleanupPayload struct {
	OwnerID  string `json:"owner_id"`
	MediaURL string `json:"media_url"`
}

// RunMediaCleanup retries durable MinIO cleanup jobs until they complete.
func RunMediaCleanup(ctx context.Context, store mediaCleanupStore, minioClient *minio.Client) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		dispatchMediaCleanup(ctx, store, minioClient)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func dispatchMediaCleanup(ctx context.Context, store mediaCleanupStore, minioClient *minio.Client) {
	events, err := store.ListPendingMediaCleanup(ctx, 50)
	if err != nil {
		log.Printf("media cleanup queue read failed: %v", err)
		return
	}
	for _, event := range events {
		if ctx.Err() != nil {
			return
		}
		var payload mediaCleanupPayload
		cleanupErr := json.Unmarshal(event.Payload, &payload)
		if cleanupErr == nil {
			if strings.TrimSpace(payload.MediaURL) == "" {
				if err := store.MarkMediaCleanupComplete(ctx, event.EventID); err != nil {
					log.Printf("media cleanup completion record failed for event %s: %v", event.EventID, err)
				}
				continue
			} else if minioClient == nil {
				cleanupErr = errors.New("MinIO no está disponible para limpiar el archivo")
			} else if _, ok := ExtractOwnedMinioObjectKey(payload.MediaURL, payload.OwnerID, minioClient.EndpointURL().Host); !ok {
				cleanupErr = errors.New("la URL no pertenece a un objeto multimedia del autor")
				log.Printf("media cleanup rejected for event %s: %v", event.EventID, cleanupErr)
				if recordErr := store.MarkMediaCleanupRejected(ctx, event.EventID, cleanupErr.Error()); recordErr != nil {
					log.Printf("media cleanup rejection record failed for event %s: %v", event.EventID, recordErr)
				}
				continue
			} else {
				cleanupErr = DeleteMediaForOwner(ctx, minioClient, payload.OwnerID, payload.MediaURL)
			}
		}
		if cleanupErr != nil {
			log.Printf("media cleanup failed for event %s (attempt %d): %v", event.EventID, event.Attempts+1, cleanupErr)
			if recordErr := store.RecordMediaCleanupFailure(ctx, event.EventID, cleanupErr.Error()); recordErr != nil {
				log.Printf("media cleanup retry record failed for event %s: %v", event.EventID, recordErr)
			}
			continue
		}
		if err := store.MarkMediaCleanupComplete(ctx, event.EventID); err != nil {
			log.Printf("media cleanup completion record failed for event %s: %v", event.EventID, err)
		}
	}
}
