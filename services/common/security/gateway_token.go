// Package security agrupa validaciones de seguridad compartidas entre servicios.
package security

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	// InternalGatewayTokenEnv es la variable compartida por el API Gateway y
	// Auth Service para firmar la IP original del cliente.
	InternalGatewayTokenEnv = "INTERNAL_GATEWAY_TOKEN"

	// MinInternalGatewayTokenBytes es la longitud mínima aceptada para el
	// secreto compartido.
	MinInternalGatewayTokenBytes = 32
)

// ErrInvalidInternalGatewayToken indica que el secreto compartido no es
// configurable de forma segura. El error nunca incluye el valor del secreto.
var ErrInvalidInternalGatewayToken = errors.New("INTERNAL_GATEWAY_TOKEN_INVALID")

var rejectedInternalGatewayTokens = map[string]struct{}{
	"changeme":                      {},
	"change-me":                     {},
	"change_me":                     {},
	"example":                       {},
	"placeholder":                   {},
	"secret":                        {},
	"dev":                           {},
	"test":                          {},
	"test-gateway-token":            {},
	"meloop-dev-gateway-token":      {},
	"replace_me_with_random_token":  {},
	"replace-me-with-random-token":  {},
	"reemplaza_con_token_aleatorio": {},
}

var rejectedInternalGatewayTokenPatterns = []string{
	"replace_me",
	"replace-me",
	"reemplaza",
	"changeme",
	"change-me",
	"change_me",
	"placeholder",
	"example_token",
	"token_de_ejemplo",
}

// ValidateInternalGatewayToken comprueba que el secreto compartido esté
// presente, no sea un marcador conocido y tenga al menos 32 bytes. Devuelve el
// valor validado para que todos los llamadores usen exactamente la misma
// cadena al calcular o verificar HMAC.
func ValidateInternalGatewayToken(value string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("%w: no está configurado", ErrInvalidInternalGatewayToken)
	}
	if value != strings.TrimSpace(value) {
		return "", fmt.Errorf("%w: no debe tener espacios al inicio ni al final", ErrInvalidInternalGatewayToken)
	}
	if len(value) < MinInternalGatewayTokenBytes {
		return "", fmt.Errorf("%w: debe tener al menos %d bytes", ErrInvalidInternalGatewayToken, MinInternalGatewayTokenBytes)
	}

	normalized := strings.ToLower(value)
	if _, rejected := rejectedInternalGatewayTokens[normalized]; rejected {
		return "", fmt.Errorf("%w: el valor es un secreto conocido o de ejemplo", ErrInvalidInternalGatewayToken)
	}
	for _, pattern := range rejectedInternalGatewayTokenPatterns {
		if strings.Contains(normalized, pattern) {
			return "", fmt.Errorf("%w: el valor parece un marcador de ejemplo", ErrInvalidInternalGatewayToken)
		}
	}
	if strings.HasPrefix(normalized, "<") || strings.HasSuffix(normalized, ">") {
		return "", fmt.Errorf("%w: el valor parece un marcador de ejemplo", ErrInvalidInternalGatewayToken)
	}
	if isSingleRepeatedByte(value) {
		return "", fmt.Errorf("%w: el valor es demasiado predecible", ErrInvalidInternalGatewayToken)
	}
	return value, nil
}

// LoadInternalGatewayToken lee y valida el secreto compartido del entorno.
func LoadInternalGatewayToken() (string, error) {
	return ValidateInternalGatewayToken(os.Getenv(InternalGatewayTokenEnv))
}

func isSingleRepeatedByte(value string) bool {
	if len(value) < 2 {
		return false
	}
	first := value[0]
	for i := 1; i < len(value); i++ {
		if value[i] != first {
			return false
		}
	}
	return true
}
