package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPMediaAccessAuthorizerChecksVisibleProfileMedia(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users/usr-owner/profile" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer session-token" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"data": map[string]string{
				"foto_perfil": "profiles/usr-owner/avatar.png",
				"banner":      "banners/usr-owner/banner.png",
			},
		})
	}))
	defer server.Close()

	authorizer := NewHTTPMediaAccessAuthorizer(server.URL, server.URL)
	allowed, err := authorizer.CanAccessProfileMedia(
		context.Background(),
		"usr-viewer",
		"usr-owner",
		"profile_photo",
		"profiles/usr-owner/avatar.png",
		"Bearer session-token",
	)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !allowed {
		t.Fatal("la foto visible en el perfil debería autorizarse")
	}

	allowed, err = authorizer.CanAccessProfileMedia(
		context.Background(),
		"usr-viewer",
		"usr-owner",
		"banners",
		"banners/usr-owner/old-banner.png",
		"Bearer session-token",
	)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if allowed {
		t.Fatal("un banner que ya no está visible en el perfil debe rechazarse")
	}
}

func TestHTTPMediaAccessAuthorizerChecksPostServiceDecision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/media/access" || r.URL.Query().Get("key") != "posts/usr-owner/post.png" {
			t.Errorf("solicitud de autorización inesperada: %s", r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer session-token" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"allowed":true}`))
	}))
	defer server.Close()

	authorizer := NewHTTPMediaAccessAuthorizer(server.URL, server.URL)
	allowed, err := authorizer.CanAccessPostMedia(
		context.Background(),
		"usr-viewer",
		"posts/usr-owner/post.png",
		"Bearer session-token",
	)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !allowed {
		t.Fatal("Post Service autorizó el acceso y debe respetarse")
	}
}
