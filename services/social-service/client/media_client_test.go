package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/social-service/client"
)

func TestMediaClient_ResolveProfileImageURLs(t *testing.T) {
	t.Run("Envía token y decodifica URLs", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/internal/media/profile-urls" {
				http.NotFound(w, r)
				return
			}
			if r.Header.Get("Authorization") != "Bearer media-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var req struct {
				ObjectKeys []string `json:"object_keys"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if len(req.ObjectKeys) != 1 || req.ObjectKeys[0] != "profiles/u1/foto.png" {
				t.Fatalf("claves recibidas inesperadas: %#v", req.ObjectKeys)
			}
			httpresponse.Success(w, http.StatusOK, map[string]any{
				"urls": map[string]string{"profiles/u1/foto.png": "https://media.test/firmada"},
			})
		}))
		defer server.Close()

		urls, err := client.NewMediaClient(server.URL, "media-token").ResolveProfileImageURLs(
			context.Background(), []string{"profiles/u1/foto.png"})
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		if urls["profiles/u1/foto.png"] != "https://media.test/firmada" {
			t.Fatalf("URL inesperada: %#v", urls)
		}
	})

	t.Run("Sin claves no llama a media-service", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Fatal("no debía realizarse ninguna petición")
		}))
		defer server.Close()

		urls, err := client.NewMediaClient(server.URL, "media-token").ResolveProfileImageURLs(context.Background(), nil)
		if err != nil || len(urls) != 0 {
			t.Fatalf("se esperaba mapa vacío sin error, se obtuvo %#v, %v", urls, err)
		}
	})

	t.Run("Respuesta fallida devuelve error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpresponse.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "token inválido")
		}))
		defer server.Close()

		_, err := client.NewMediaClient(server.URL, "wrong").ResolveProfileImageURLs(
			context.Background(), []string{"profiles/u1/foto.png"})
		if err == nil {
			t.Fatal("se esperaba error")
		}
	})
}
