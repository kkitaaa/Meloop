package repositories

import (
	"strings"
	"testing"
)

func TestSnapshotPreviewUsesFirst140Characters(t *testing.T) {
	text := strings.Repeat("á", 141)
	preview, err := snapshotPreview(`{"text":"`+text+`"}`, 140)
	if err != nil {
		t.Fatal(err)
	}
	if got := []rune(preview); len(got) != 140 {
		t.Fatalf("preview length = %d, want 140", len(got))
	}
	if preview != strings.Repeat("á", 140) {
		t.Fatalf("preview = %q, want first 140 snapshot characters", preview)
	}
}
