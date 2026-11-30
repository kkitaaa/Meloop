import json
import logging
from io import StringIO

import pytest
from fastapi.testclient import TestClient

from app import main as main_module
from app.logging_config import JsonLogFormatter, RequestContextFilter
from app.main import app

client = TestClient(app)


@pytest.fixture
def json_log_output():
    stream = StringIO()
    handler = logging.StreamHandler(stream)
    handler.setFormatter(JsonLogFormatter())
    handler.addFilter(RequestContextFilter())
    main_module.logger.addHandler(handler)

    try:
        yield stream
    finally:
        main_module.logger.removeHandler(handler)


def _request_log(stream: StringIO) -> dict:
    records = [json.loads(line) for line in stream.getvalue().splitlines()]
    return next(
        record
        for record in records
        if record["event"]
        in {
            "http_request",
            "http_request_failed",
        }
    )


def test_health_reports_live_process():
    response = client.get("/health")

    assert response.status_code == 200
    assert response.json() == {"status": "ok", "service": "ml-service"}


def test_ready_reports_loaded_model_and_data_pipeline():
    response = client.get("/ready")

    assert response.status_code == 200
    assert response.json() == {
        "status": "ready",
        "service": "ml-service",
        "model_loaded": True,
        "data_pipeline_loaded": True,
        "model_version": "1.1.0",
    }


def test_ready_returns_service_unavailable_when_model_is_missing(monkeypatch):
    class UnavailableService:
        model = None
        preferences_pipeline = object()
        is_ready = False

    monkeypatch.setattr(main_module, "recommendation_service", UnavailableService())

    response = client.get("/ready")

    assert response.status_code == 503
    assert response.json()["status"] == "not_ready"
    assert response.json()["model_loaded"] is False


def test_predict_changes_after_new_like():
    initial = client.post("/predict", json={"user_id": 42, "limit": 1})
    updated = client.post(
        "/predict",
        json={
            "user_id": 42,
            "limit": 1,
            "interactions": [{"type": "like", "target_id": 7}],
        },
    )

    assert initial.status_code == 200
    assert updated.status_code == 200
    assert updated.json()["interaction_count"] == 1
    assert updated.json()["recommendations"] != initial.json()["recommendations"]



def test_predict_excludes_explicitly_rejected_ids():
    response = client.post(
        "/predict",
        json={"user_id": 42, "limit": 5, "excluded_ids": ["43", "45"]},
    )

    assert response.status_code == 200
    assert [item["item_id"] for item in response.json()["recommendations"]] == [44, 46, 47]


def test_friend_recommendations_exclude_explicitly_rejected_users():
    response = client.post(
        "/recommendations/friends",
        json={
            "user_id": 42,
            "limit": 3,
            "excluded_ids": ["8"],
            "profile": {"genres": ["rock"]},
            "candidate_profiles": [
                {"user_id": 7, "profile": {"genres": ["rock"]}},
                {"user_id": 8, "profile": {"genres": ["rock"]}},
                {"user_id": 9, "profile": {"genres": ["rock"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert [item["item_id"] for item in response.json()["recommendations"]] == [7, 9]


def test_music_recommendations_exclude_explicitly_rejected_catalog_items():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": 42,
            "excluded_ids": ["102"],
            "profile": {"genres": ["rock"]},
            "catalog": [
                {"item_id": 101, "profile": {"genres": ["rock"]}},
                {"item_id": 102, "profile": {"genres": ["rock"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert [item["item_id"] for item in response.json()["recommendations"]] == [101]

def test_predict_rejects_unknown_interaction_type():
    response = client.post(
        "/predict",
        json={
            "user_id": 42,
            "interactions": [{"type": "share", "target_id": 7}],
        },
    )

    assert response.status_code == 422


def test_friend_recommendations_rank_candidates_and_explain_matches():
    response = client.post(
        "/recommendations/friends",
        json={
            "user_id": 42,
            "limit": 2,
            "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]},
            "candidate_profiles": [
                {"user_id": 7, "profile": {"genres": ["rock"]}},
                {"user_id": 8, "profile": {"genres": ["jazz"]}},
                {"user_id": 42, "profile": {"genres": ["rock"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert response.json()["recommendations"] == [
        {"item_id": 7, "score": 1.0, "reason": "Ambos escuchan a Rock"},
        {
            "item_id": 8,
            "score": 0.0,
            "reason": "No se encontraron preferencias musicales o sociales en común",
        },
    ]


def test_friend_recommendations_return_empty_for_new_user():
    response = client.post(
        "/recommendations/friends",
        json={"user_id": 42, "candidate_profiles": [{"user_id": 7}]},
    )

    assert response.status_code == 200
    assert response.json()["recommendations"] == []
    assert response.json()["meta"]["weights_used"]["genres"] == 0.35


def test_music_recommendations_rank_catalog_with_pipeline_and_model():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": 42,
            "limit": 2,
            "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]},
            "catalog": [
                {"item_id": 101, "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]}},
                {"item_id": 102, "profile": {"genres": ["rock"]}},
                {"item_id": 103, "profile": {"genres": ["jazz"]}},
            ],
        },
    )

    assert response.status_code == 200
    body = response.json()
    assert body["model"] == "music_content_similarity"
    assert body["model_version"] == "1.1.0"
    assert [item["item_id"] for item in body["recommendations"]] == [101, 102]
    assert body["recommendations"][0]["score"] == 1.0
    assert body["meta"] == {
        "weights_used": {
            "genres": 0.35,
            "artists": 0.35,
            "songs": 0.15,
            "interactions": 0.15,
        },
        "model_version": "1.1.0",
    }


def test_music_recommendations_keep_music_model_for_empty_profile():
    response = client.post(
        "/recommendations/music",
        json={"user_id": 42, "catalog": [{"item_id": 101}]},
    )

    assert response.status_code == 200
    body = response.json()
    assert body["recommendations"] == []
    assert body["model"] == "music_content_similarity"
    assert body["model_version"] == "1.1.0"


def test_music_recommendations_explain_interactions_separately():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": 42,
            "profile": {"genres": ["rock"]},
            "interactions": [{"type": "like", "target_id": 7}],
            "catalog": [
                {
                    "item_id": 101,
                    "profile": {"genres": ["rock"]},
                    "interactions": [{"type": "like", "target_id": 7}],
                }
            ],
        },
    )

    assert response.status_code == 200
    reason = response.json()["recommendations"][0]["reason"]
    assert reason == ("Coincide con tus preferencias: Rock. También comparten interacciones: like")
    assert "Like:7" not in reason


def test_music_recommendations_require_catalog():
    response = client.post(
        "/recommendations/music",
        json={"user_id": 42, "profile": {"genres": ["rock"]}},
    )

    assert response.status_code == 422


def test_request_logs_include_correlation_and_recommendation_metrics(json_log_output):
    request_id = "ml-request-123"
    response = client.post(
        "/recommendations/music",
        headers={"X-Request-ID": request_id},
        json={
            "user_id": 42,
            "limit": 2,
            "profile": {
                "genres": ["rock"],
                "artists": ["private@example.com"],
            },
            "catalog": [
                {"item_id": 101, "profile": {"genres": ["rock"]}},
                {"item_id": 102, "profile": {"genres": ["jazz"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert response.headers["X-Request-ID"] == request_id

    log_record = _request_log(json_log_output)
    assert log_record["level"] == "INFO"
    assert log_record["request_id"] == request_id
    assert log_record["endpoint"] == "/recommendations/music"
    assert log_record["status"] == 200
    assert log_record["duration_ms"] >= 0
    assert log_record["n_input_items"] == 2
    assert log_record["n_results"] == 2
    assert log_record["model_version"] == "1.1.0"
    assert "private@example.com" not in json_log_output.getvalue()


def test_request_id_is_generated_when_header_is_missing():
    response = client.get("/health")

    assert response.status_code == 200
    assert response.headers["X-Request-ID"]
    assert len(response.headers["X-Request-ID"]) == 32


def test_failed_request_logs_trace_without_exception_message(json_log_output, monkeypatch):
    def fail_generation(_payload):
        raise RuntimeError("private@example.com")

    monkeypatch.setattr(main_module.recommendation_service, "generate", fail_generation)

    error_client = TestClient(app, raise_server_exceptions=False)
    response = error_client.post("/predict", json={"user_id": 42})

    assert response.status_code == 500

    log_record = _request_log(json_log_output)
    assert log_record["level"] == "ERROR"
    assert log_record["event"] == "http_request_failed"
    assert log_record["status"] == 500
    assert log_record["exception"]["type"] == "RuntimeError"
    assert log_record["exception"]["traceback"]
    assert "private@example.com" not in json_log_output.getvalue()
