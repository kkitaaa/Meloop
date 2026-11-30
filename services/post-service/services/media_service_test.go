package services

import (
	"mime/multipart"
	"net/textproto"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
)

func TestUploadMediaRejectsUnsupportedAndOversizedFilesBeforeUpload(t *testing.T) {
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
			file := &multipart.FileHeader{Filename: "file", Size: tc.size, Header: textproto.MIMEHeader{"Content-Type": {tc.contentType}}}
			_, err := UploadMedia((*minio.Client)(nil), file)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("UploadMedia error = %v, want containing %q", err, tc.want)
			}
		})
	}
}
