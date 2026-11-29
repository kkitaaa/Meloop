package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime/multipart"
	"path/filepath"

	"github.com/minio/minio-go/v7"
)

const (
	bucketName   = "meloop-media"
	maxImageSize = 5 << 20  // 5 MB
	maxAudioSize = 15 << 20 // 15 MB
)

// UploadMediaWithKey valida el archivo y devuelve su URL y la clave para compensar fallos de persistencia.
func UploadMediaWithKey(ctx context.Context, minioClient *minio.Client, file *multipart.FileHeader) (string, string, error) {
	if minioClient == nil {
		return "", "", errors.New("MinIO no está disponible")
	}
	// 1. Validar el formato y tamaño
	contentType := file.Header.Get("Content-Type")

	switch contentType {
	case "image/jpeg", "image/png":
		if file.Size > maxImageSize {
			return "", "", errors.New("la imagen supera el tamaño máximo de 5MB")
		}
	case "audio/mpeg", "audio/wav":
		if file.Size > maxAudioSize {
			return "", "", errors.New("el audio supera el tamaño máximo de 15MB")
		}
	default:
		return "", "", fmt.Errorf("formato no soportado: %s", contentType)
	}

	// 2. Abrir el archivo
	src, err := file.Open()
	if err != nil {
		return "", "", err
	}
	defer src.Close()

	// 3. Subir el archivo al servidor multimedia[cite: 9].
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		return "", "", err
	}
	objectName := hex.EncodeToString(keyBytes) + filepath.Ext(file.Filename)
	_, err = minioClient.PutObject(ctx, bucketName, objectName, src, file.Size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", "", fmt.Errorf("error subiendo archivo a MinIO: %w", err)
	}

	// 4. Retornar las URLs públicas generadas para luego guardarlas en la base de datos[cite: 9].
	endpoint := minioClient.EndpointURL().Host
	publicURL := fmt.Sprintf("http://%s/%s/%s", endpoint, bucketName, objectName)

	return publicURL, objectName, nil
}

func DeleteUploadedMedia(ctx context.Context, minioClient *minio.Client, objectName string) error {
	if minioClient == nil || objectName == "" {
		return nil
	}
	return minioClient.RemoveObject(ctx, bucketName, objectName, minio.RemoveObjectOptions{})
}
