package controllers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestProxyToServiceLoginIPAndRetryAfter verifica que el Gateway derive la IP
// del cliente solo desde proxies de confianza, sobrescriba X-Client-IP y
// propague el estado 429 con su encabezado Retry-After.
func TestProxyToServiceLoginIPAndRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const token = "test-gateway-token-0123456789abcdef"
	t.Setenv("INTERNAL_GATEWAY_TOKEN", token)

	var receivedClientIP, receivedForwardedFor, receivedSignature string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedClientIP = r.Header.Get("X-Client-IP")
		receivedForwardedFor = r.Header.Get("X-Forwarded-For")
		receivedSignature = r.Header.Get("X-Client-IP-Signature")
		w.Header().Set("Retry-After", "300")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer service.Close()

	const envVar = "API_GATEWAY_TEST_AUTH_LOGIN_URL"
	t.Setenv(envVar, service.URL)

	router := gin.New()
	if err := router.SetTrustedProxies([]string{"127.0.0.1"}); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	router.POST("/auth/login", ProxyToService(envVar, "", ""))

	// Petición desde un peer no confiable que intenta suplantar la IP mediante
	// X-Forwarded-For y X-Client-IP: debe prevalecer la IP del peer.
	request := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	request.RemoteAddr = "192.0.2.10:54321"
	request.Header.Set("X-Forwarded-For", "198.51.100.99")
	request.Header.Set("X-Client-IP", "198.51.100.99")
	request.Header.Set("X-Client-IP-Signature", "forged")
	response := newCloseNotifyingRecorder()
	router.ServeHTTP(response, request)

	if receivedClientIP != "192.0.2.10" {
		t.Errorf("X-Client-IP = %q, want %q", receivedClientIP, "192.0.2.10")
	}
	if want := SignClientIP(token, receivedClientIP); receivedSignature != want {
		t.Errorf("X-Client-IP-Signature = %q, want %q", receivedSignature, want)
	}
	if response.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want %d", response.Code, http.StatusTooManyRequests)
	}
	if got := response.Header().Get("Retry-After"); got != "300" {
		t.Errorf("Retry-After = %q, want %q", got, "300")
	}
	if receivedForwardedFor == "" {
		t.Error("X-Forwarded-For no fue propagado al servicio")
	}
}

func TestProxyToServiceLoginIPFromTrustedProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const token = "test-gateway-token-0123456789abcdef"
	t.Setenv("INTERNAL_GATEWAY_TOKEN", token)

	var receivedClientIP, receivedSignature string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedClientIP = r.Header.Get("X-Client-IP")
		receivedSignature = r.Header.Get("X-Client-IP-Signature")
		w.WriteHeader(http.StatusOK)
	}))
	defer service.Close()

	const envVar = "API_GATEWAY_TEST_AUTH_LOGIN_TRUSTED_URL"
	t.Setenv(envVar, service.URL)

	router := gin.New()
	if err := router.SetTrustedProxies([]string{"127.0.0.1", "10.0.0.0/8"}); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	router.POST("/auth/login", ProxyToService(envVar, "", ""))

	// Desde el Ingress/proxy de confianza, X-Forwarded-For identifica al cliente real.
	request := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	request.RemoteAddr = "127.0.0.1:54321"
	request.Header.Set("X-Forwarded-For", "198.51.100.77, 10.0.0.5")
	request.Header.Set("X-Client-IP", "203.0.113.66")
	request.Header.Set("X-Client-IP-Signature", "forged")
	response := newCloseNotifyingRecorder()
	router.ServeHTTP(response, request)

	if receivedClientIP != "198.51.100.77" {
		t.Errorf("X-Client-IP = %q, want %q", receivedClientIP, "198.51.100.77")
	}
	if want := SignClientIP(token, receivedClientIP); receivedSignature != want {
		t.Errorf("X-Client-IP-Signature = %q, want %q", receivedSignature, want)
	}
	if response.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", response.Code, http.StatusOK)
	}
}

func TestProxyToServiceLoginIPWithoutSharedSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("INTERNAL_GATEWAY_TOKEN", "")

	var receivedClientIP, receivedSignature string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedClientIP = r.Header.Get("X-Client-IP")
		receivedSignature = r.Header.Get("X-Client-IP-Signature")
		w.WriteHeader(http.StatusOK)
	}))
	defer service.Close()

	const envVar = "API_GATEWAY_TEST_AUTH_LOGIN_NO_TOKEN_URL"
	t.Setenv(envVar, service.URL)

	router := gin.New()
	if err := router.SetTrustedProxies([]string{"127.0.0.1"}); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	router.POST("/auth/login", ProxyToService(envVar, "", ""))

	request := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	request.RemoteAddr = "192.0.2.200:54321"
	request.Header.Set("X-Client-IP", "198.51.100.200")
	request.Header.Set("X-Client-IP-Signature", "forged")
	response := newCloseNotifyingRecorder()
	router.ServeHTTP(response, request)

	if receivedClientIP != "" || receivedSignature != "" {
		t.Errorf("cabeceras de IP filtradas sin secreto: X-Client-IP=%q firma=%q", receivedClientIP, receivedSignature)
	}
	if response.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", response.Code, http.StatusOK)
	}
}
