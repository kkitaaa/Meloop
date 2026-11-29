package controllers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type spotifyValidatorFake struct {
	exists   bool
	err      error
	kind, id string
}

func (f *spotifyValidatorFake) Exists(_ context.Context, kind, id string) (bool, error) {
	f.kind, f.id = kind, id
	return f.exists, f.err
}

type trackEnsurerFake struct {
	id    string
	err   error
	calls int
}

func (f *trackEnsurerFake) EnsureTrack(_ context.Context, id string) error {
	f.calls++
	f.id = id
	return f.err
}

func TestMusicValidationEndpointAndEnsureTrack(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		exists                bool
		spotifyErr, ensureErr error
		wantStatus            int
		ensureCalls           int
	}{
		{name: "valid", exists: true, wantStatus: http.StatusOK, ensureCalls: 1},
		{name: "missing", exists: false, wantStatus: http.StatusNotFound},
		{name: "spotify unavailable", spotifyErr: errors.New("offline"), wantStatus: http.StatusServiceUnavailable},
		{name: "catalog unavailable", exists: true, ensureErr: errors.New("database error"), wantStatus: http.StatusServiceUnavailable, ensureCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spotify := &spotifyValidatorFake{exists: tc.exists, err: tc.spotifyErr}
			tracks := &trackEnsurerFake{err: tc.ensureErr}
			handler := NewMusicValidationController(spotify, tracks)
			request := httptest.NewRequest(http.MethodGet, "/internal/v1/music/validate?type=track&id=spotify-track", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", response.Code, tc.wantStatus, response.Body.String())
			}
			if spotify.kind != "track" || spotify.id != "spotify-track" {
				t.Fatalf("validated %s/%s", spotify.kind, spotify.id)
			}
			if tracks.calls != tc.ensureCalls {
				t.Fatalf("EnsureTrack calls = %d, want %d", tracks.calls, tc.ensureCalls)
			}
			if tc.ensureCalls > 0 && tracks.id != "spotify-track" {
				t.Fatalf("ensured %s", tracks.id)
			}
		})
	}
}
