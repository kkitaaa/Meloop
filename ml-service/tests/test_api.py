import json
import logging
from io import StringIO

import pytest
from fastapi.testclient import TestClient

from app import main as main_module
from app.logging_config import JsonLogFormatter, RequestContextFilter
from app.main import app

client = TestClient(app)


def precision_at_k(recommended_ids, relevant_ids, k):
    selected = recommended_ids[:k]
    return sum(item_id in relevant_ids for item_id in selected) / k


def recall_at_k(recommended_ids, relevant_ids, k):
    if not relevant_ids:
        return 0.0
    selected = recommended_ids[:k]
    return sum(item_id in relevant_ids for item_id in selected) / len(relevant_ids)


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
        if record["event"] in {"http_request", "http_request_failed"}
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
    initial = client.post("/predict", json={"user_id": "auth-user-42", "limit": 1})
    updated = client.post(
        "/predict",
        json={
            "user_id": "auth-user-42",
            "limit": 1,
            "interactions": [{"type": "like", "target_id": "spotify-track-7"}],
        },
    )

    assert initial.status_code == 200
    assert updated.status_code == 200
    assert updated.json()["interaction_count"] == 1
    assert updated.json()["recommendations"] != initial.json()["recommendations"]


def test_predict_rejects_unknown_interaction_type():
    response = client.post(
        "/predict",
        json={
            "user_id": "auth-user-42",
            "interactions": [{"type": "share", "target_id": "spotify-track-7"}],
        },
    )

    assert response.status_code == 422


def test_friend_recommendations_rank_candidates_and_explain_matches():
    response = client.post(
        "/recommendations/friends",
        json={
            "user_id": "auth-user-42",
            "limit": 2,
            "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]},
            "candidate_profiles": [
                {"user_id": "auth-user-7", "profile": {"genres": ["rock"]}},
                {"user_id": "auth-user-8", "profile": {"genres": ["jazz"]}},
                {"user_id": "auth-user-42", "profile": {"genres": ["rock"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert response.json()["recommendations"] == [
        {"item_id": "auth-user-7", "score": 0.7071, "reason": "Ambos escuchan a Rock"},
        {
            "item_id": "auth-user-8",
            "score": 0.0,
            "reason": "No se encontraron preferencias musicales o sociales en común",
        },
    ]


def test_friend_recommendations_return_empty_for_new_user():
    response = client.post(
        "/recommendations/friends",
        json={"user_id": "auth-user-42", "candidate_profiles": [{"user_id": "auth-user-7"}]},
    )

    assert response.status_code == 200
    assert response.json()["recommendations"] == []
    assert response.json()["meta"]["weights_used"]["genres"] == 0.35


def test_friend_recommendations_normalize_preference_features_with_unicode_and_spacing():
    response = client.post(
        "/recommendations/friends",
        json={
            "user_id": "auth-user-42",
            "preferences": [" GENRE :  CAF\u00c9   POP "],
            "profile": {"genres": ["ＣＡＦÉ pop"]},
            "candidate_profiles": [
                {"user_id": "auth-user-7", "profile": {"genres": ["cafe\u0301 pop"]}}
            ],
        },
    )

    assert response.status_code == 200
    assert response.json()["recommendations"][0]["score"] == 1.0


def test_music_recommendations_rank_catalog_with_pipeline_and_model():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-42",
            "limit": 2,
            "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]},
            "catalog": [
                {
                    "item_id": "spotify-track-101",
                    "profile": {"genres": ["rock"], "artists": ["Arctic Monkeys"]},
                },
                {"item_id": "spotify-track-102", "profile": {"genres": ["rock"]}},
                {"item_id": "spotify-track-103", "profile": {"genres": ["jazz"]}},
            ],
        },
    )

    assert response.status_code == 200
    body = response.json()
    assert body["user_id"] == "auth-user-42"
    assert body["model"] == "music_content_similarity"
    assert body["model_version"] == "1.1.0"
    assert [item["item_id"] for item in body["recommendations"]] == [
        "spotify-track-101",
        "spotify-track-102",
    ]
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
        json={"user_id": "auth-user-42", "profile": {"genres": ["rock"]}},
    )

    assert response.status_code == 422


def test_music_recommendations_exclude_the_liked_song_identifier():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-abc123",
            "profile": {"genres": ["rock"], "songs": ["spotify-track-loved"]},
            "interactions": [{"type": "like", "target_id": "spotify-track-loved"}],
            "catalog": [
                {"item_id": "spotify-track-loved", "profile": {"songs": ["spotify-track-loved"]}},
                {"item_id": "spotify-track-new", "profile": {"genres": ["rock"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert [item["item_id"] for item in response.json()["recommendations"]] == ["spotify-track-new"]


def test_music_recommendations_learn_from_liked_items_outside_candidate_catalog():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-outside-catalog",
            "limit": 2,
            "interactions": [{"type": "like", "target_id": "liked-not-a-candidate"}],
            "liked_items": [
                {
                    "item_id": "liked-not-a-candidate",
                    "profile": {"genres": ["metal"], "artists": ["Deftones"]},
                }
            ],
            "catalog": [
                {
                    "item_id": "deftones-candidate",
                    "profile": {"genres": ["metal"], "artists": ["Deftones"]},
                },
                {
                    "item_id": "pop-candidate",
                    "profile": {"genres": ["pop"], "artists": ["Dua Lipa"]},
                },
            ],
        },
    )

    assert response.status_code == 200
    recommendations = response.json()["recommendations"]
    assert recommendations[0]["item_id"] == "deftones-candidate"
    assert "liked-not-a-candidate" not in {item["item_id"] for item in recommendations}


def test_music_recommendations_filter_likes_before_applying_limit():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-abc123",
            "limit": 2,
            "profile": {"genres": ["rock"]},
            "interactions": [
                {"type": "like", "target_id": "spotify-track-loved-1"},
                {"type": "like", "target_id": "spotify-track-loved-2"},
            ],
            "catalog": [
                {"item_id": "spotify-track-loved-1", "profile": {"genres": ["rock"]}},
                {"item_id": "spotify-track-loved-2", "profile": {"genres": ["rock"]}},
                {"item_id": "spotify-track-new-1", "profile": {"genres": ["rock"]}},
                {"item_id": "spotify-track-new-2", "profile": {"genres": ["rock"]}},
            ],
        },
    )

    assert [item["item_id"] for item in response.json()["recommendations"]] == [
        "spotify-track-new-1",
        "spotify-track-new-2",
    ]


def test_music_recommendations_infer_genre_from_likes_and_measures_quality_at_k():
    liked_tracks = [
        {
            "item_id": f"deftones-liked-{index}",
            "profile": {"genres": ["metal"], "artists": ["Deftones"]},
        }
        for index in range(5)
    ]
    catalog = [
        {"item_id": "deftones-unheard", "profile": {"genres": ["metal"], "artists": ["Deftones"]}},
        {"item_id": "gojira-unheard", "profile": {"genres": ["metal"], "artists": ["Gojira"]}},
        {"item_id": "pop-unheard", "profile": {"genres": ["pop"], "artists": ["Dua Lipa"]}},
    ]
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-metal",
            "limit": 2,
            "interactions": [
                {"type": "like", "target_id": track["item_id"]} for track in liked_tracks
            ],
            "liked_items": liked_tracks,
            "catalog": catalog,
        },
    )

    assert response.status_code == 200
    body = response.json()
    recommended_ids = [item["item_id"] for item in body["recommendations"]]
    relevant_ids = {"deftones-unheard", "gojira-unheard"}
    assert recommended_ids == ["deftones-unheard", "gojira-unheard"]
    assert precision_at_k(recommended_ids, relevant_ids, 2) == 1.0
    assert recall_at_k(recommended_ids, relevant_ids, 2) == 1.0


def test_music_recommendations_learn_more_than_one_artist_from_likes():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-varied",
            "limit": 2,
            "interactions": [
                {"type": "like", "target_id": "deftones-liked"},
                {"type": "like", "target_id": "radiohead-liked"},
            ],
<<<<<<< Updated upstream
            "catalog": [
                {"item_id": "deftones-liked", "profile": {"genres": ["metal"], "artists": ["Deftones"]}},
                {"item_id": "radiohead-liked", "profile": {"genres": ["alternative"], "artists": ["Radiohead"]}},
                {"item_id": "deftones-next", "profile": {"genres": ["metal"], "artists": ["Deftones"]}},
                {"item_id": "radiohead-next", "profile": {"genres": ["alternative"], "artists": ["Radiohead"]}},
                {"item_id": "unrelated-pop", "profile": {"genres": ["pop"], "artists": ["Dua Lipa"]}},
=======
            "liked_items": [
                {
                    "item_id": "deftones-liked",
                    "profile": {"genres": ["metal"], "artists": ["Deftones"]},
                },
                {
                    "item_id": "radiohead-liked",
                    "profile": {"genres": ["alternative"], "artists": ["Radiohead"]},
                },
            ],
            "catalog": [
                {
                    "item_id": "deftones-next",
                    "profile": {"genres": ["metal"], "artists": ["Deftones"]},
                },
                {
                    "item_id": "radiohead-next",
                    "profile": {"genres": ["alternative"], "artists": ["Radiohead"]},
                },
                {
                    "item_id": "unrelated-pop",
                    "profile": {"genres": ["pop"], "artists": ["Dua Lipa"]},
                },
>>>>>>> Stashed changes
            ],
        },
    )

    assert response.status_code == 200
    assert {item["item_id"] for item in response.json()["recommendations"]} == {
        "deftones-next",
        "radiohead-next",
    }


def test_music_recommendations_return_catalog_fallback_without_preferences():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-new",
            "limit": 2,
            "catalog": [
                {"item_id": "catalog-first"},
                {"item_id": "catalog-second"},
                {"item_id": "catalog-third"},
            ],
        },
    )

    assert response.status_code == 200
    assert response.json()["model"] == "music_catalog_fallback"
    assert [item["item_id"] for item in response.json()["recommendations"]] == [
        "catalog-first",
        "catalog-second",
    ]


def test_music_recommendations_return_empty_when_all_catalog_songs_are_liked():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-all-liked",
            "limit": 3,
            "interactions": [{"type": "like", "target_id": "already-liked"}],
            "catalog": [{"item_id": "already-liked", "profile": {"genres": ["metal"]}}],
        },
    )

    assert response.status_code == 200
    assert response.json()["recommendations"] == []


def test_music_recommendations_handle_liked_songs_without_genres():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-no-genre",
            "limit": 1,
            "interactions": [{"type": "like", "target_id": "liked-no-genre"}],
            "catalog": [
                {"item_id": "liked-no-genre", "profile": {"artists": ["Deftones"]}},
                {"item_id": "same-artist", "profile": {"artists": ["Deftones"]}},
                {"item_id": "unrelated", "profile": {"artists": ["Dua Lipa"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert [item["item_id"] for item in response.json()["recommendations"]] == ["same-artist"]
<<<<<<< Updated upstream
            ],
        },
    )

    assert response.status_code == 200
def test_request_logs_include_correlation_and_recommendation_metrics(json_log_output):
    request_id = "ml-request-123"
    response = client.post(
        "/recommendations/music",
        headers={"X-Request-ID": request_id},
        json={
            "user_id": 42,
            "limit": 2,
            "profile": {"genres": ["rock"], "artists": ["private@example.com"]},
            "catalog": [
                {"item_id": 101, "profile": {"genres": ["rock"]}},
                {"item_id": 102, "profile": {"genres": ["jazz"]}},
=======


def test_music_recommendations_drop_zero_similarity_candidates():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-no-zero-score",
            "limit": 3,
            "profile": {"genres": ["metal"]},
            "catalog": [
                {"item_id": "matching", "profile": {"genres": ["metal"]}},
                {"item_id": "unrelated-1", "profile": {"genres": ["pop"]}},
                {"item_id": "unrelated-2", "profile": {"genres": ["jazz"]}},
>>>>>>> Stashed changes
            ],
        },
    )

<<<<<<< Updated upstream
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
=======
    assert response.status_code == 200
    assert [item["item_id"] for item in response.json()["recommendations"]] == ["matching"]
    assert all(item["score"] > 0.0 for item in response.json()["recommendations"])


def test_music_recommendations_use_discovery_fallback_if_every_similarity_is_zero():
    response = client.post(
        "/recommendations/music",
        json={
            "user_id": "auth-user-no-matches",
            "limit": 2,
            "profile": {"genres": ["metal"]},
            "catalog": [
                {"item_id": "unrelated-pop", "profile": {"genres": ["pop"]}},
                {"item_id": "unrelated-jazz", "profile": {"genres": ["jazz"]}},
            ],
        },
    )

    assert response.status_code == 200
    assert response.json()["model"] == "music_catalog_fallback"
    assert [item["item_id"] for item in response.json()["recommendations"]] == [
        "unrelated-pop",
        "unrelated-jazz",
    ]
>>>>>>> Stashed changes
