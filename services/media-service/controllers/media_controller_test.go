package controllers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/media-service/models"
	"github.com/meloop/media-service/services"
	"github.com/meloop/services/common/httpresponse"
)

type mockMediaService struct {
	createPresignedUploadFunc   func(ctx context.Context, userID string, req *models.PresignedUploadRequest) (*models.PresignedUploadResponse, error)
	createPresignedDownloadFunc func(ctx context.Context, userID, key, authorization string) (*models.PresignedDownloadResponse, error)
	verifyMediaFunc             func(ctx context.Context, objectKey string) (*models.VerifyMediaResponse, error)
	resolveProfileImageURLsFunc func(ctx context.Context, objectKeys []string) (map[string]string, error)
}

type mockSessionVerifier struct{}

func (mockSessionVerifier) AuthenticatedUserID(_ context.Context, authorization string) (string, error) {
	if authorization != "Bearer valid-session" {
		return "", ErrInvalidSession
	}
	return "usr-authenticated", nil
}

func (m *mockMediaService) CreatePresignedUpload(ctx context.Context, userID string, req *models.PresignedUploadRequest) (*models.PresignedUploadResponse, error) {
	if m.createPresignedUploadFunc != nil {
		return m.createPresignedUploadFunc(ctx, userID, req)
	}
	return &models.PresignedUploadResponse{
		UploadURL: "http://localhost:9000/meloop-media/profiles/u1/med1.png",
		ObjectKey: "profiles/u1/med1.png",
		MediaID:   "med1",
		ExpiresIn: 900,
	}, nil
}

func (m *mockMediaService) CreatePresignedDownload(ctx context.Context, userID, key, authorization string) (*models.PresignedDownloadResponse, error) {
	if m.createPresignedDownloadFunc != nil {
		return m.createPresignedDownloadFunc(ctx, userID, key, authorization)
	}
	return &models.PresignedDownloadResponse{
		DownloadURL: "https://media.example.test/object",
		ObjectKey:   key,
		ExpiresIn:   900,
	}, nil
}

func (m *mockMediaService) VerifyMedia(ctx context.Context, objectKey string) (*models.VerifyMediaResponse, error) {
	if m.verifyMediaFunc != nil {
		return m.verifyMediaFunc(ctx, objectKey)
	}
	return &models.VerifyMediaResponse{
		Exists:      true,
		ObjectKey:   objectKey,
		ContentType: "image/png",
		SizeBytes:   2048,
	}, nil
}

func (m *mockMediaService) ResolveProfileImageURLs(ctx context.Context, objectKeys []string) (map[string]string, error) {
	if m.resolveProfileImageURLsFunc != nil {
		return m.resolveProfileImageURLsFunc(ctx, objectKeys)
	}
	return map[string]string{}, nil
}

func setupTestRouter(srv services.MediaService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	ctrl := NewMediaController(srv, mockSessionVerifier{})

	r.POST("/media/upload", ctrl.RequireAuthenticatedSession, ctrl.GeneratePresignedUpload)
	r.POST("/v1/media/upload", ctrl.RequireAuthenticatedSession, ctrl.GeneratePresignedUpload)
	r.POST("/media/verify", ctrl.VerifyMedia)
	r.GET("/media/verify", ctrl.VerifyMedia)
	r.GET("/media/download-url", ctrl.RequireAuthenticatedSession, ctrl.GeneratePresignedDownload)

	return r
}

func TestMediaController_GeneratePresignedUpload_200(t *testing.T) {
	srv := &mockMediaService{}
	router := setupTestRouter(srv)

	body, _ := json.Marshal(models.PresignedUploadRequest{
		ResourceType: "profile_photo",
		ContentType:  "image/png",
		FileName:     "avatar.png",
		FileSize:     1024,
	})

	req, _ := http.NewRequest(http.MethodPost, "/v1/media/upload", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("X-User-ID", "usr-123")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba código 200, se obtuvo: %d, body: %s", w.Code, w.Body.String())
	}

	var resp httpresponse.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("error al deserializar respuesta: %v", err)
	}

	if !resp.Success {
		t.Error("se esperaba success=true")
	}
}

func TestMediaController_GeneratePresignedUpload_NoAutenticado_401(t *testing.T) {
	srv := &mockMediaService{}
	router := setupTestRouter(srv)

	body, _ := json.Marshal(models.PresignedUploadRequest{
		ResourceType: "profile_photo",
		ContentType:  "image/png",
		FileName:     "avatar.png",
		FileSize:     1024,
	})

	req, _ := http.NewRequest(http.MethodPost, "/v1/media/upload", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	// Sin cabecera X-User-ID

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba código 401 para petición no autenticada, se obtuvo: %d", w.Code)
	}
}

func TestMediaController_GeneratePresignedUpload_Validacion_400(t *testing.T) {
	srv := &mockMediaService{
		createPresignedUploadFunc: func(ctx context.Context, userID string, req *models.PresignedUploadRequest) (*models.PresignedUploadResponse, error) {
			return nil, &services.ValidationError{
				Field:   "content_type",
				Issue:   "invalid_format",
				Message: "Formato no permitido",
			}
		},
	}
	router := setupTestRouter(srv)

	body, _ := json.Marshal(models.PresignedUploadRequest{
		ResourceType: "profile_photo",
		ContentType:  "application/pdf",
		FileSize:     1024,
	})

	req, _ := http.NewRequest(http.MethodPost, "/v1/media/upload", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("X-User-ID", "usr-123")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("se esperaba código 400, se obtuvo: %d", w.Code)
	}

	var resp httpresponse.Response
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == nil || resp.Error.Code != httpresponse.ErrValidation {
		t.Errorf("error esperado VALIDATION_ERROR, se obtuvo: %+v", resp.Error)
	}
}

func TestMediaController_VerifyMedia_404(t *testing.T) {
	srv := &mockMediaService{
		verifyMediaFunc: func(ctx context.Context, objectKey string) (*models.VerifyMediaResponse, error) {
			return nil, services.ErrObjectNotFound
		},
	}
	router := setupTestRouter(srv)

	req, _ := http.NewRequest(http.MethodGet, "/media/verify?key=profiles/u1/inexistente.png", nil)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("se esperaba código 404, se obtuvo: %d", w.Code)
	}
}

func TestMediaController_VerifyMedia_FalloAlmacenamiento_502(t *testing.T) {
	srv := &mockMediaService{
		verifyMediaFunc: func(ctx context.Context, objectKey string) (*models.VerifyMediaResponse, error) {
			return nil, fmtError()
		},
	}
	router := setupTestRouter(srv)

	req, _ := http.NewRequest(http.MethodGet, "/media/verify?key=profiles/u1/test.png", nil)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("se esperaba código 502, se obtuvo: %d", w.Code)
	}
}

func TestMediaController_GeneratePresignedDownload(t *testing.T) {
	service := &mockMediaService{
		createPresignedDownloadFunc: func(_ context.Context, userID, key, authorization string) (*models.PresignedDownloadResponse, error) {
			if userID != "usr-authenticated" {
				t.Errorf("userID = %q, want identity validated from session", userID)
			}
			if key != "profiles/usr-1/avatar.png" {
				t.Errorf("objectKey = %q", key)
			}
			if authorization != "Bearer valid-session" {
				t.Errorf("authorization = %q", authorization)
			}
			return &models.PresignedDownloadResponse{DownloadURL: "https://media.example.test/object", ObjectKey: key, ExpiresIn: 900}, nil
		},
	}
	router := setupTestRouter(service)
	req, _ := http.NewRequest(http.MethodGet, "/media/download-url?key=profiles/usr-1/avatar.png", nil)
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("X-User-ID", "usr-1")
	req.Header.Set("X-User-Id", "spoofed-user")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("se esperaba código 200, se obtuvo: %d, body: %s", w.Code, w.Body.String())
	}
	var response httpresponse.Response
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("error al deserializar respuesta: %v", err)
	}
	if !response.Success {
		t.Fatal("se esperaba success=true")
	}
}

func TestMediaController_GeneratePresignedDownload_RequiresUser(t *testing.T) {
	router := setupTestRouter(&mockMediaService{})
	req, _ := http.NewRequest(http.MethodGet, "/media/download-url?key=profiles/usr-1/avatar.png", nil)
	req.Header.Set("X-User-ID", "usr-1")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("se esperaba código 401, se obtuvo: %d", w.Code)
	}
}

func TestMediaController_GeneratePresignedDownload_RejectsSpoofedIdentityHeaders(t *testing.T) {
	router := setupTestRouter(&mockMediaService{})
	req := httptest.NewRequest(http.MethodGet, "/media/download-url?key=profiles/usr-1/avatar.png", nil)
	req.Header.Set("X-User-ID", "usr-1")
	req.Header.Set("X-User-Id", "usr-1")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("headers falsificados deben responder 401, se obtuvo %d", w.Code)
	}
}

func TestMediaController_GeneratePresignedDownload_RejectsUnauthorizedObject(t *testing.T) {
	service := &mockMediaService{
		createPresignedDownloadFunc: func(context.Context, string, string, string) (*models.PresignedDownloadResponse, error) {
			return nil, services.ErrAccessDenied
		},
	}
	router := setupTestRouter(service)
	req := httptest.NewRequest(http.MethodGet, "/media/download-url?key=profiles/usr-1/avatar.png", nil)
	req.Header.Set("Authorization", "Bearer valid-session")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("acceso ajeno debe responder 403, se obtuvo %d", w.Code)
	}
}

func TestMediaController_GeneratePresignedDownload_RejectsInvalidKey(t *testing.T) {
	service := &mockMediaService{
		createPresignedDownloadFunc: func(context.Context, string, string, string) (*models.PresignedDownloadResponse, error) {
			return nil, &services.ValidationError{Field: "object_key", Issue: "invalid_path", Message: "clave inválida"}
		},
	}
	router := setupTestRouter(service)
	req := httptest.NewRequest(http.MethodGet, "/media/download-url?key=private/secrets.txt", nil)
	req.Header.Set("Authorization", "Bearer valid-session")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("clave inválida debe responder 400, se obtuvo %d", w.Code)
	}
}

func fmtError() error {
	return services.ErrStorageUnreachable
}

func TestMediaController_ResolveProfileImageURLs_InternalAuth(t *testing.T) {
	key := "profiles/u1/foto.png"
	called := false
	srv := &mockMediaService{
		resolveProfileImageURLsFunc: func(ctx context.Context, objectKeys []string) (map[string]string, error) {
			called = true
			if len(objectKeys) != 1 || objectKeys[0] != key {
				t.Fatalf("claves recibidas inesperadas: %#v", objectKeys)
			}
			return map[string]string{key: "https://media.test/firmada?signature=test"}, nil
		},
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	ctrl := NewMediaController(srv)
	router.POST("/internal/media/profile-urls", InternalServiceRequired("service-token"), ctrl.ResolveProfileImageURLs)

	t.Run("Token válido devuelve URLs firmadas", func(t *testing.T) {
		called = false
		body, _ := json.Marshal(models.ProfileImageURLsRequest{ObjectKeys: []string{key}})
		req, _ := http.NewRequest(http.MethodPost, "/internal/media/profile-urls", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer service-token")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK || !called {
			t.Fatalf("se esperaba 200 y llamada al servicio, se obtuvo %d y called=%v", w.Code, called)
		}
		var resp struct {
			Data models.ProfileImageURLsResponse `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("respuesta inválida: %v", err)
		}
		if resp.Data.URLs[key] != "https://media.test/firmada?signature=test" {
			t.Fatalf("URL inesperada: %#v", resp.Data.URLs)
		}
	})

	t.Run("Token inválido no resuelve imágenes", func(t *testing.T) {
		called = false
		body, _ := json.Marshal(models.ProfileImageURLsRequest{ObjectKeys: []string{key}})
		req, _ := http.NewRequest(http.MethodPost, "/internal/media/profile-urls", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer wrong-token")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized || called {
			t.Fatalf("se esperaba 401 sin llamar al servicio, se obtuvo %d y called=%v", w.Code, called)
		}
	})
}
