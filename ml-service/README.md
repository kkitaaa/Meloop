# ML Service

Servicio HTTP de recomendaciones de Meloop. Está desarrollado con Python 3.11+, FastAPI y Pydantic. Recibe perfiles y catálogos preparados por el backend, normaliza sus preferencias y devuelve candidatos ordenados por similitud.

> **Alcance actual:** el servicio implementa principalmente similitud basada en contenido/perfiles mediante similitud coseno. No entrena un modelo con un dataset, no consulta directamente la base de datos de usuarios y no implementa actualmente un recomendador colaborativo en producción. El backend debe enviar los perfiles y el catálogo que se evaluarán.

## Contenido

- [Requisitos e instalación](#requisitos-e-instalación)
- [Configuración](#configuración)
- [Ejecución local](#ejecución-local)
- [Ejecución con Docker Compose](#ejecución-con-docker-compose)
- [Endpoints](#endpoints)
- [Ejemplos de uso](#ejemplos-de-uso)
- [Cómo funciona el recomendador](#cómo-funciona-el-recomendador)
- [Pruebas y calidad](#pruebas-y-calidad)
- [OpenAPI](#openapi)
- [Estructura](#estructura)
- [Problemas frecuentes](#problemas-frecuentes)
- [Arquitectura](#arquitectura)

## Requisitos e instalación

- Python 3.11 o superior.
- pip y un entorno virtual.
- GNU Make solo si se quiere utilizar `make test-ml`.
- Docker y Docker Compose para ejecutar el contenedor integrado.

Desde la raíz del repositorio:

```bash
cd ml-service
python -m venv .venv
```

Activar el entorno virtual:

```powershell
# Windows PowerShell
.\.venv\Scripts\Activate.ps1
```

```bash
# macOS / Linux
source .venv/bin/activate
```

Instalar dependencias de desarrollo (incluye las dependencias de ejecución):

```bash
python -m pip install --upgrade pip
pip install -r requirements-dev.txt
```

Para ejecutar únicamente la API, basta con `pip install -r requirements.txt`.

## Configuración

El servicio no requiere credenciales de base de datos ni variables de conexión para generar recomendaciones: los perfiles, interacciones y candidatos se reciben en el cuerpo JSON de cada petición.

| Variable | Obligatoria | Predeterminado | Descripción |
| --- | --- | --- | --- |
| `LOG_LEVEL` | No | `INFO` | Nivel del logger de la aplicación. Valores habituales: `DEBUG`, `INFO`, `WARNING`, `ERROR`, `CRITICAL`. |

La configuración de logging se realiza en `app/logging_config.py`. Un valor no reconocido utiliza `INFO` como nivel efectivo. El servicio escucha en el puerto indicado por el comando de Uvicorn (8001 en los comandos de este documento y en Docker Compose); el puerto no se lee desde una variable de entorno.

Ejemplo opcional:

```env
LOG_LEVEL=INFO
```

No se debe copiar al ML Service variables que pertenecen a otros microservicios o al archivo raíz `.env` si el código de este servicio no las consume.

## Ejecución local

Desde la carpeta `ml-service`, con el entorno virtual activo:

```bash
python -m uvicorn app.main:app --reload --host 0.0.0.0 --port 8001
```

Direcciones locales:

- API: http://localhost:8001
- Swagger UI: http://localhost:8001/docs
- ReDoc: http://localhost:8001/redoc
- Esquema OpenAPI dinámico: http://localhost:8001/openapi.json

Comprobar disponibilidad:

```bash
curl http://localhost:8001/health
curl -i http://localhost:8001/ready
```

En PowerShell también se puede usar `Invoke-RestMethod http://localhost:8001/health`.

## Ejecución con Docker Compose

Desde la raíz del repositorio:

```bash
docker compose up --build ml-service
```

El servicio queda disponible en http://localhost:8001. Para revisar logs:

```bash
docker compose logs -f ml-service
```

El contenedor utiliza el Dockerfile de `ml-service`, ejecuta Uvicorn en el puerto 8001 y define un healthcheck contra `/ready`. En la red interna de Compose, el servicio es accesible como `http://ml-service:8001`. El `recommendation-service` usa esa dirección mediante `ML_SERVICE_URL` configurada en el propio Compose; no es una variable que lea el proceso Python.

## Endpoints

Todos los endpoints usan JSON cuando reciben o devuelven un cuerpo. FastAPI valida las peticiones con Pydantic; los errores de validación se responden con HTTP 422.

| Método | Ruta | Descripción | Respuestas principales |
| --- | --- | --- | --- |
| GET | `/` | Mensaje de bienvenida y ruta a la documentación. | 200 |
| GET | `/health` | Comprueba que el proceso responde. | 200 |
| GET | `/ready` | Comprueba que modelo y pipeline están inicializados. | 200, 503 |
| POST | `/predict` | Endpoint de demostración con recomendaciones sintéticas basadas en ID e interacciones. | 200, 422 |
| POST | `/recommendations/friends` | Ordena perfiles candidatos por similitud de preferencias. | 200, 422 |
| POST | `/recommendations/music` | Ordena elementos del catálogo por similitud de contenido musical. | 200, 422 |

### GET /health

Respuesta 200:

```json
{
  "status": "ok",
  "service": "ml-service"
}
```

Este endpoint indica que el proceso está vivo. No reemplaza la comprobación de preparación.

### GET /ready

Respuesta 200 cuando las instancias del modelo y del pipeline están inicializadas:

```json
{
  "status": "ready",
  "service": "ml-service",
  "model_loaded": true,
  "data_pipeline_loaded": true,
  "model_version": "1.0.0"
}
```

Si no están disponibles, responde HTTP 503 y `status: "not_ready"`. La versión se informa como `null` si el modelo no está cargado.

### GET /

Respuesta 200:

```json
{
  "message": "Bienvenido al servicio de ML de Meloop",
  "docs": "/docs"
}
```

### POST /predict

Este endpoint es demostrativo. Acepta `user_id`, `limit`, `type`, `preferences`, `profile`, `candidate_profiles` e `interactions`. Si se incluyen candidatos, delega en la comparación de perfiles; si no, genera IDs y puntuaciones sintéticas a partir del ID del usuario y del número de interacciones. No debe interpretarse como una recomendación de catálogo real ni como evidencia de entrenamiento de un modelo.

Petición:

```json
{
  "user_id": 42,
  "limit": 2,
  "interactions": [
    { "type": "like", "target_id": 7 }
  ]
}
```

Respuesta ilustrativa de la implementación actual:

```bash
# macOS / Linux
source .venv/bin/activate
```

Instalar dependencias de desarrollo (incluye las dependencias de ejecución):

```bash
python -m pip install --upgrade pip
pip install -r requirements-dev.txt
```

Para ejecutar únicamente la API, basta con `pip install -r requirements.txt`.

## Configuración

El servicio no requiere credenciales de base de datos ni variables de conexión para generar recomendaciones: los perfiles, interacciones y candidatos se reciben en el cuerpo JSON de cada petición.

| Variable | Obligatoria | Predeterminado | Descripción |
| --- | --- | --- | --- |
| `LOG_LEVEL` | No | `INFO` | Nivel del logger de la aplicación. Valores habituales: `DEBUG`, `INFO`, `WARNING`, `ERROR`, `CRITICAL`. |
| `MELOOP_WEIGHTS__GENRES` | No | `0.35` | Peso de similitud por géneros. |
| `MELOOP_WEIGHTS__ARTISTS` | No | `0.35` | Peso de similitud por artistas. |
| `MELOOP_WEIGHTS__SONGS` | No | `0.15` | Peso de similitud por canciones. |
| `MELOOP_WEIGHTS__INTERACTIONS` | No | `0.15` | Peso de similitud por interacciones. |

Los pesos predeterminados se encuentran en `config/weights.yaml`. Se cargan al iniciar mediante Pydantic Settings y se validan: cada valor debe estar entre 0 y 1 y la suma debe ser 1.0. Las variables de entorno `MELOOP_WEIGHTS__*` tienen prioridad sobre el YAML. Una configuración inválida impide iniciar el servicio.

La configuración de logging se realiza en `app/logging_config.py`. Un valor no reconocido utiliza `INFO` como nivel efectivo. El servicio escucha en el puerto indicado por el comando de Uvicorn (8001 en los comandos de este documento y en Docker Compose); el puerto no se lee desde una variable de entorno.

El backend envía los metadatos de canciones con like por separado en
`liked_items`; este campo no depende de que una canción aparezca en el catálogo
candidato. Sus géneros y artistas enriquecen el vector del usuario, y sus IDs se
excluyen de los resultados. `catalog` contiene solo canciones candidatas. Las
señales explícitas pesan 1.0; las características inferidas suman 0.5 por
canción distinta marcada con like, hasta un máximo de 2.0 adicionales. El
pipeline normaliza y deduplica las características antes de ponderarlas. Si no
hay señales musicales, el servicio devuelve los primeros elementos disponibles
del catálogo como recomendaciones de descubrimiento; si todos están marcados
con like, devuelve una lista vacía.

Ejemplo de petición:

```json
{
  "user_id": "a0000000000000000000000000000001",
  "limit": 2,
  "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"], "songs": []},
  "catalog": [
    {"item_id": "spotify-track-101", "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]}},
    {"item_id": "spotify-track-102", "profile": {"genres": ["jazz"], "artists": ["Miles Davis"]}}
  ]
}
```

Ejemplo de configuración:

```yaml
weights:
  genres: 0.35
  artists: 0.35
  songs: 0.15
  interactions: 0.15
```

También se pueden sobrescribir los valores mediante variables de entorno, por ejemplo `MELOOP_WEIGHTS__GENRES=0.50`, ajustando los otros pesos para conservar la suma total de 1.0.

No se debe copiar al ML Service variables que pertenecen a otros microservicios o al archivo raíz `.env` si el código de este servicio no las consume.

## Ejecución local

Desde la carpeta `ml-service`, con el entorno virtual activo:

```bash
python -m uvicorn app.main:app --reload --host 0.0.0.0 --port 8001
```

Direcciones locales: API `http://localhost:8001`, Swagger UI `/docs`, ReDoc `/redoc` y OpenAPI `/openapi.json`.

Comprobar disponibilidad:

```bash
curl http://localhost:8001/health
curl -i http://localhost:8001/ready
```

En PowerShell también se puede usar `Invoke-RestMethod http://localhost:8001/health`.

## Ejecución con Docker Compose

Desde la raíz del repositorio:

```bash
docker compose up --build ml-service
```

El servicio queda disponible en `http://localhost:8001`. Para revisar logs: `docker compose logs -f ml-service`. El contenedor ejecuta Uvicorn en el puerto 8001 y define un healthcheck contra `/ready`. En la red interna de Compose, el servicio es accesible como `http://ml-service:8001`. El `recommendation-service` usa esa dirección mediante `ML_SERVICE_URL` configurada en Compose; no es una variable que lea el proceso Python.

## Endpoints

Todos los endpoints usan JSON cuando reciben o devuelven un cuerpo. FastAPI valida las peticiones con Pydantic; los errores de validación se responden con HTTP 422.

| Método | Ruta | Descripción | Respuestas principales |
| --- | --- | --- | --- |
| GET | `/` | Mensaje de bienvenida y ruta a la documentación. | 200 |
| GET | `/health` | Comprueba que el proceso responde. | 200 |
| GET | `/ready` | Comprueba que modelo y pipeline están inicializados. | 200, 503 |
| POST | `/predict` | Endpoint de demostración con recomendaciones sintéticas basadas en ID e interacciones. | 200, 422 |
| POST | `/recommendations/friends` | Ordena perfiles candidatos por similitud de preferencias. | 200, 422 |
| POST | `/recommendations/music` | Ordena elementos del catálogo por similitud de contenido musical. | 200, 422 |

### GET /health

Respuesta 200:

```json
{
  "status": "ok",
  "service": "ml-service"
}
```
}
```

Este endpoint indica que el proceso está vivo. No reemplaza la comprobación de preparación.

Los campos `user_id`, `candidate_profiles[].user_id`, `catalog[].item_id` e `interactions[].target_id` son cadenas para conservar los IDs de Auth y los identificadores Spotify/PostgreSQL sin conversiones numéricas.

### GET /ready

Respuesta 200 cuando las instancias del modelo y del pipeline están inicializadas:

```json
{
  "status": "ready",
  "service": "ml-service",
  "model_loaded": true,
  "data_pipeline_loaded": true,
  "model_version": "1.1.0"
}
```

Si no están disponibles, responde HTTP 503 y `status: "not_ready"`. La versión se informa como `null` si el modelo no está cargado.

### GET /

Respuesta 200:

```json
{
  "message": "Bienvenido al servicio de ML de Meloop",
  "docs": "/docs"
}
```

### POST /predict

Este endpoint es demostrativo. Acepta `user_id`, `limit`, `type`, `preferences`, `profile`, `candidate_profiles` e `interactions`. Si se incluyen candidatos, delega en la comparación de perfiles; si no, genera IDs y puntuaciones sintéticas a partir del ID del usuario y del número de interacciones. No debe interpretarse como una recomendación de catálogo real ni como evidencia de entrenamiento de un modelo.

Petición:

```json
{
  "user_id": 42,
  "recommendations": [
    {
      "item_id": 53,
      "score": 0.91,
      "reason": "Sugerencia adaptada a la actividad reciente del usuario"
    },
    {
      "item_id": 54,
      "score": 0.81,
      "reason": "Sugerencia adaptada a la actividad reciente del usuario"
    }
  ],
  "model": "profile_compatibility",
  "model_version": "1.0.0",
  "interaction_count": 1
}
```

  "limit": 2,
  "interactions": [{"type": "like", "target_id": 7}]
}
```

Respuesta ilustrativa de la implementación actual:

```json
{
  "user_id": 42,
  "recommendations": [
    {"item_id": 53, "score": 0.91, "reason": "Sugerencia adaptada a la actividad reciente del usuario"},
    {"item_id": 54, "score": 0.81, "reason": "Sugerencia adaptada a la actividad reciente del usuario"}
  ],
  "model": "profile_compatibility",
  "model_version": "1.1.0",
  "interaction_count": 1
}
```

Los IDs y puntuaciones de este ejemplo corresponden al cálculo determinista de la ruta de demostración para ese payload.

### POST /recommendations/friends

Compara el perfil musical del usuario con perfiles candidatos enviados por el backend. El usuario no puede aparecer como candidato a sí mismo. Los resultados se ordenan por puntuación descendente y, en caso de empate, por ID ascendente. Devuelve como máximo `limit` resultados.

Petición:

```json
{
  "user_id": 42,
  "limit": 2,
  "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"], "songs": []},
  "candidate_profiles": [
    {"user_id": 7, "profile": {"genres": ["rock"], "artists": ["Radiohead"], "songs": []}},
    {"user_id": 8, "profile": {"genres": ["jazz"], "artists": ["Miles Davis"], "songs": []}}
  ]
}
```

Respuesta:

```json
{
  "user_id": 42,
  "recommendations": [
    {"item_id": 7, "score": 1.0, "reason": "Ambos escuchan a Rock"},
    {"item_id": 8, "score": 0.0, "reason": "No se encontraron preferencias musicales o sociales en común"}
  ],
  "model": "profile_compatibility",
  "model_version": "1.1.0",
  "interaction_count": 0
}
```

La puntuación es similitud coseno expresada entre 0 y 1. Si el perfil del usuario no contiene preferencias, la respuesta es 200 con una lista vacía.

### POST /recommendations/music

Ordena el catálogo proporcionado por el backend según la similitud coseno entre las preferencias del usuario y las características de cada elemento. El campo `catalog` es obligatorio, pero puede estar vacío; si no hay candidatos, responde HTTP 200 con una lista vacía.

Petición:

```json
{
  "user_id": 42,
  "limit": 2,
  "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"], "songs": []},
  "catalog": [
    {"item_id": 101, "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"], "songs": []}},
    {"item_id": 102, "profile": {"genres": ["jazz"], "artists": ["Miles Davis"], "songs": []}}
  ]
}
```

Respuesta:

```json
{
  "user_id": 42,
  "recommendations": [
    {"item_id": 101, "score": 1.0, "reason": "Coincide con tus preferencias: Arctic Monkeys, Rock"},
    {"item_id": 102, "score": 0.0, "reason": "No se encontraron preferencias musicales en común"}
  ],
  "model": "music_content_similarity",
  "model_version": "1.1.0",
  "interaction_count": 0
}
```

Si el usuario no tiene preferencias musicales suficientes y el catálogo contiene elementos, devuelve hasta `limit` canciones como sugerencias de descubrimiento. Si no hay candidatos, devuelve una lista vacía. La razón se construye con los géneros, artistas o canciones que coinciden.

## Cómo funciona el recomendador

1. FastAPI valida la estructura de entrada mediante los modelos Pydantic.
2. `UserPreferencesPipeline` normaliza texto (Unicode NFKC, espacios y minúsculas), elimina duplicados y genera matrices dispersas de características.
3. Las características se representan con etiquetas como `genre:rock`, `artist:arctic monkeys` y `song:...`.
4. `RecommendationModel` calcula similitud coseno por categoría y combina los resultados con los pesos configurados.
5. El servicio devuelve IDs, puntuaciones, razones y metadatos con `meta.weights_used` y `meta.model_version`.

Los pesos se aplican tanto a recomendaciones musicales como a compatibilidad de perfiles. Las interacciones se comparan mediante pares de tipo y objetivo, por lo que los candidatos pueden incluir una lista opcional `interactions`. Una categoría solo participa cuando ambos perfiles contienen datos para compararla. Si ambos tienen datos pero no comparten características, su similitud para esa categoría es cero y el peso sí se incluye en el promedio. Si falta información en cualquiera de los dos perfiles, la categoría se excluye tanto del numerador como del denominador, porque la ausencia de datos no demuestra incompatibilidad. Las explicaciones musicales muestran únicamente preferencias compartidas y presentan las señales de interacción por separado. En `/predict` sin candidatos, la respuesta sigue siendo demostrativa y sus puntuaciones sintéticas no representan un ranking del modelo.

El backend conserva la responsabilidad de obtener usuarios, aplicar reglas de negocio y seleccionar el catálogo elegible. El ML Service no consulta Supabase ni otros microservicios durante estas rutas.

## Pruebas y calidad

Instalar dependencias de desarrollo y ejecutar desde la raíz:

```bash
make test-ml
```

En Windows PowerShell sin GNU Make:

```powershell
python -m pytest -c ml-service/pytest.ini ml-service/tests
```

O desde `ml-service/`:

```bash
python -m pytest -c pytest.ini tests
```

Pruebas por archivo:

```bash
python -m pytest tests/test_api.py
python -m pytest tests/test_data_processing.py
python -m pytest tests/test_recommendation_model.py
```

Validaciones de estilo desde `ml-service/`:

```bash
ruff check .
ruff format --check .
```

La suite cubre health/readiness, validación de entradas, ranking de candidatos, similitud musical, normalización y extracción HTTP de preferencias con respuesta simulada. Para reproducir la CI, utiliza Python 3.11 y las dependencias fijadas en `requirements-dev.txt`.

## OpenAPI

El contrato versionado está en [`docs/ml-service-openapi.json`](../docs/ml-service-openapi.json). FastAPI también sirve el contrato dinámico en `/openapi.json`.

Para regenerar el archivo desde la definición efectiva de la aplicación, con las dependencias instaladas y desde `ml-service/`:

```bash
python scripts/export_openapi.py
```

El script escribe en `docs/ml-service-openapi.json` y no requiere iniciar el servidor. La UI interactiva está disponible en `/docs` y ReDoc en `/redoc`.

## Estructura

```text
ml-service/
├── app/
│   ├── logging_config.py
│   ├── main.py
│   ├── settings.py
│   ├── models/recommendation_model.py
│   ├── schemas/recommendation_schema.py
│   └── services/recommendation_service.py
├── config/
│   └── weights.yaml
├── data_processing/
│   ├── pipeline.py
│   └── source.py
├── scripts/
│   └── export_openapi.py
├── tests/
│   └── test_settings.py
├── Dockerfile
├── pyproject.toml
├── pytest.ini
├── requirements.txt
├── requirements-dev.txt
└── README.md
```

## Problemas frecuentes

| Síntoma | Causa probable | Solución |
| --- | --- | --- |
| `ModuleNotFoundError: No module named 'app'` | Uvicorn o pytest se ejecuta desde una carpeta incorrecta. | Ejecuta Uvicorn desde `ml-service/`; para pytest usa los comandos de este README. |
| `No module named 'uvicorn'` o `No module named 'fastapi'` | Dependencias instaladas en otro Python o entorno virtual inactivo. | Activa `.venv` y ejecuta `python -m pip install -r requirements-dev.txt`. |
| PowerShell bloquea `Activate.ps1` | Política de ejecución de scripts. | Ejecuta `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned` y vuelve a activar el entorno, o usa `.venv\Scripts\activate.bat` en CMD. |
| Puerto 8001 ocupado | Otro proceso utiliza el puerto. | Identifica el proceso con `netstat -ano | findstr :8001` en Windows o `lsof -i :8001` en macOS/Linux; deténlo o utiliza otro puerto en Uvicorn. |
| `/ready` responde 503 | El modelo o el pipeline no está inicializado. | Revisa el log de inicio y confirma que la aplicación puede importar sus dependencias. |
| POST responde 422 | El JSON no cumple el esquema. | Revisa los campos requeridos, IDs como cadenas, `limit` entre 1 y 50 y que la petición de música incluya el campo `catalog`. |
| Docker no publica el servicio | Contenedor detenido, build fallido o puerto ocupado. | Ejecuta `docker compose ps`, `docker compose logs ml-service` y `docker compose up --build ml-service`. |
| `make test-ml` no se reconoce | GNU Make no está instalado o no está en PATH. | Usa el comando pytest de PowerShell indicado arriba o instala GNU Make. |

## Arquitectura

La aplicación Flutter no consume directamente el ML Service. El `recommendation-service` (Go) es el consumidor HTTP interno: prepara perfiles y candidatos, llama al ML Service y conserva la orquestación y reglas de negocio. El ML Service recibe JSON y devuelve resultados; no accede directamente a Supabase.

Consulta el diagrama en [`docs/ml-service-architecture.md`](../docs/ml-service-architecture.md).

## Documentos relacionados

- [Arquitectura general](../docs/architecture.md)
- [Guía de microservicios](../docs/guia-microservicios.md)
- [Comandos de pruebas del ML Service](../Makefile)
