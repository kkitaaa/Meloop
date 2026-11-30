package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meloop/media-service/models"
)

type mockStorageRepository struct {
	presignedUploadURLFunc   func(ctx context.Context, objectKey, contentType string, expires time.Duration) (string, error)
	presignedDownloadURLFunc func(ctx context.Context, objectKey string, expires time.Duration) (string, error)
	objectExistsFunc         func(ctx context.Context, objectKey string) (bool, int64, string, error)
	deleteObjectFunc         func(ctx context.Context, objectKey string) error
}

type mockMediaAccessAuthorizer struct {
	profileAllowed bool
	postAllowed    bool
	err            error
	profileCalls   int
	postCalls      int
}

func (m *mockMediaAccessAuthorizer) CanAccessProfileMedia(context.Context, string, string, string, string, string) (bool, error) {
	m.profileCalls++
	return m.profileAllowed, m.err
}

func (m *mockMediaAccessAuthorizer) CanAccessPostMedia(context.Context, string, string, string) (bool, error) {
	m.postCalls++
	return m.postAllowed, m.err
}

func (m *mockStorageRepository) GeneratePresignedUploadURL(ctx context.Context, objectKey, contentType string, expires time.Duration) (string, error) {
	if m.presignedUploadURLFunc != nil {
		return m.presignedUploadURLFunc(ctx, objectKey, contentType, expires)
	}
	return "http://localhost:9000/meloop-media/" + objectKey + "?signature=test", nil
}

func (m *mockStorageRepository) GeneratePresignedDownloadURL(ctx context.Context, objectKey string, expires time.Duration) (string, error) {
	if m.presignedDownloadURLFunc != nil {
		return m.presignedDownloadURLFunc(ctx, objectKey, expires)
	}
	return "http://localhost:9000/meloop-media/" + objectKey + "?signature=test", nil
}

func (m *mockStorageRepository) ObjectExists(ctx context.Context, objectKey string) (bool, int64, string, error) {
	if m.objectExistsFunc != nil {
		return m.objectExistsFunc(ctx, objectKey)
	}
	return true, 1024, "image/png", nil
}

func (m *mockStorageRepository) DeleteObject(ctx context.Context, objectKey string) error {
	if m.deleteObjectFunc != nil {
		return m.deleteObjectFunc(ctx, objectKey)
	}
	return nil
}

func TestCreatePresignedUpload_Exitoso_FotoPerfil(t *testing.T) {
	repo := &mockStorageRepository{}
	srv := NewMediaService(repo)

	req := &models.PresignedUploadRequest{
		ResourceType: "profile_photo",
		ContentType:  "image/png",
		FileName:     "avatar.png",
		FileSize:     1024 * 500, // 500 KB
	}

	resp, err := srv.CreatePresignedUpload(context.Background(), "usr-123", req)
	if err != nil {
		t.Fatalf("se esperaba éxito pero ocurrió error: %v", err)
	}

	if resp == nil {
		t.Fatal("se esperaba respuesta no nula")
	}

	if !strings.HasPrefix(resp.ObjectKey, "profiles/usr-123/") {
		t.Errorf("clave de objeto incorrecta: %s, esperaba prefijo 'profiles/usr-123/'", resp.ObjectKey)
	}

	if !strings.HasSuffix(resp.ObjectKey, ".png") {
		t.Errorf("extensión de objeto incorrecta: %s, esperaba sufijo '.png'", resp.ObjectKey)
	}

	if resp.UploadURL == "" {
		t.Error("se esperaba una URL prefirmada de subida no vacía")
	}

	if resp.ExpiresIn != 900 {
		t.Errorf("se esperaba tiempo de expiración de 900s, se obtuvo: %d", resp.ExpiresIn)
	}
}

func TestCreatePresignedUpload_Exitoso_Banner(t *testing.T) {
	repo := &mockStorageRepository{}
	srv := NewMediaService(repo)

	req := &models.PresignedUploadRequest{
		TipoRecurso: "banner",
		TipoMIME:    "image/jpeg",
		Nombre:      "banner.jpg",
		TamanoBytes: 1024 * 1024 * 2, // 2 MB
	}

	resp, err := srv.CreatePresignedUpload(context.Background(), "usr-456", req)
	if err != nil {
		t.Fatalf("se esperaba éxito pero ocurrió error: %v", err)
	}

	if !strings.HasPrefix(resp.ObjectKey, "banners/usr-456/") {
		t.Errorf("clave de objeto incorrecta: %s, esperaba prefijo 'banners/usr-456/'", resp.ObjectKey)
	}

	if !strings.HasSuffix(resp.ObjectKey, ".jpg") {
		t.Errorf("extensión de objeto incorrecta: %s, esperaba sufijo '.jpg'", resp.ObjectKey)
	}
}

func TestCreatePresignedUpload_Exitoso_AdjuntoPublicacion(t *testing.T) {
	repo := &mockStorageRepository{}
	srv := NewMediaService(repo)

	resp, err := srv.CreatePresignedUpload(context.Background(), "usr-789", &models.PresignedUploadRequest{
		ResourceType: models.ResourceTypePostAttachment,
		ContentType:  "image/jpeg",
		FileName:     "adjunto.jpg",
		FileSize:     1024,
	})
	if err != nil {
		t.Fatalf("se esperaba éxito pero ocurrió error: %v", err)
	}
	if !strings.HasPrefix(resp.ObjectKey, "posts/usr-789/") || !strings.HasSuffix(resp.ObjectKey, ".jpg") {
		t.Errorf("clave de adjunto inesperada: %s", resp.ObjectKey)
	}
}

func TestCreatePresignedUpload_RechazoFormatoInvalido(t *testing.T) {
	repo := &mockStorageRepository{}
	srv := NewMediaService(repo)

	casos := []struct {
		nombre       string
		resourceType string
		contentType  string
	}{
		{"GIF no permitido", "profile_photo", "image/gif"},
		{"PDF no permitido", "profile_photo", "application/pdf"},
		{"SVG no permitido", "banner", "image/svg+xml"},
		{"Video en lugar de imagen", "profile_photo", "video/mp4"},
		{"Texto plano", "banner", "text/plain"},
		{"Audio no permitido en perfil", "profile_photo", "audio/mpeg"},
	}

	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			req := &models.PresignedUploadRequest{
				ResourceType: c.resourceType,
				ContentType:  c.contentType,
				FileSize:     1024 * 100,
			}

			_, err := srv.CreatePresignedUpload(context.Background(), "usr-1", req)
			if err == nil {
				t.Fatalf("se esperaba error de validación para formato %s", c.contentType)
			}

			var valErr *ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("se esperaba ValidationError, se obtuvo: %T", err)
			}

			if valErr.Issue != "invalid_format" {
				t.Errorf("se esperaba issue 'invalid_format', se obtuvo: '%s'", valErr.Issue)
			}
		})
	}
}

func TestCreatePresignedUpload_RechazoTamanoExcedido(t *testing.T) {
	repo := &mockStorageRepository{}
	srv := NewMediaService(repo)

	t.Run("Imagen superior a 5MB rechazada", func(t *testing.T) {
		req := &models.PresignedUploadRequest{
			ResourceType: "profile_photo",
			ContentType:  "image/png",
			FileSize:     (5 * 1024 * 1024) + 1, // 5MB + 1 byte
		}

		_, err := srv.CreatePresignedUpload(context.Background(), "usr-1", req)
		if err == nil {
			t.Fatal("se esperaba error por superar 5MB")
		}

		var valErr *ValidationError
		if !errors.As(err, &valErr) || valErr.Issue != "size_exceeded" {
			t.Fatalf("se esperaba error size_exceeded, se obtuvo: %v", err)
		}
	})

	t.Run("Tamaño 0 bytes rechazado", func(t *testing.T) {
		req := &models.PresignedUploadRequest{
			ResourceType: "profile_photo",
			ContentType:  "image/jpeg",
			FileSize:     0,
		}

		_, err := srv.CreatePresignedUpload(context.Background(), "usr-1", req)
		if err == nil {
			t.Fatal("se esperaba error por tamaño 0")
		}
	})
}

func TestCreatePresignedUpload_RechazoSinAutenticacion(t *testing.T) {
	repo := &mockStorageRepository{}
	srv := NewMediaService(repo)

	req := &models.PresignedUploadRequest{
		ResourceType: "profile_photo",
		ContentType:  "image/png",
		FileSize:     1024,
	}

	_, err := srv.CreatePresignedUpload(context.Background(), "", req)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("se esperaba ErrUnauthorized, se obtuvo: %v", err)
	}
}

func TestVerifyMedia(t *testing.T) {
	t.Run("Objeto existente verificado exitosamente", func(t *testing.T) {
		repo := &mockStorageRepository{
			objectExistsFunc: func(ctx context.Context, objectKey string) (bool, int64, string, error) {
				return true, 2048, "image/jpeg", nil
			},
		}

		srv := NewMediaService(repo)

		resp, err := srv.VerifyMedia(context.Background(), "profiles/usr-1/abc.jpg")
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		if !resp.Exists || resp.SizeBytes != 2048 {
			t.Errorf("datos de verificación inesperados: %+v", resp)
		}
	})

	t.Run("Objeto no existente devuelve ErrObjectNotFound", func(t *testing.T) {
		repo := &mockStorageRepository{
			objectExistsFunc: func(ctx context.Context, objectKey string) (bool, int64, string, error) {
				return false, 0, "", nil
			},
		}
		srv := NewMediaService(repo)

		_, err := srv.VerifyMedia(context.Background(), "profiles/usr-1/inexistente.jpg")
		if !errors.Is(err, ErrObjectNotFound) {
			t.Fatalf("se esperaba ErrObjectNotFound, se obtuvo: %v", err)
		}
	})

	t.Run("Fallo de almacenamiento devuelve ErrStorageUnreachable", func(t *testing.T) {
		repo := &mockStorageRepository{
			objectExistsFunc: func(ctx context.Context, objectKey string) (bool, int64, string, error) {
				return false, 0, "", errors.New("connection refused to minio:9000")
			},
		}
		srv := NewMediaService(repo)

		_, err := srv.VerifyMedia(context.Background(), "profiles/usr-1/abc.jpg")
		if !errors.Is(err, ErrStorageUnreachable) {
			t.Fatalf("se esperaba ErrStorageUnreachable, se obtuvo: %v", err)
		}
	})
}

func TestVerifyMediaRejectsInvalidDetectedSizeAndMIME(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int64
		mime string
	}{
		{name: "oversized", size: models.MaxImageSizeBytes + 1, mime: "image/png"},
		{name: "invalid bytes", size: 100, mime: ""},
		{name: "unsupported format", size: 100, mime: "application/pdf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mockStorageRepository{objectExistsFunc: func(context.Context, string) (bool, int64, string, error) {
				return true, tc.size, tc.mime, nil
			}}
			_, err := NewMediaService(repo).VerifyMedia(context.Background(), "posts/usr-1/photo.png")
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("se esperaba rechazo de validación; error: %v", err)
			}
		})
	}
}

func TestCreatePresignedDownload(t *testing.T) {
	t.Run("Genera enlace para objeto existente", func(t *testing.T) {
		repo := &mockStorageRepository{}
		authorizer := &mockMediaAccessAuthorizer{profileAllowed: true}
		srv := NewMediaService(repo, authorizer)
		resp, err := srv.CreatePresignedDownload(context.Background(), "usr-1", "profiles/usr-1/avatar.png", "Bearer valid")
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		if resp.ObjectKey != "profiles/usr-1/avatar.png" || resp.DownloadURL == "" || resp.ExpiresIn != 900 {
			t.Fatalf("respuesta de descarga inesperada: %+v", resp)
		}
	})

	t.Run("Rechaza claves fuera de los prefijos multimedia", func(t *testing.T) {
		srv := NewMediaService(&mockStorageRepository{}, &mockMediaAccessAuthorizer{})
		for _, key := range []string{
			"private/secrets.txt",
			"profiles/usr-1/../private.txt",
			`profiles\usr-1\avatar.png`,
			"profiles/usr-1/",
		} {
			_, err := srv.CreatePresignedDownload(context.Background(), "usr-1", key, "Bearer valid")
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) || validationErr.Issue != "invalid_path" {
				t.Errorf("clave %q: se esperaba invalid_path, se obtuvo: %v", key, err)
			}
		}
	})

	t.Run("No genera enlace para objeto inexistente", func(t *testing.T) {
		repo := &mockStorageRepository{
			objectExistsFunc: func(context.Context, string) (bool, int64, string, error) {
				return false, 0, "", nil
			},
		}
		srv := NewMediaService(repo, &mockMediaAccessAuthorizer{postAllowed: true})
		_, err := srv.CreatePresignedDownload(context.Background(), "usr-1", "posts/usr-1/missing.png", "Bearer valid")
		if !errors.Is(err, ErrObjectNotFound) {
			t.Fatalf("se esperaba ErrObjectNotFound, se obtuvo: %v", err)
		}
	})

	t.Run("Rechaza archivo ajeno antes de consultar MinIO", func(t *testing.T) {
		existenceChecks := 0
		repo := &mockStorageRepository{
			objectExistsFunc: func(context.Context, string) (bool, int64, string, error) {
				existenceChecks++
				return true, 1, "image/png", nil
			},
		}
		authorizer := &mockMediaAccessAuthorizer{}
		srv := NewMediaService(repo, authorizer)
		_, err := srv.CreatePresignedDownload(context.Background(), "usr-2", "profiles/usr-1/avatar.png", "Bearer valid")
		if !errors.Is(err, ErrAccessDenied) {
			t.Fatalf("se esperaba ErrAccessDenied, se obtuvo: %v", err)
		}
		if existenceChecks != 0 {
			t.Fatal("no se debía consultar MinIO para un objeto no autorizado")
		}
	})

	t.Run("Verifica permisos de publicaciones y falla cerrado si el servicio no responde", func(t *testing.T) {
		authorizer := &mockMediaAccessAuthorizer{err: errors.New("post-service unavailable")}
		srv := NewMediaService(&mockStorageRepository{}, authorizer)
		_, err := srv.CreatePresignedDownload(context.Background(), "usr-2", "posts/usr-1/post.png", "Bearer valid")
		if !errors.Is(err, ErrAuthorizationUnavailable) {
			t.Fatalf("se esperaba ErrAuthorizationUnavailable, se obtuvo: %v", err)
		}
		if authorizer.postCalls != 1 || authorizer.profileCalls != 0 {
			t.Fatalf("se consultó el autorizador incorrecto: %+v", authorizer)
		}
	})
}

func TestResolveProfileImageURLs(t *testing.T) {
	t.Run("Solo firma fotos de perfil existentes y válidas", func(t *testing.T) {
		validKey := "profiles/usr-1/abc.png"
		missingKey := "profiles/usr-1/missing.jpg"
		signed := 0
		repo := &mockStorageRepository{
			objectExistsFunc: func(ctx context.Context, objectKey string) (bool, int64, string, error) {
				if objectKey == missingKey {
					return false, 0, "", nil
				}
				return true, 1024, "image/png", nil
			},
			presignedDownloadURLFunc: func(ctx context.Context, objectKey string, expires time.Duration) (string, error) {
				signed++
				if expires <= 0 {
					t.Fatalf("la URL firmada debe tener expiración positiva")
				}
				return "https://media.test/" + objectKey + "?signature=test", nil
			},
		}
		srv := NewMediaService(repo)

		urls, err := srv.ResolveProfileImageURLs(context.Background(), []string{
			validKey,
			validKey,
			missingKey,
			"banners/usr-1/banner.png",
			"posts/post-1/media.png",
			"profiles/usr-1/../secreto.png",
			"",
		})
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		if len(urls) != 1 || !strings.Contains(urls[validKey], "signature=test") {
			t.Fatalf("se esperaba solo la URL de %q, se obtuvo: %#v", validKey, urls)
		}
		if signed != 1 {
			t.Fatalf("se esperaba una sola firma, se hicieron %d", signed)
		}
	})

	t.Run("Rechaza lotes mayores al máximo", func(t *testing.T) {
		keys := make([]string, models.MaxProfileImageURLBatch+1)
		for i := range keys {
			keys[i] = "profiles/usr-1/media.png"
		}
		_, err := NewMediaService(&mockStorageRepository{}).ResolveProfileImageURLs(context.Background(), keys)
		var valErr *ValidationError
		if !errors.As(err, &valErr) || valErr.Issue != "too_many" {
			t.Fatalf("se esperaba ValidationError too_many, se obtuvo: %v", err)
		}
	})

	t.Run("Fallo de almacenamiento propaga error", func(t *testing.T) {
		repo := &mockStorageRepository{
			objectExistsFunc: func(ctx context.Context, objectKey string) (bool, int64, string, error) {
				return false, 0, "", errors.New("storage down")
			},
		}
		_, err := NewMediaService(repo).ResolveProfileImageURLs(context.Background(), []string{"profiles/usr-1/abc.png"})
		if !errors.Is(err, ErrStorageUnreachable) {
			t.Fatalf("se esperaba ErrStorageUnreachable, se obtuvo: %v", err)
		}
	})
}
