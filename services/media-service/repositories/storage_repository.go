package repositories

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// StorageRepository define las operaciones sobre el almacenamiento de objetos MinIO/S3
type StorageRepository interface {
	GeneratePresignedUploadURL(ctx context.Context, objectKey string, contentType string, expires time.Duration) (string, error)
	GeneratePresignedDownloadURL(ctx context.Context, objectKey string, expires time.Duration) (string, error)
	ObjectExists(ctx context.Context, objectKey string) (bool, int64, string, error)
	DeleteObject(ctx context.Context, objectKey string) error
}

type minioStorageRepository struct {
	client        *minio.Client
	signingClient *minio.Client
	bucketName    string
}

// NewMinIOStorageRepository crea una nueva instancia de StorageRepository conectada a MinIO/S3
func NewMinIOStorageRepository(endpoint, accessKey, secretKey, bucketName string, useSSL bool, region, publicEndpoint string) (StorageRepository, error) {
	minioClient, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
		Region: region,
	})
	if err != nil {
		return nil, fmt.Errorf("error al inicializar cliente MinIO: %w", err)
	}

	signingClient := minioClient
	if publicEndpoint != "" {
		publicHost := publicEndpoint
		publicSSL := useSSL
		u, err := url.Parse(publicEndpoint)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
			(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("MINIO_PUBLIC_ENDPOINT debe ser una URL HTTP(S) absoluta")
		}
		publicHost = u.Host
		publicSSL = u.Scheme == "https"
		sClient, err := minio.New(publicHost, &minio.Options{
			Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
			Secure: publicSSL,
			Region: region,
		})
		if err != nil {
			return nil, fmt.Errorf("error al inicializar cliente de firma pública MinIO: %w", err)
		}
		signingClient = sClient
	}

	return &minioStorageRepository{
		client:        minioClient,
		signingClient: signingClient,
		bucketName:    bucketName,
	}, nil
}

// NewMinIOStorageRepositoryWithClient permite inyectar un cliente MinIO existente (útil para pruebas)
func NewMinIOStorageRepositoryWithClient(client *minio.Client, bucketName, _ string) StorageRepository {
	return &minioStorageRepository{
		client:        client,
		signingClient: client,
		bucketName:    bucketName,
	}
}

func (r *minioStorageRepository) presigningClient() (*minio.Client, error) {
	if r.signingClient != nil {
		return r.signingClient, nil
	}
	if r.client != nil {
		return r.client, nil
	}
	return nil, errors.New("cliente de almacenamiento no inicializado")
}

// GeneratePresignedUploadURL genera una URL prefirmada PUT para subida directa
func (r *minioStorageRepository) GeneratePresignedUploadURL(ctx context.Context, objectKey string, contentType string, expires time.Duration) (string, error) {
	clientToUse, err := r.presigningClient()
	if err != nil {
		return "", err
	}

	headers := http.Header{}
	headers.Set("Content-Type", contentType)
	u, err := clientToUse.PresignHeader(ctx, http.MethodPut, r.bucketName, objectKey, expires, nil, headers)
	if err != nil {
		return "", fmt.Errorf("error al generar URL prefirmada de subida: %w", err)
	}

	return u.String(), nil
}

// GeneratePresignedDownloadURL genera una URL prefirmada GET para descarga controlada
func (r *minioStorageRepository) GeneratePresignedDownloadURL(ctx context.Context, objectKey string, expires time.Duration) (string, error) {
	clientToUse, err := r.presigningClient()
	if err != nil {
		return "", err
	}

	u, err := clientToUse.PresignedGetObject(ctx, r.bucketName, objectKey, expires, nil)
	if err != nil {
		return "", fmt.Errorf("error al generar URL prefirmada de descarga: %w", err)
	}

	return u.String(), nil
}

// ObjectExists verifica la presencia física del objeto en MinIO/S3
func (r *minioStorageRepository) ObjectExists(ctx context.Context, objectKey string) (bool, int64, string, error) {
	if r.client == nil {
		return false, 0, "", errors.New("cliente de almacenamiento no inicializado")
	}

	info, err := r.client.StatObject(ctx, r.bucketName, objectKey, minio.StatObjectOptions{})
	if err != nil {
		errResp := minio.ToErrorResponse(err)
		if errResp.Code == "NoSuchKey" || errResp.Code == "ResourceNotFound" || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return false, 0, "", nil
		}
		return false, 0, "", fmt.Errorf("error al consultar objeto en MinIO/S3: %w", err)
	}

	// Content-Type in object metadata is supplied by the uploader. Inspect image
	// bytes instead so a forged metadata header cannot pass verification.
	object, err := r.client.GetObject(ctx, r.bucketName, objectKey, minio.GetObjectOptions{})
	if err != nil {
		return false, 0, "", fmt.Errorf("error al leer objeto de MinIO/S3: %w", err)
	}
	defer object.Close()
	_, format, decodeErr := image.DecodeConfig(object)
	if decodeErr != nil {
		return true, info.Size, "", nil
	}
	contentType := ""
	switch format {
	case "jpeg":
		contentType = "image/jpeg"
	case "png":
		contentType = "image/png"
	}
	declaredContentType := strings.ToLower(strings.TrimSpace(info.ContentType))
	if declaredContentType == "image/jpg" {
		declaredContentType = "image/jpeg"
	}
	if contentType != declaredContentType {
		return true, info.Size, "", nil
	}
	return true, info.Size, contentType, nil
}

// DeleteObject elimina un objeto del bucket
func (r *minioStorageRepository) DeleteObject(ctx context.Context, objectKey string) error {
	if r.client == nil {
		return errors.New("cliente de almacenamiento no inicializado")
	}

	return r.client.RemoveObject(ctx, r.bucketName, objectKey, minio.RemoveObjectOptions{})
}
