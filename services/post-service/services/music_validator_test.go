package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPMusicValidatorMapsResponses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		wantErr error
	}{
		{name: "exists", status: http.StatusOK},
		{name: "missing", status: http.StatusNotFound, wantErr: ErrMusicNotFound},
		{name: "unavailable", status: http.StatusServiceUnavailable, wantErr: ErrMusicUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/internal/v1/music/validate" || r.URL.Query().Get("type") != "track" || r.URL.Query().Get("id") != "track/with space" {
					t.Errorf("unexpected validation request: %s", r.URL.String())
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			err := NewHTTPMusicValidator(server.URL).ValidateTrack(context.Background(), "track/with space")
			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}
