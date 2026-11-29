package services

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	dialer := &net.Dialer{}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ip := net.ParseIP(host)
		if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			return nil, fmt.Errorf("external HTTP requests are disabled in music service tests")
		}
		return dialer.DialContext(ctx, network, address)
	}
	http.DefaultTransport = transport
	result := m.Run()
	transport.CloseIdleConnections()
	os.Exit(result)
}

func TestSpotifyTestsRejectExternalHTTP(t *testing.T) {
	_, err := http.Get("http://example.invalid")
	if err == nil || !strings.Contains(err.Error(), "external HTTP requests are disabled") {
		t.Fatalf("external HTTP should be blocked, got %v", err)
	}
}
