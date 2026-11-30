# Arquitectura del ML Service

Este esquema resume el límite de responsabilidad y las llamadas del servicio
de recomendaciones. El backend conserva la lógica de negocio y prepara los
datos; `ml-service` calcula y devuelve el orden y las puntuaciones.

```mermaid
flowchart LR
    client[Flutter / consumidor]
    gateway[API Gateway]
    recommendation[recommendation-service]
    ml[ml-service<br/>FastAPI · Python]
    pipeline[UserPreferencesPipeline]
    model[RecommendationModel<br/>similitud coseno]
    response[Recomendaciones<br/>score + motivo]

    client -->|HTTP/REST| gateway
    gateway -->|ruta de recomendaciones| recommendation
    recommendation -->|HTTP JSON: perfil + candidatos/catálogo| ml
    ml --> pipeline
    pipeline -->|vectores de características| model
    model --> response
    response -->|HTTP JSON| recommendation
    recommendation -->|respuesta según reglas de negocio| gateway
    gateway --> client
```

## Flujo de datos

1. El consumidor solicita una recomendación al backend.
2. `recommendation-service` prepara el perfil del usuario y filtra/proporciona
   los candidatos o el catálogo que corresponde.
3. El backend invoca `ml-service` mediante HTTP con JSON. Los endpoints de
   recomendación no consultan por su cuenta usuarios, catálogo ni base de datos.
4. El pipeline normaliza las preferencias y las convierte en características.
5. El modelo calcula similitud, ordena los candidatos y produce puntuaciones y
   motivos legibles.
6. La respuesta se devuelve al backend, que conserva la responsabilidad sobre
   reglas del producto y la respuesta final al consumidor.

## Endpoints internos del servicio

```text
GET  /health
GET  /ready
POST /predict
POST /recommendations/friends
POST /recommendations/music
```

`/predict` es un endpoint de demostración que genera sugerencias de ejemplo.
Los flujos de similitud con perfiles y catálogo corresponden a
`/recommendations/friends` y `/recommendations/music`, respectivamente. Para
contratos y ejemplos completos, consulta
[`ml-service/README.md`](../ml-service/README.md) y el
[esquema OpenAPI](./ml-service-openapi.json).

## Ejecución local

Para desarrollo o pruebas, un consumidor puede llamar directamente a la API
local en `http://localhost:8001`; en Docker Compose el puerto publicado es el
mismo. En el despliegue integrado, la comunicación backend-a-ML ocurre dentro
de la red configurada para los servicios.
## Contexto

El ML Service es un componente interno de la arquitectura de Meloop. El consumidor de la API es `recommendation-service`, desarrollado en Go. La aplicación Flutter se comunica con el backend y no llama directamente a este servicio.

## Flujo de una recomendación

```mermaid
flowchart TD
    A[Aplicación Flutter] -->|HTTP/REST| B[API Gateway]
    B --> C[Recommendation Service · Go]
    C -->|Obtiene y filtra perfiles y catálogo| D[(Fuentes de datos / servicios backend)]
    C -->|HTTP JSON · ML_SERVICE_URL| E[ML Service · FastAPI]
    E --> F[Validación Pydantic]
    F --> G[UserPreferencesPipeline]
    G --> H[RecommendationModel]
    H -->|Similitud coseno| I[Ranking y razones]
    I -->|JSON · IDs, scores, model_version| C
    C --> B
    B --> A
```

## Responsabilidades

| Componente | Responsabilidad |
| --- | --- |
| Flutter | Interfaz de usuario y presentación de recomendaciones recibidas del backend. |
| API Gateway | Entrada HTTP de la aplicación y enrutamiento hacia servicios backend. |
| recommendation-service (Go) | Orquestar recomendaciones, obtener perfiles/candidatos, aplicar reglas de negocio y consumir ML Service. |
| ML Service (Python/FastAPI) | Validar payloads, normalizar características, calcular similitud y devolver resultados. |
| Supabase / fuentes backend | Mantener los datos persistentes; el ML Service no consulta directamente estas fuentes en las rutas documentadas. |

## Dependencias internas del ML Service

- FastAPI expone la API HTTP y genera el contrato OpenAPI.
- Pydantic valida solicitudes y respuestas.
- `UserPreferencesPipeline` normaliza preferencias y construye matrices dispersas.
- scikit-learn calcula similitud coseno.
- NumPy, SciPy y Pandas soportan las operaciones de datos y matrices.
- Uvicorn ejecuta la aplicación ASGI.

## Límites funcionales actuales

El ranking musical es basado en contenido y perfiles, usando características enviadas en la petición. El modelo puede aceptar un scorer colaborativo inyectado, pero la instancia usada por FastAPI no configura uno. No existe entrenamiento de modelo ni consulta directa a Supabase en el flujo actual. La ruta `/predict` es demostrativa y genera resultados sintéticos.

## Configuración de red

En Docker Compose, el servicio escucha en el puerto 8001 y es alcanzable por otros contenedores como `http://ml-service:8001`. El `recommendation-service` declara `ML_SERVICE_URL=http://ml-service:8001`. Desde el host se publica `http://localhost:8001`.
