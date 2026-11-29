from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, field

import numpy as np
from scipy.sparse import issparse, spmatrix
from sklearn.metrics.pairwise import cosine_similarity

DEFAULT_SIMILARITY_WEIGHTS = {
    "genres": 0.35,
    "artists": 0.35,
    "songs": 0.15,
    "interactions": 0.15,
}


@dataclass(frozen=True)
class CompatibilityResult:
    percentage: float
    matching_features: tuple[str, ...]

    @property
    def reason(self) -> str:
        if not self.matching_features:
            return "No se encontraron preferencias musicales o sociales en común"

        music_features = [
            self._display_feature(feature)
            for feature in self.matching_features
            if not feature.startswith("interaction:")
        ]
        interaction_types = sorted(
            {
                feature.split(":", 2)[1]
                for feature in self.matching_features
                if feature.startswith("interaction:")
                and len(feature.split(":", 2)) == 3
            }
        )

        if music_features and interaction_types:
            labels = ", ".join(music_features)
            actions = ", ".join(interaction_types)
            return f"Ambos escuchan a {labels} y comparten interacciones ({actions})"
        if music_features:
            return f"Ambos escuchan a {', '.join(music_features)}"
        return f"Comparten patrones de interacción: {', '.join(interaction_types)}"

    @staticmethod
    def _display_feature(feature: str) -> str:
        _, separator, value = feature.partition(":")
        return value.title() if separator else feature


@dataclass(frozen=True)
class CatalogRecommendation:
    item_id: int
    score: float
    matching_features: tuple[str, ...] = ()


CollaborativeScorer = Callable[
    [Sequence[float] | np.ndarray | spmatrix, Sequence[int]], Sequence[float]
]


@dataclass
class RecommendationModel:
    name: str = "profile_compatibility"
    version: str = "1.1.0"
    collaborative_scorer: CollaborativeScorer | None = None
    weights: Mapping[str, float] = field(
        default_factory=lambda: DEFAULT_SIMILARITY_WEIGHTS.copy()
    )

    def compare_profiles(
        self,
        first_vector: Sequence[float] | np.ndarray | spmatrix,
        second_vector: Sequence[float] | np.ndarray | spmatrix,
        feature_names: Sequence[str] = (),
    ) -> CompatibilityResult:
        """Compare two profiles using configured weights for each feature category."""
        first = self._as_row_vector(first_vector)
        second = self._as_row_vector(second_vector)

        if first.shape != second.shape:
            raise ValueError("Los vectores de perfil deben tener la misma dimensión")

        if first.shape[1] == 0:
            return CompatibilityResult(percentage=0.0, matching_features=())

        similarity = self._weighted_similarity(first, second, feature_names)
        percentage = round(float(np.clip(similarity, 0.0, 1.0)) * 100, 2)
        first_values = first.toarray().ravel() if issparse(first) else first[0]
        second_values = second.toarray().ravel() if issparse(second) else second[0]
        matching_features = self._matching_features(
            first_values, second_values, feature_names
        )

        return CompatibilityResult(
            percentage=percentage,
            matching_features=matching_features,
        )

    def recommend_catalog(
        self,
        user_vector: Sequence[float] | np.ndarray | spmatrix,
        catalog_vectors: Sequence[Sequence[float]] | np.ndarray | spmatrix,
        item_ids: Sequence[int],
        feature_names: Sequence[str] = (),
        limit: int = 10,
    ) -> tuple[CatalogRecommendation, ...]:
        """Rank catalog items using configured category weights.

        The score is a weighted mean of the cosine similarity for each available
        category. Categories absent from both vectors are ignored. A collaborative
        scorer, when injected, supplies the interaction component.
        """
        if limit < 1:
            raise ValueError("El límite debe ser mayor que cero")
        if len(item_ids) != self._row_count(catalog_vectors):
            raise ValueError("Debe existir un ID por cada elemento del catálogo")

        user = self._as_row_vector(user_vector)
        catalog = self._as_catalog_matrix(catalog_vectors)
        if user.shape[1] != catalog.shape[1]:
            raise ValueError("El usuario y el catálogo deben tener la misma dimensión")
        if feature_names and len(feature_names) != user.shape[1]:
            raise ValueError("Debe existir un nombre por cada componente del vector")
        if catalog.shape[0] == 0:
            return ()

        collaborative_scores = None
        if self.collaborative_scorer is not None:
            collaborative_scores = np.asarray(
                self.collaborative_scorer(user_vector, item_ids), dtype=float
            )
            if collaborative_scores.shape != (len(item_ids),):
                raise ValueError(
                    "El filtro colaborativo debe devolver un puntaje por elemento"
                )
            collaborative_scores = np.clip(collaborative_scores, 0.0, 1.0)

        scores = []
        for index in range(len(item_ids)):
            candidate = catalog.getrow(index) if issparse(catalog) else catalog[index]
            candidate = self._as_row_vector(candidate)

            if feature_names:
                interaction_score = (
                    None
                    if collaborative_scores is None
                    else collaborative_scores[index]
                )
                score = self._weighted_similarity(
                    user,
                    candidate,
                    feature_names,
                    interaction_score=interaction_score,
                )
            else:
                content_score = float(cosine_similarity(user, candidate)[0, 0])
                if collaborative_scores is None:
                    score = content_score
                else:
                    score = (content_score + collaborative_scores[index]) / 2
            scores.append(float(np.clip(score, 0.0, 1.0)))

        user_values = user.toarray().ravel() if issparse(user) else user[0]
        ranked_indices = sorted(
            range(len(item_ids)), key=lambda index: (-scores[index], index)
        )
        return tuple(
            CatalogRecommendation(
                item_id=item_ids[index],
                score=round(scores[index], 4),
                matching_features=self._matching_features(
                    user_values,
                    catalog.getrow(index).toarray().ravel()
                    if issparse(catalog)
                    else catalog[index],
                    feature_names,
                ),
            )
            for index in ranked_indices[:limit]
        )

    def _weighted_similarity(
        self,
        first: np.ndarray | spmatrix,
        second: np.ndarray | spmatrix,
        feature_names: Sequence[str],
        interaction_score: float | None = None,
    ) -> float:
        if not feature_names:
            return float(cosine_similarity(first, second)[0, 0])

        weighted_total = 0.0
        active_weight = 0.0

        for category, weight in self.weights.items():
            if weight <= 0:
                continue

            if category == "interactions" and interaction_score is not None:
                weighted_total += weight * interaction_score
                active_weight += weight
                continue

            indices = [
                index
                for index, name in enumerate(feature_names)
                if name.startswith(
                    f"{category[:-1] if category.endswith('s') else category}:"
                )
            ]
            if not indices:
                continue

            first_category = first[:, indices]
            second_category = second[:, indices]
            first_has_values = (
                bool(first_category.nnz)
                if issparse(first_category)
                else bool(np.any(first_category))
            )
            second_has_values = (
                bool(second_category.nnz)
                if issparse(second_category)
                else bool(np.any(second_category))
            )
            if not first_has_values or not second_has_values:
                continue

            active_weight += weight
            component_score = float(
                cosine_similarity(first_category, second_category)[0, 0]
            )
            weighted_total += weight * component_score

        if active_weight == 0:
            return 0.0
        return weighted_total / active_weight

    @staticmethod
    def _as_row_vector(
        vector: Sequence[float] | np.ndarray | spmatrix,
    ) -> np.ndarray | spmatrix:
        values = (
            vector.astype(float)
            if issparse(vector)
            else np.asarray(vector, dtype=float)
        )
        if values.ndim == 1:
            values = values.reshape(1, -1)
        if values.ndim != 2 or values.shape[0] != 1:
            raise ValueError("Cada perfil debe ser un vector unidimensional")
        return values

    @staticmethod
    def _as_catalog_matrix(
        vectors: Sequence[Sequence[float]] | np.ndarray | spmatrix,
    ) -> np.ndarray | spmatrix:
        values = (
            vectors.astype(float)
            if issparse(vectors)
            else np.asarray(vectors, dtype=float)
        )
        if values.ndim != 2:
            raise ValueError("El catálogo debe ser una matriz bidimensional")
        return values

    @staticmethod
    def _row_count(vectors: Sequence[Sequence[float]] | np.ndarray | spmatrix) -> int:
        if not hasattr(vectors, "shape"):
            return len(vectors)
        return vectors.shape[0]

    def _matching_features(
        self,
        first: np.ndarray,
        second: np.ndarray,
        feature_names: Sequence[str],
    ) -> tuple[str, ...]:
        if len(feature_names) != len(first):
            if feature_names:
                raise ValueError(
                    "Debe existir un nombre por cada componente del vector"
                )
            return ()

        category_weights = {
            "genre": "genres",
            "artist": "artists",
            "song": "songs",
            "interaction": "interactions",
        }
        return tuple(
            name
            for name, first_value, second_value in zip(
                feature_names, first, second, strict=True
            )
            if (
                first_value > 0
                and second_value > 0
                and self.weights.get(
                    category_weights.get(name.partition(":")[0], ""), 0
                )
                > 0
            )
        )
