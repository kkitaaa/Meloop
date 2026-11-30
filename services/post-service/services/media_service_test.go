package services

import "testing"

func TestMediaObjectKeyRequiresOwnedMinIOObject(t *testing.T) {
	ownerID := "user-123"
	objectKey := "users/" + ownerID + "/550e8400-e29b-41d4-a716-446655440000.jpg"
	validURL := "http://minio:9000/" + bucketName + "/" + objectKey

	got, ok := ExtractOwnedMinioObjectKey(validURL, ownerID, "minio:9000")
	if !ok {
		t.Fatal("expected URL for author's media object to be accepted")
	}
	if got != objectKey {
		t.Fatalf("expected object key %q, got %q", objectKey, got)
	}

	tests := []struct {
		name string
		url  string
	}{
		{name: "foreign host", url: "http://evil.test/" + bucketName + "/" + objectKey},
		{name: "foreign owner", url: "http://minio:9000/" + bucketName + "/users/other/550e8400-e29b-41d4-a716-446655440000.jpg"},
		{name: "bucket prefix in unrelated path", url: "http://minio:9000/attacker/" + bucketName + "/" + objectKey},
		{name: "path traversal", url: "http://minio:9000/" + bucketName + "/users/" + ownerID + "/%2e%2e/secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, ok := ExtractOwnedMinioObjectKey(tt.url, ownerID, "minio:9000"); ok {
				t.Fatalf("expected URL %q to be rejected", tt.url)
			}
		})
	}
}
