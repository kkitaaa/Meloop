# Arquitectura del ML Service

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
