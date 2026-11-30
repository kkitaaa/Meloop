package security

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateInternalGatewayToken(t *testing.T) {
	const validToken = "meloop-9f3c1a7b2e4d6085c1f2a3b4d5e6f7081920a3b4c5d6e7f8091a2b3c4d5e6f70"

	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "valid random token", value: validToken},
		{name: "valid 32 byte token", value: strings.Repeat("a", 31) + "b"},
		{name: "empty", value: "", wantErr: true},
		{name: "whitespace", value: "   ", wantErr: true},
		{name: "leading space", value: " " + validToken, wantErr: true},
		{name: "trailing space", value: validToken + " ", wantErr: true},
		{name: "too short", value: "short-token", wantErr: true},
		{name: "legacy compose default", value: "meloop-dev-gateway-token", wantErr: true},
		{name: "kubernetes placeholder", value: "REPLACE_ME_WITH_RANDOM_TOKEN", wantErr: true},
		{name: "test token", value: "test-gateway-token", wantErr: true},
		{name: "change me", value: "CHANGE_ME_PLEASE_012345678901234567", wantErr: true},
		{name: "angle placeholder", value: "<random-token-with-more-than-32-bytes>", wantErr: true},
		{name: "repeated byte", value: strings.Repeat("a", 32), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateInternalGatewayToken(tt.value)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidInternalGatewayToken) {
					t.Fatalf("error = %v, want ErrInvalidInternalGatewayToken", err)
				}
				if got != "" {
					t.Errorf("token devuelto = %q, want vacío", got)
				}
				if strings.Contains(err.Error(), tt.value) && tt.value != "" {
					t.Errorf("el error no debe incluir el valor del secreto")
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateInternalGatewayToken: %v", err)
			}
			if got != tt.value {
				t.Errorf("token = %q, want %q", got, tt.value)
			}
		})
	}
}

func TestLoadInternalGatewayToken(t *testing.T) {
	const validToken = "meloop-abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

	t.Setenv(InternalGatewayTokenEnv, validToken)
	got, err := LoadInternalGatewayToken()
	if err != nil {
		t.Fatalf("LoadInternalGatewayToken: %v", err)
	}
	if got != validToken {
		t.Errorf("token = %q, want %q", got, validToken)
	}

	t.Setenv(InternalGatewayTokenEnv, "meloop-dev-gateway-token")
	if _, err := LoadInternalGatewayToken(); !errors.Is(err, ErrInvalidInternalGatewayToken) {
		t.Fatalf("error = %v, want ErrInvalidInternalGatewayToken", err)
	}
}
