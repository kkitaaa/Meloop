# PostgreSQL, Redis y Auth en Kubernetes universitario

Estos manifiestos agregan únicamente PostgreSQL 16, Redis 7.2 y un Job para las seis migraciones. Usan el namespace `student-acofre`; no cambian el Gateway, el Ingress ni los manifiestos de Kubernetes local. No crean otros microservicios.

## Requisitos verificados en el repositorio

- Auth consulta y escribe `USUARIO` y `TOKEN_RECUPERACION`; la migración inicial crea ambas tablas y sus campos usados por Auth.
- Auth emplea `DATABASE_URL` para PostgreSQL y `REDIS_URL` para Redis. Redis almacena las sesiones que se usan para validar el token.
- Las seis migraciones ordenadas por nombre usan SQL compatible con PostgreSQL 16 estándar. Incluyen `JSONB`, bloques `DO`, índices y alteraciones de columnas; no requieren extensiones ni objetos Supabase.
- El Job ejecuta los seis archivos originales, ordenados por nombre, con `psql --set ON_ERROR_STOP=1`; ante el primer error, termina sin aplicar los archivos siguientes. No se modifican las migraciones.

## Credenciales

Desde la raíz del repositorio, después de confirmar el contexto y namespace correctos, ejecuta una sola vez:

```powershell
kubectl config current-context
kubectl get namespace student-acofre
& .\k8s\universidad\configure-secrets.ps1
```

El script genera valores aleatorios URL-safe y los guarda en estos Secrets, sin imprimirlos ni escribirlos en archivos:

- `meloop-postgres-credentials`: `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD`.
- `meloop-redis-credentials`: `REDIS_PASSWORD`.
- `meloop-auth-connection`: `DATABASE_URL`, `REDIS_URL`.

Si los tres ya existen, el script no cambia las credenciales. Si solo existe una parte, se detiene para evitar desincronizar passwords. No borres los Secrets ni vuelvas a generar credenciales con datos persistentes sin planificar una rotación.

## Desplegar las bases de datos

```powershell
kubectl apply -f .\k8s\universidad\postgres.yaml
kubectl apply -f .\k8s\universidad\redis.yaml
kubectl wait -n student-acofre --for=condition=Ready pod -l app.kubernetes.io/name=meloop-postgres --timeout=300s
kubectl wait -n student-acofre --for=condition=Ready pod -l app.kubernetes.io/name=meloop-redis --timeout=300s
kubectl get statefulsets,services,pods,pvc -n student-acofre
```

PostgreSQL y Redis usan un PVC cada uno, con `cinder-ceph`: 2 GiB para PostgreSQL y 1 GiB para Redis. Ambos Services son `ClusterIP`. Redis requiere contraseña y habilita AOF en su volumen.

Requests añadidos: PostgreSQL 100m CPU/256Mi, Redis 50m/64Mi. El Job de migraciones agrega temporalmente 25m/64Mi. Con los 50m/128Mi ya existentes, el máximo durante la migración es 225m CPU/512Mi, 5 Pods y 2 PVC por estos recursos; se mantiene bajo los límites indicados de 1 CPU, 1 GiB, 12 Pods y 3 PVC. El almacenamiento añadido suma 3 GiB de los 10 GiB disponibles. Verifica las cuotas efectivas antes de aplicar:

```powershell
kubectl get resourcequota -n student-acofre
kubectl describe resourcequota -n student-acofre
```

## Habilitar el filtrado de bloqueos del feed

El post-service del namespace `student-mcrisosto` llama al servicio `meloop-social` de `student-acofre`. Carga el mismo token aleatorio en ambos namespaces antes de aplicar los manifiestos:

```powershell
if (-not $env:SOCIAL_SERVICE_INTERNAL_TOKEN) { throw 'Carga SOCIAL_SERVICE_INTERNAL_TOKEN desde tu gestor de secretos.' }
foreach ($namespace in @('student-acofre', 'student-mcrisosto')) {
    kubectl create secret generic meloop-social-internal --namespace $namespace --from-literal=token="$env:SOCIAL_SERVICE_INTERNAL_TOKEN" --dry-run=client --output=yaml | kubectl apply -f -
}
Remove-Item Env:SOCIAL_SERVICE_INTERNAL_TOKEN
```

El Deployment del post-service apunta a `http://meloop-social.student-acofre.svc.cluster.local:8086` y ambos servicios leen el token del Secret `meloop-social-internal`.

## Ejecutar las seis migraciones

Desde la raíz del repositorio:

```powershell
& .\k8s\universidad\run-migrations.ps1
kubectl wait -n student-acofre --for=condition=complete job/meloop-auth-migrations --timeout=600s
kubectl logs -n student-acofre job/meloop-auth-migrations
```

El script valida que haya exactamente seis archivos `.sql`, crea/actualiza el ConfigMap a partir de los archivos originales en `supabase\migrations`, elimina una ejecución previa del Job y crea el Job. Los nombres se ordenan lexicográficamente, que corresponde al orden de las marcas de tiempo de las migraciones. Si `kubectl wait` falla, el Job se detiene en el primer error; examina `kubectl logs -n student-acofre job/meloop-auth-migrations` antes de reintentar.

## Conectar Auth Service

La siguiente operación cambia únicamente las variables de entorno del Deployment ya existente `meloop-auth`; no recrea ni cambia el Gateway o el Ingress:

```powershell
kubectl set env deployment/meloop-auth --namespace student-acofre --from=secret/meloop-auth-connection
kubectl rollout status deployment/meloop-auth --namespace student-acofre --timeout=180s
kubectl logs deployment/meloop-auth --namespace student-acofre --since=10m | Select-String 'database_connected|redis_connected|database_connection_failed|redis_connection_failed'
```

En los logs deben aparecer `database_connected` y `redis_connected`, no sus variantes `*_failed`.

## Comprobar conexiones directamente

```powershell
kubectl exec -n student-acofre statefulset/meloop-postgres -- sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT current_database(), version();"'
kubectl exec -n student-acofre statefulset/meloop-redis -- sh -c 'REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli -h 127.0.0.1 ping'
```

PostgreSQL debe devolver `meloop` y la versión 16; Redis, `PONG`.

## Probar registro, login y validación a través del Gateway

El Ingress existente usa el host `meloop-acofre.dev.censei.cl` y enruta `/` al Gateway. No es necesario cambiarlo. Los endpoints de Auth conservan sus rutas: `POST /auth/register`, `POST /auth/login` y `GET /auth/validate`.

```powershell
$gatewayUrl = 'http://meloop-acofre.dev.censei.cl'
$suffix = [Guid]::NewGuid().ToString('N').Substring(0, 10)
$username = "k8s$suffix"
$email = "$username@example.com"
$password = "Meloop-$suffix-A1"

$registerBody = @{
    username = $username
    email    = $email
    password = $password
} | ConvertTo-Json
$registered = Invoke-RestMethod -Uri "$gatewayUrl/auth/register" -Method Post -ContentType 'application/json' -Body $registerBody
if (-not $registered.success) { throw "Registro fallido: $($registered | ConvertTo-Json -Depth 5)" }

$loginBody = @{
    email    = $email
    password = $password
} | ConvertTo-Json
$loggedIn = Invoke-RestMethod -Uri "$gatewayUrl/auth/login" -Method Post -ContentType 'application/json' -Body $loginBody
if (-not $loggedIn.success -or -not $loggedIn.data.session_token) { throw "Login fallido: $($loggedIn | ConvertTo-Json -Depth 5)" }

$validated = Invoke-RestMethod -Uri "$gatewayUrl/auth/validate" -Method Get -Headers @{
    Authorization = "Bearer $($loggedIn.data.session_token)"
}
if (-not $validated.success -or $validated.data.email -ne $email) { throw "Validación fallida: $($validated | ConvertTo-Json -Depth 5)" }

Write-Output "Registro, inicio de sesión y validación por Gateway OK para $email"
```

El nombre y correo de prueba son únicos para cada ejecución. Si el host no resuelve desde tu equipo, configura el DNS/hosts del equipo para apuntar a la dirección del Ingress; no cambies el manifiesto del Ingress para esta prueba.

## Preparar User Service

`user-service.yaml` agrega una réplica y un Service `ClusterIP` llamado `meloop-user` para User Service. Reutiliza `DATABASE_URL` de `meloop-auth-connection` y valida sesiones con `http://meloop-auth-service:8083`; no crea PVC. Con la cuota reportada para `student-acofre`, sus requests/límites elevan los recursos agregados a 300m CPU/576Mi solicitados y 1.4 CPU/1408Mi limitados; el total proyectado es 5 Pods y 7 Services, con los 2 PVC y 3 GiB de almacenamiento actuales.

Desde la raíz del repositorio, construye y publica la imagen, y después aplica el manifiesto:

```powershell
docker build -f .\services\user-service\Dockerfile -t alancof/meloop-user:1.0 .
docker push alancof/meloop-user:1.0
kubectl apply -f .\k8s\universidad\user-service.yaml
kubectl rollout status deployment/meloop-user --namespace student-acofre --timeout=180s
kubectl get deployment,service,pods -n student-acofre -l app.kubernetes.io/name=meloop-user
```

El API Gateway debe tener su variable `USER_SERVICE_URL` apuntando a `http://meloop-user:8082`. El Deployment del Gateway no forma parte de este manifiesto y no se modifica aquí. El servicio no expone una ruta HTTP de salud, por lo que las probes usan TCP.

### Límite de login en el entorno universitario

El repositorio no incluye el Deployment del Gateway ni el del Auth Service en
`student-acofre`, por lo que no se puede editar un manifiesto local. Antes de
desplegar, verifica los nombres reales y configura en **ambos** deployments:

- `INTERNAL_GATEWAY_TOKEN`: mismo valor aleatorio de al menos 32 bytes, tomado
  de un Secret existente y gestionado fuera del repositorio (no imprimirlo).
  Ambos servicios rechazan en el arranque valores vacíos, marcadores o secretos
  cortos. Auth Service solo acepta `X-Client-IP` si lleva la firma HMAC
  calculada con ese valor.
- `AUTH_LOGIN_MAX_ACCOUNT_FAILURES`, `AUTH_LOGIN_MAX_IP_FAILURES`,
  `AUTH_LOGIN_WINDOW_MINUTES`, `AUTH_LOGIN_BLOCK_MINUTES` solo en Auth Service.
- `TRUSTED_PROXIES` solo en el Gateway: por defecto es solo loopback. Debe
  contener la CIDR **verificada** de los pods del Ingress; no se asume ninguna
  CIDR del clúster. Obtén las IP con `kubectl get pods -o wide` y deriva la CIDR
  de la red real del clúster antes de fijarla.

Comandos orientativos (sustituye los nombres tras verificarlos con
`kubectl get deploy -n student-acofre`):

```powershell
kubectl get deploy -n student-acofre
kubectl get pods -n student-acofre -l app.kubernetes.io/component=ingress-controller -o wide
kubectl set env deployment/meloop-api-gateway -n student-acofre --from=secret/<secret-real> INTERNAL_GATEWAY_TOKEN=INTERNAL_GATEWAY_TOKEN
kubectl set env deployment/meloop-api-gateway -n student-acofre TRUSTED_PROXIES=<CIDR_VERIFICADA>
kubectl set env deployment/<auth-deployment-real> -n student-acofre --from=secret/<secret-real> INTERNAL_GATEWAY_TOKEN=INTERNAL_GATEWAY_TOKEN
kubectl set env deployment/<auth-deployment-real> -n student-acofre AUTH_LOGIN_MAX_ACCOUNT_FAILURES=5 AUTH_LOGIN_MAX_IP_FAILURES=20 AUTH_LOGIN_WINDOW_MINUTES=15 AUTH_LOGIN_BLOCK_MINUTES=15
kubectl rollout status deployment/meloop-api-gateway -n student-acofre --timeout=180s
```

El repositorio no incluye el manifiesto del Deployment del Gateway ni un Service de Auth llamado `meloop-auth-service`, por lo que sus nombres no se pueden verificar localmente. Antes de desplegar User Service, confirma que ese Service exista en `student-acofre` y configura el Gateway existente (sin imprimir variables/Secrets) con:

```powershell
kubectl set env deployment/meloop-api-gateway --namespace student-acofre USER_SERVICE_URL=http://meloop-user:8082
kubectl rollout status deployment/meloop-api-gateway --namespace student-acofre --timeout=180s
```

Para comprobar la integración funcional, inicia sesión con una cuenta de prueba y usa el token en memoria, sin imprimirlo:

```powershell
$gatewayUrl = 'http://localhost:8080'
$email = Read-Host 'Correo de la cuenta de prueba'
$passwordInput = Read-Host 'Contraseña de la cuenta de prueba' -AsSecureString
$plainPassword = [System.Net.NetworkCredential]::new('', $passwordInput).Password
$loginBody = @{ email = $email; password = $plainPassword } | ConvertTo-Json
$login = Invoke-RestMethod -Uri "$gatewayUrl/auth/login" -Method Post -ContentType 'application/json' -Body $loginBody
if (-not $login.success -or -not $login.data.session_token) { throw 'El login de prueba falló' }
$headers = @{ Authorization = "Bearer $($login.data.session_token)" }
$account = Invoke-RestMethod -Uri "$gatewayUrl/users/me" -Method Get -Headers $headers
$profile = Invoke-RestMethod -Uri "$gatewayUrl/users/me/profile" -Method Get -Headers $headers

function Assert-Unauthorized($requestHeaders) {
    try {
        Invoke-WebRequest -Uri "$gatewayUrl/users/me" -Method Get -Headers $requestHeaders -ErrorAction Stop | Out-Null
        throw 'Se esperaba HTTP 401'
    } catch {
        if (-not $_.Exception.Response -or [int]$_.Exception.Response.StatusCode -ne 401) { throw }
    }
}

Assert-Unauthorized @{}
Assert-Unauthorized @{ Authorization = 'Bearer invalid-test-token' }
```

Prueba además `GET /users/me` sin `Authorization` (debe responder HTTP 401) y con un token inválido (HTTP 401). Los encabezados `X-User-ID` y `X-User-Role` no autentican ni autorizan. Las operaciones de perfil que necesitan validar fotos o banners dependen de Media Service; al no estar desplegado, esas actualizaciones deben fallar con HTTP 502 y no guardar el cambio. Las lecturas de cuenta y perfil no requieren esa dependencia.
