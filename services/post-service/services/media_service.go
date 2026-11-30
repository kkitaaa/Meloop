package services

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime/multipart"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

const (
	bucketName   = "meloop-media"
	maxImageSize = 5 << 20  // 5 MB
	maxAudioSize = 15 << 20 // 15 MB
)

// UploadMedia contiene la lógica para recibir, validar (tamaño/formato) y procesar imágenes y audios.
func UploadMedia(minioClient *minio.Client, ownerID string, file *multipart.FileHeader) (string, error) {
	if minioClient == nil {
		return "", errors.New("almacenamiento multimedia no disponible")
	}
	if strings.TrimSpace(ownerID) == "" {
		return "", errors.New("usuario no autenticado")
	}
	contentType := file.Header.Get("Content-Type")
	extension := ""

	switch contentType {
	case "image/jpeg", "image/png":
		if contentType == "image/jpeg" {
			extension = ".jpg"
		} else {
			extension = ".png"
		}
		if file.Size > maxImageSize {
			return "", errors.New("la imagen supera el tamaño máximo de 5MB")
		}
	case "audio/mpeg", "audio/wav":
		if contentType == "audio/mpeg" {
			extension = ".mp3"
		} else {
			extension = ".wav"
		}
		if file.Size > maxAudioSize {
			return "", errors.New("el audio supera el tamaño máximo de 15MB")
		}
	default:
		return "", fmt.Errorf("formato no soportado: %s", contentType)
	}

	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	ownerKey := base64.RawURLEncoding.EncodeToString([]byte(ownerID))
	objectName := fmt.Sprintf("posts/%s/%s%s", ownerKey, uuid.NewString(), extension)
	_, err = minioClient.PutObject(context.Background(), bucketName, objectName, src, file.Size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("error subiendo archivo a MinIO: %w", err)
	}

	endpoint := minioClient.EndpointURL().Host
	publicURL := fmt.Sprintf("http://%s/%s/%s", endpoint, bucketName, objectName)

	return publicURL, nil
}

// DeleteMedia elimina de MinIO el objeto asociado a una URL multimedia
func DeleteMedia(ctx context.Context, minioClient *minio.Client, ownerID string, mediaURL string) error {
	if strings.TrimSpace(mediaURL) == "" {
		return nil
	}
	if minioClient == nil {
		return errors.New("almacenamiento multimedia no disponible")
	}
	objectName, err := mediaObjectKey(ownerID, mediaURL, minioClient.EndpointURL().Host)
	if err != nil {
		return err
	}
	if err := minioClient.RemoveObject(ctx, bucketName, objectName, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("error eliminando objeto %s de MinIO: %w", objectName, err)
	}
	return nil
}

func ValidateMediaURL(minioClient *minio.Client, ownerID string, mediaURL string) error {
	if minioClient == nil {
		return errors.New("almacenamiento multimedia no disponible")
	}
	_, err := mediaObjectKey(ownerID, mediaURL, minioClient.EndpointURL().Host)
	return err
}

func mediaObjectKey(ownerID string, mediaURL string, endpointHost string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(mediaURL))
	if err != nil || parsed.Host == "" || parsed.Host != endpointHost {
		return "", errors.New("URL multimedia inválida o ajena al almacenamiento")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("esquema de URL multimedia inválido")
	}
	const bucketPrefix = "/" + bucketName + "/"
	if !strings.HasPrefix(parsed.EscapedPath(), bucketPrefix) {
		return "", errors.New("URL multimedia inválida o ajena al almacenamiento")
	}
	objectName, err := url.PathUnescape(strings.TrimPrefix(parsed.EscapedPath(), bucketPrefix))
	if err != nil {
		return "", errors.New("ruta multimedia inválida")
	}
	ownerPrefix := "posts/" + base64.RawURLEncoding.EncodeToString([]byte(ownerID)) + "/"
	if !strings.HasPrefix(objectName, ownerPrefix) || strings.Contains(objectName, "..") {
		return "", errors.New("el objeto multimedia no pertenece al usuario")
	}
	return objectName, nil
}
