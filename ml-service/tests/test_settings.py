import pytest
from pydantic import ValidationError

from app.settings import RecommendationSettings, SimilarityWeights


def test_default_weights_are_loaded_from_yaml():
    settings = RecommendationSettings()

    assert settings.weights.model_dump() == {
        "genres": 0.35,
        "artists": 0.35,
        "songs": 0.15,
        "interactions": 0.15,
    }


def test_environment_variables_override_yaml(monkeypatch):
    monkeypatch.setenv("MELOOP_WEIGHTS__GENRES", "0.5")
    monkeypatch.setenv("MELOOP_WEIGHTS__ARTISTS", "0.2")
    monkeypatch.setenv("MELOOP_WEIGHTS__SONGS", "0.2")
    monkeypatch.setenv("MELOOP_WEIGHTS__INTERACTIONS", "0.1")

    settings = RecommendationSettings()

    assert settings.weights.genres == 0.5
    assert settings.weights.artists == 0.2
    assert settings.weights.songs == 0.2
    assert settings.weights.interactions == 0.1


@pytest.mark.parametrize(
    "weights",
    [
        {"genres": 0.5, "artists": 0.2, "songs": 0.2, "interactions": 0.2},
        {"genres": -0.1, "artists": 0.5, "songs": 0.3, "interactions": 0.3},
        {"genres": 0.5, "artists": 0.5, "songs": 0.5, "interactions": 0.5},
    ],
)
def test_invalid_weight_values_fail_validation(weights):
    with pytest.raises(ValidationError):
        SimilarityWeights(**weights)
