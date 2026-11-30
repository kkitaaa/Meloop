import pytest
from scipy.sparse import csr_matrix

from app.models.recommendation_model import RecommendationModel


@pytest.fixture
def model():
    return RecommendationModel()


def test_compare_profiles_returns_full_compatibility_and_exact_reason(model):
    result = model.compare_profiles(
        [1, 1, 0],
        [1, 1, 0],
        ["artist:arctic monkeys", "genre:rock", "artist:daft punk"],
    )

    assert result.percentage == 100.0
    assert result.matching_features == ("artist:arctic monkeys", "genre:rock")
    assert result.reason == "Ambos escuchan a Arctic Monkeys, Rock"


def test_compare_profiles_uses_category_weights(model):
    result = model.compare_profiles(
        [1, 1, 0, 0],
        [1, 0, 1, 0],
        ["artist:a", "artist:b", "genre:c", "interaction:like:7"],
    )

    assert result.percentage == 70.71
    assert result.matching_features == ("artist:a",)


def test_compare_profiles_rejects_different_vector_dimensions(model):
    with pytest.raises(ValueError, match="misma dimensión"):
        model.compare_profiles([1, 0], [1])


def test_compare_profiles_accepts_sparse_vectors(model):
    result = model.compare_profiles(
        csr_matrix([[1, 1, 0]]),
        csr_matrix([[1, 0, 1]]),
        ("artist:arctic monkeys", "genre:rock", "genre:jazz"),
    )

    assert result.percentage == 50.0
    assert result.matching_features == ("artist:arctic monkeys",)


def test_compare_profiles_returns_zero_for_empty_profiles(model):
    result = model.compare_profiles([], [])

    assert result.percentage == 0.0
    assert result.matching_features == ()
    assert result.reason == "No se encontraron preferencias musicales o sociales en común"


def test_compare_profiles_handles_single_feature_profiles(model):
    result = model.compare_profiles([1], [1], ["genre:rock"])

    assert result.percentage == 100.0
    assert result.matching_features == ("genre:rock",)


def test_compare_profiles_handles_zero_vectors(model):
    result = model.compare_profiles([0, 0], [0, 0], ["genre:rock", "genre:jazz"])

    assert result.percentage == 0.0
    assert result.matching_features == ()


def test_compare_profiles_is_stable_for_repeated_values(model):
    result = model.compare_profiles(
        [1, 1, 0],
        [1, 1, 0],
        ["genre:rock", "artist:shared", "genre:jazz"],
    )

    assert result.percentage == 100.0
    assert result.matching_features == ("genre:rock", "artist:shared")


def test_recommend_catalog_ranks_music_by_content_similarity(model):
    recommendations = model.recommend_catalog(
        csr_matrix([[1, 1, 0]]),
        csr_matrix([[1, 1, 0], [1, 0, 1], [0, 0, 1]]),
        [101, 102, 103],
        ["artist:a", "genre:rock", "genre:jazz"],
        limit=2,
    )

    assert [(item.item_id, item.score) for item in recommendations] == [
        (101, 1.0),
        (102, 0.5),
    ]
    assert recommendations[0].matching_features == ("artist:a", "genre:rock")


def test_interaction_weight_changes_catalog_ranking():
    model = RecommendationModel(
        weights={
            "genres": 0.1,
            "artists": 0.1,
            "songs": 0.1,
            "interactions": 0.7,
        }
    )

    recommendations = model.recommend_catalog(
        [1, 1, 0],
        [[1, 0, 1], [0, 1, 0]],
        [10, 20],
        ["genre:rock", "interaction:like:7", "interaction:comment:8"],
    )

    assert recommendations[0].item_id == 20
    assert recommendations[0].score == 1.0


def test_recommend_catalog_allows_injecting_collaborative_scores():
    model = RecommendationModel(collaborative_scorer=lambda _user_vector, _item_ids: [0.0, 1.0])

    recommendations = model.recommend_catalog([1, 0], [[1, 0], [1, 0]], [10, 20])

    assert [item.item_id for item in recommendations] == [20, 10]
    assert [item.score for item in recommendations] == [1.0, 0.5]


def test_zero_weight_category_is_not_in_compatibility_explanation():
    model = RecommendationModel(
        weights={
            "genres": 1.0,
            "artists": 0.0,
            "songs": 0.0,
            "interactions": 0.0,
        }
    )

    result = model.compare_profiles(
        [1],
        [1],
        ["artist:arctic monkeys"],
    )

    assert result.percentage == 0.0
    assert result.matching_features == ()
    assert result.reason == "No se encontraron preferencias musicales o sociales en común"


def test_missing_category_data_is_excluded_from_weighted_average():
    model = RecommendationModel()

    result = model.compare_profiles(
        [1, 1],
        [1, 0],
        ["genre:rock", "artist:arctic monkeys"],
    )

    assert result.percentage == 100.0
    assert result.matching_features == ("genre:rock",)
