package services

import (
	"strings"
	"testing"
)

func TestValidateMediaMetadataRejectsUnsupportedAndOversizedFiles(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		size        int64
		want        string
	}{
		{name: "unsupported", contentType: "text/plain", size: 1, want: "formato no soportado"},
		{name: "oversized image", contentType: "image/png", size: maxImageSize + 1, want: "imagen supera"},
		{name: "oversized audio", contentType: "audio/mpeg", size: maxAudioSize + 1, want: "audio supera"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMediaMetadata(tc.contentType, tc.size)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateMediaMetadata() error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestValidateMediaMetadataAcceptsSupportedFiles(t *testing.T) {
	for _, tc := range []struct {
		contentType string
		size        int64
	}{
		{contentType: "image/jpeg", size: 1024},
		{contentType: "image/png", size: 1024},
		{contentType: "audio/mpeg", size: 1024},
		{contentType: "audio/wav", size: 1024},
	} {
		if err := validateMediaMetadata(tc.contentType, tc.size); err != nil {
			t.Errorf("validateMediaMetadata(%q, %d) error = %v", tc.contentType, tc.size, err)
		}
	}
}
