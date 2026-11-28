package controllers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPAuthSessionVerifierUsesValidatedSessionIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/validate" || r.Header.Get("Authorization") != "Bearer valid-session" {
			t.Errorf("solicitud de autenticación inesperada: %s, Authorization=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"id":"usr-authenticated"},"error":null}`))
	}))
	defer server.Close()

	verifier := NewHTTPAuthSessionVerifier(server.URL)
	userID, err := verifier.AuthenticatedUserID(context.Background(), "Bearer valid-session")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if userID != "usr-authenticated" {
		t.Fatalf("userID = %q, want usr-authenticated", userID)
	}
}
