package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type HTTPMediaAccessAuthorizer struct {
	userServiceURL string
	postServiceURL string
	httpClient     *http.Client
}

func NewHTTPMediaAccessAuthorizer(userServiceURL, postServiceURL string) MediaAccessAuthorizer {
	return &HTTPMediaAccessAuthorizer{
		userServiceURL: strings.TrimRight(userServiceURL, "/"),
		postServiceURL: strings.TrimRight(postServiceURL, "/"),
		httpClient:     &http.Client{Timeout: 5 * time.Second},
	}
}

func (a *HTTPMediaAccessAuthorizer) CanAccessProfileMedia(
	ctx context.Context,
	_, ownerID, resourceType, objectKey, authorization string,
) (bool, error) {
	endpoint := a.userServiceURL + "/v1/users/" + url.PathEscape(ownerID) + "/profile"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, fmt.Errorf("crear solicitud de autorización de perfil: %w", err)
	}
	req.Header.Set("Authorization", authorization)

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("consultar permisos de perfil: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("user-service respondió HTTP %d", resp.StatusCode)
	}

	var result struct {
		Success bool `json:"success"`
		Data    struct {
			FotoPerfil string `json:"foto_perfil"`
			Banner     string `json:"banner"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return false, fmt.Errorf("decodificar permisos de perfil: %w", err)
	}
	if !result.Success {
		return false, fmt.Errorf("user-service devolvió una respuesta inválida")
	}

	switch resourceType {
	case "profile_photo":
		return result.Data.FotoPerfil == objectKey, nil
	case "banners":
		return result.Data.Banner == objectKey, nil
	default:
		return false, nil
	}
}

func (a *HTTPMediaAccessAuthorizer) CanAccessPostMedia(
	ctx context.Context,
	_, objectKey, authorization string,
) (bool, error) {
	endpoint, err := url.Parse(a.postServiceURL + "/internal/media/access")
	if err != nil {
		return false, fmt.Errorf("crear endpoint de autorización de publicación: %w", err)
	}
	query := endpoint.Query()
	query.Set("key", objectKey)
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return false, fmt.Errorf("crear solicitud de autorización de publicación: %w", err)
	}
	req.Header.Set("Authorization", authorization)

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("consultar permisos de publicación: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("post-service respondió HTTP %d", resp.StatusCode)
	}

	var result struct {
		Allowed bool `json:"allowed"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return false, fmt.Errorf("decodificar permisos de publicación: %w", err)
	}
	return result.Allowed, nil
}
