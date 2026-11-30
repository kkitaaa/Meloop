import logging
import time
from contextlib import asynccontextmanager
from uuid import uuid4

from fastapi import FastAPI, Request, Response
from fastapi.responses import JSONResponse

from app.logging_config import REQUEST_CONTEXT, configure_logging
from app.schemas.recommendation_schema import (
    HealthResponse,
    MusicRecommendationRequest,
    ReadinessResponse,
    RecommendationRequest,
    RecommendationResponse,
)
from app.services.recommendation_service import RecommendationService

logger = configure_logging()


@asynccontextmanager
async def lifespan(_app: FastAPI):
    logger.info("service_started")
    try:
        yield
    finally:
        logger.info("service_stopped")


app = FastAPI(
    title="Meloop ML Service",
    description="Servicio de machine learning para recomendaciones y análisis de contenido.",
    version="0.1.0",
    lifespan=lifespan,
)

recommendation_service = RecommendationService()


def _resolve_request_id(request: Request) -> str:
    request_id = request.headers.get("X-Request-ID", "").strip()
    if not request_id or len(request_id) > 128 or not request_id.isprintable():
        return uuid4().hex
    return request_id


def _request_log_fields(
    request: Request, status_code: int, duration_ms: float
) -> dict[str, object]:
    return {
        "endpoint": request.url.path,
        "status": status_code,
        "duration_ms": duration_ms,
        "n_input_items": getattr(request.state, "n_input_items", None),
        "n_results": getattr(request.state, "n_results", None),
        "model_version": getattr(request.state, "model_version", None),
    }


def _track_recommendation_result(
    request: Request,
    result: RecommendationResponse,
    n_input_items: int,
) -> RecommendationResponse:
    request.state.n_input_items = n_input_items
    request.state.n_results = len(result.recommendations)
    request.state.model_version = result.model_version
    return result


@app.middleware("http")
async def request_logging(request: Request, call_next):
    request_id = _resolve_request_id(request)
    context_token = REQUEST_CONTEXT.set({"request_id": request_id})
    started = time.perf_counter()

    try:
        try:
            response = await call_next(request)
        except Exception:
            elapsed_ms = (time.perf_counter() - started) * 1000
            duration_ms = round(elapsed_ms, 2)
            logger.exception(
                "http_request_failed",
                extra=_request_log_fields(request, 500, duration_ms),
            )
            response = JSONResponse(
                status_code=500,
                content={"detail": "Internal server error"},
            )
        else:
            elapsed_ms = (time.perf_counter() - started) * 1000
            duration_ms = round(elapsed_ms, 2)
            log_level = logging.WARNING if elapsed_ms > 500 else logging.INFO
            logger.log(
                log_level,
                "http_request",
                extra=_request_log_fields(request, response.status_code, duration_ms),
            )

        response.headers["X-Request-ID"] = request_id
        return response
    finally:
        REQUEST_CONTEXT.reset(context_token)


@app.get("/health", response_model=HealthResponse)
def health_check():
    return {
        "status": "ok",
        "service": "ml-service",
    }


@app.get("/ready", response_model=ReadinessResponse)
def readiness_check(response: Response):
    model_loaded = recommendation_service.model is not None
    data_pipeline_loaded = recommendation_service.preferences_pipeline is not None
    ready = recommendation_service.is_ready
    response.status_code = 200 if ready else 503
    return {
        "status": "ready" if ready else "not_ready",
        "service": "ml-service",
        "model_loaded": model_loaded,
        "data_pipeline_loaded": data_pipeline_loaded,
        "model_version": recommendation_service.model.version if model_loaded else None,
    }


@app.get("/")
def root():
    return {
        "message": "Bienvenido al servicio de ML de Meloop",
        "docs": "/docs",
    }


@app.post("/predict", response_model=RecommendationResponse)
def predict_demo(payload: RecommendationRequest, request: Request):
    result = recommendation_service.generate(payload)
    input_count = len(payload.candidate_profiles) or len(payload.interactions)
    return _track_recommendation_result(request, result, input_count)


@app.post("/recommendations/friends", response_model=RecommendationResponse)
def recommend_friends(payload: RecommendationRequest, request: Request):
    """Return the best compatible friend candidates for a user profile."""
    result = recommendation_service.generate_friend_recommendations(payload)
    return _track_recommendation_result(request, result, len(payload.candidate_profiles))


@app.post("/recommendations/music", response_model=RecommendationResponse)
def recommend_music(payload: MusicRecommendationRequest, request: Request):
    result = recommendation_service.generate_music_recommendations(payload)
    return _track_recommendation_result(request, result, len(payload.catalog))
