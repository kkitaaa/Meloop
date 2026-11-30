package services

import (
	"encoding/base64"
	"testing"
)

func TestMediaObjectKeyRequiresOwnedMinIOObject(t *testing.T) {
	ownerID := "user-123"
	ownerKey := base64.RawURLEncoding.EncodeToString([]byte(ownerID))
	validURL := "http://minio:9000/" + bucketName + "/posts/" + ownerKey + "/object.jpg"

	got, err := mediaObjectKey(ownerID, validURL, "minio:9000")
	if err != nil {
		t.Fatalf("expected owned URL to be accepted, got error: %v", err)
	}
	if want := "posts/" + ownerKey + "/object.jpg"; got != want {
		t.Fatalf("expected object key %q, got %q", want, got)
	}

	tests := []struct {
		name string
		url  string
	}{
		{name: "foreign host", url: "http://evil.test/" + bucketName + "/posts/" + ownerKey + "/object.jpg"},
		{name: "foreign owner", url: "http://minio:9000/" + bucketName + "/posts/b3RoZXI/object.jpg"},
		{name: "bucket prefix in unrelated path", url: "http://minio:9000/attacker/" + bucketName + "/posts/" + ownerKey + "/object.jpg"},
		{name: "path traversal", url: "http://minio:9000/" + bucketName + "/posts/" + ownerKey + "/%2e%2e/secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := mediaObjectKey(ownerID, tt.url, "minio:9000"); err == nil {
				t.Fatalf("expected URL %q to be rejected", tt.url)
			}
		})
	}
}
