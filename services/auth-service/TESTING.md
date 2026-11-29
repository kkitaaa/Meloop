# Pruebas funcionales en Kubernetes

Con el port-forward del API Gateway activo:

```powershell
kubectl port-forward -n student-acofre service/meloop-api-gateway-service 8080:8080
```

En otra ventana de Windows PowerShell 5.1, desde la raíz del repositorio:

```powershell
.\services\auth-service\test-auth-service.ps1
```

Para usar otra URL base:

```powershell
.\services\auth-service\test-auth-service.ps1 -BaseUrl "http://localhost:8080"
```

El script crea un usuario con nombre y correo únicos. No imprime contraseñas,
tokens ni cuerpos de respuesta. Informa pruebas aprobadas, fallidas y omitidas.
La recuperación de una cuenta registrada y el restablecimiento exitoso se
omiten porque requieren correo y un token que no puede obtenerse por una
interfaz de prueba segura. Cada ejecución deja la cuenta de prueba creada,
porque Auth Service no expone un endpoint para eliminarla; ejecútalo solo en un
entorno de pruebas autorizado.

## Límite de intentos fallidos de login

El limitador usa Redis (sin fallback en memoria):

- `auth:fail:acct:{sha256(correo)}` y `auth:fail:ip:{ip}` son ventanas deslizantes ZSET de 15 min.
- El fallo que alcanza el umbral crea inmediatamente el bloqueo de 15 min
  (`auth:fail:...:block`) y se registra en logs, pero sigue respondiendo 401:
  el 5º fallo por cuenta y el 20º por IP activan el bloqueo; el 6º y el 21º
  respectivamente responden 429 con `Retry-After` en segundos.
- Los bloqueos se comprueban antes de validar credenciales y de nuevo antes de
  autorizar la sesión: una contraseña correcta durante el bloqueo responde 429
  y no se entrega sesión. Los intentos durante el bloqueo no renuevan su TTL.
- Un login exitoso finaliza con `FinalizeLogin`, que comprueba atómicamente los
  bloqueos de cuenta e IP y borra solo la ventana de cuenta cuando ambos están
  inactivos. Nunca elimina un bloqueo activo ni la ventana por IP. Si algún
  bloqueo aparece entre la revisión final y la finalización, se elimina la
  sesión creada para no dejar sesiones residuales.
- Si Redis no responde, `/auth/login` responde 503 con `SERVICE_UNAVAILABLE`.
- Cada bloqueo nuevo se registra con `slog` como `login_block_created`, con
  `block_type` y duración; nunca se registran correos, contraseñas ni tokens.

Variables (valores por defecto entre paréntesis):
`AUTH_LOGIN_MAX_ACCOUNT_FAILURES` (5), `AUTH_LOGIN_MAX_IP_FAILURES` (20),
`AUTH_LOGIN_WINDOW_MINUTES` (15), `AUTH_LOGIN_BLOCK_MINUTES` (15),
`TRUSTED_PROXIES` (solo loopback, en el Gateway) e `INTERNAL_GATEWAY_TOKEN`
(secreto compartido obligatorio, de al menos 32 bytes aleatorios). No hay valor
por defecto ni excepción según `GIN_MODE`: ambos servicios terminan el arranque
si el secreto falta, es corto o es un marcador conocido. Docker Compose toma el
valor de `.env`, que no se versiona.
Se aceptan minutos fraccionarios para acelerar pruebas. El Gateway solo acepta
`X-Forwarded-For` de las CIDR en `TRUSTED_PROXIES` (por defecto solo loopback) y
fija `X-Client-IP` firmado con `INTERNAL_GATEWAY_TOKEN` (HMAC-SHA256). Auth Service
ignora la cabecera si la firma no es válida o si el secreto configurado no es
seguro, por lo que un cliente directo no puede suplantar la IP. En Docker Compose
el puerto `8083` sigue publicado para pruebas y otros componentes; la firma lo
protege.

En Kubernetes no hay evidencia local de la CIDR de los pods del Ingress ni del
Deployment del Gateway del entorno universitario. Antes de desplegar hay que
verificar `kubectl get pods -n <ns> -l app.kubernetes.io/component=ingress-controller -o wide`,
obtener su CIDR y configurar `TRUSTED_PROXIES` en el Deployment real del Gateway;
si no se hace, el límite por IP usará la IP del Ingress para todos los clientes.

### Pruebas automatizadas

Deben ejecutarse desde `services/auth-service`. Las pruebas de integración
requieren un Redis real y una base de datos dedicada porque limpian esa DB:

```powershell
$env:REDIS_TEST_URL = 'redis://:TU_PASSWORD@localhost:6379/15'
go test ./... -count=1 -v
```

Sin `REDIS_TEST_URL`, las pruebas de integración fallan explícitamente en lugar
de omitirse. Las pruebas unitarias y las del controlador no necesitan Redis.

### Validación manual rápida (Gateway en :8080)

```powershell
$base = 'http://localhost:8080'
$body = @{ email = 'no-existe@meloop.test'; password = 'WrongPassword123!' } | ConvertTo-Json
1..6 | ForEach-Object {
  try {
    $r = Invoke-WebRequest -Method Post -Uri "$base/auth/login" -Body $body -ContentType 'application/json'
    "intento $_ : $($r.StatusCode)"
  } catch {
    $resp = $_.Exception.Response
    "intento $_ : $([int]$resp.StatusCode) Retry-After=$($resp.Headers['Retry-After'])"
  }
}
```

Se esperan 401 en los cinco primeros intentos y 429 con `Retry-After` en el sexto.
Para verificar las claves en Redis:

```powershell
docker exec redis_server redis-cli -a $env:REDIS_PASSWORD --no-auth-warning --scan --pattern 'auth:fail:*'
```
