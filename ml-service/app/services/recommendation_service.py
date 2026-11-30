from collections import Counter

from scipy.sparse import csr_matrix, vstack

from app.models.recommendation_model import RecommendationModel
from app.schemas.recommendation_schema import (
    CandidateProfile,
    MusicCatalogItem,
    MusicRecommendationRequest,
    RecommendationItem,
    RecommendationMeta,
    RecommendationRequest,
    RecommendationResponse,
)
from app.settings import RecommendationSettings, get_settings
from data_processing import UserPreferencesPipeline

LIKE_FEATURE_WEIGHT = 0.5
MAX_LIKE_FEATURE_WEIGHT = 2.0


class CompatibilityReason:
    @staticmethod
    def from_features(features: tuple[str, ...]) -> str:
        music_features = [
            feature.partition(":")[2].title()
            for feature in features
            if not feature.startswith("interaction:")
        ]
        interaction_types = sorted(
            {
                feature.split(":", 2)[1]
                for feature in features
                if feature.startswith("interaction:") and len(feature.split(":", 2)) == 3
            }
        )

        explanations = []
        if music_features:
            labels = ", ".join(music_features)
            explanations.append(f"Coincide con tus preferencias: {labels}")
        if interaction_types:
            labels = ", ".join(interaction_types)
            if music_features:
                explanations.append(f"También comparten interacciones: {labels}")
            else:
                explanations.append(f"Coincide con tus interacciones: {labels}")

        return ". ".join(explanations) or (
            "No se encontraron preferencias musicales o interacciones en común"
        )


class RecommendationService:
    def __init__(self, settings: RecommendationSettings | None = None) -> None:
        self.settings = settings or get_settings()
        self.model = RecommendationModel(weights=self.settings.weights.model_dump())
        self.model_name = self.model.name
        self.preferences_pipeline = UserPreferencesPipeline()

    @property
    def is_ready(self) -> bool:
        return self.model is not None and self.preferences_pipeline is not None

    def _metadata(self) -> RecommendationMeta:
        return RecommendationMeta(
            weights_used=dict(self.model.weights),
            model_version=self.model.version,
        )

    def generate_music_recommendations(
        self, request: MusicRecommendationRequest
    ) -> RecommendationResponse:
        liked_ids = {
            interaction.target_id
            for interaction in request.interactions
            if interaction.type == "like"
        }
        liked_ids.update(item.item_id for item in request.liked_items)

        liked_profiles: dict[str, MusicCatalogItem] = {}
        for item in [*request.liked_items, *request.catalog]:
            if item.item_id in liked_ids:
                liked_profiles.setdefault(item.item_id, item)

        catalog = [item for item in request.catalog if item.item_id not in liked_ids]
        if not catalog:
            return RecommendationResponse(
                user_id=request.user_id,
                recommendations=[],
                model="music_content_similarity",
                model_version=self.model.version,
                interaction_count=len(request.interactions),
                meta=self._metadata(),
            )

        user_data = self._profile_data(
            request.profile.genres,
            request.profile.artists,
            request.profile.songs,
        )
        user_data["user_id"] = request.user_id
        base_user = self.preferences_pipeline.transform(user_data)
        explicit_features = set(base_user.preference_features)
        normalized_preferences = self.preferences_pipeline.normalize_preference_features(
            request.preferences
        )
        explicit_features.update(
            feature if ":" in feature else f"genre:{feature}"
            for feature in normalized_preferences
        )

        inferred_feature_counts: Counter[str] = Counter()
        for item in liked_profiles.values():
            liked_profile = self.preferences_pipeline.transform(
                self._profile_data(
                    item.profile.genres,
                    item.profile.artists,
                    item.profile.songs,
                )
            ).normalized_data.iloc[0]
            user_data["genres"].extend(liked_profile["genres"])
            user_data["artists"].extend(liked_profile["artists"])
            inferred_feature_counts.update(
                f"genre:{genre}" for genre in liked_profile["genres"]
            )
            inferred_feature_counts.update(
                f"artist:{artist}" for artist in liked_profile["artists"]
            )

        processed_base = self.preferences_pipeline.transform(user_data)
        preference_features = set(processed_base.preference_features) | explicit_features
        if not preference_features:
            return self._catalog_fallback(request, catalog)

        feature_weights = {feature: 1.0 for feature in base_user.preference_features}
        for feature, count in inferred_feature_counts.items():
            feature_weights[feature] = (
                1.0 if feature in explicit_features else 0.0
            ) + min(count * LIKE_FEATURE_WEIGHT, MAX_LIKE_FEATURE_WEIGHT)

        processed_user = self.preferences_pipeline.transform(
            user_data,
            preference_weights=feature_weights,
        )
        processed_catalog = [
            self.preferences_pipeline.transform(
                self._profile_data(
                    item.profile.genres,
                    item.profile.artists,
                    item.profile.songs,
                )
            )
            for item in catalog
        ]

        user_features = set(processed_user.preference_features) | explicit_features
        user_features.update(self._interaction_features(request.interactions))
        catalog_features = [
            set(processed.preference_features)
            | self._interaction_features(item.interactions)
            for processed, item in zip(processed_catalog, catalog, strict=True)
        ]
        feature_names = tuple(
            sorted(
                user_features
                | {feature for features in catalog_features for feature in features}
            )
        )
        feature_positions = {name: index for index, name in enumerate(feature_names)}
        user_indices = [
            feature_positions[name] for name in processed_user.preference_features
        ]
        user_values = processed_user.preference_matrix.data.astype(float).tolist()
        user_vector = csr_matrix(
            (
                user_values,
                ([0] * len(user_indices), user_indices),
            ),
            shape=(1, len(feature_names)),
        )
        for feature in explicit_features - set(processed_user.preference_features):
            user_vector[0, feature_positions[feature]] = 1.0
        for feature in self._interaction_features(request.interactions):
            user_vector[0, feature_positions[feature]] = 1.0

        catalog_vectors = vstack(
            [self._build_vector(features, feature_names) for features in catalog_features]
        )
        ranked = self.model.recommend_catalog(
            user_vector,
            catalog_vectors,
            [item.item_id for item in catalog],
            feature_names,
            len(catalog),
        )
        ranked = [item for item in ranked if item.score > 0.0][: request.limit]
        if not ranked:
            return self._catalog_fallback(request, catalog)

        return RecommendationResponse(
            user_id=request.user_id,
            recommendations=[
                RecommendationItem(
                    item_id=item.item_id,
                    score=item.score,
                    reason=CompatibilityReason.from_features(item.matching_features),
                )
                for item in ranked
            ],
            model="music_content_similarity",
            model_version=self.model.version,
            interaction_count=len(request.interactions),
            meta=self._metadata(),
        )

    def _catalog_fallback(
        self, request: MusicRecommendationRequest, catalog: list[MusicCatalogItem]
    ) -> RecommendationResponse:
        return RecommendationResponse(
            user_id=request.user_id,
            recommendations=[
                RecommendationItem(
                    item_id=item.item_id,
                    score=0.0,
                    reason="Sugerencia de descubrimiento mientras se recopilan preferencias musicales",
                )
                for item in catalog[: request.limit]
            ],
            model="music_catalog_fallback",
            model_version=self.model.version,
            interaction_count=len(request.interactions),
            meta=self._metadata(),
        )

    def generate(self, request: RecommendationRequest) -> RecommendationResponse:
        if request.candidate_profiles:
            return self.generate_friend_recommendations(request)

        recommendations: list[RecommendationItem] = []
        interaction_count = len(request.interactions)
        liked_items = {
            interaction.target_id
            for interaction in request.interactions
            if interaction.type == "like"
        }
        recommendation_offset = interaction_count * 10

        for index in range(1, min(request.limit, 5) + 1):
            item_id = f"generated:{request.user_id}:{recommendation_offset + index}"
            while item_id in liked_items:
                recommendation_offset += 1
                item_id = f"generated:{request.user_id}:{recommendation_offset + index}"
            recommendations.append(
                RecommendationItem(
                    item_id=item_id,
                    score=round(max(0.1, 1.0 - (index * 0.1) + interaction_count * 0.01), 2),
                    reason=(
                        "Sugerencia adaptada a la actividad reciente del usuario"
                        if interaction_count
                        else "Sugerencia de prueba basada en preferencias del usuario"
                    ),
                )
            )

        return RecommendationResponse(
            user_id=request.user_id,
            recommendations=recommendations,
            model=self.model_name,
            model_version=self.model.version,
            interaction_count=interaction_count,
            meta=self._metadata(),
        )

    def generate_friend_recommendations(
        self, request: RecommendationRequest
    ) -> RecommendationResponse:
        user_features = self._profile_features(request)
        if not user_features:
            return self._empty_response(request, "El usuario no tiene historial musical suficiente")

        candidates = [
            candidate
            for candidate in request.candidate_profiles
            if candidate.user_id != request.user_id
        ]
        feature_names = sorted(
            user_features
            | {
                feature
                for candidate in candidates
                for feature in self._candidate_features(candidate)
            }
        )
        user_vector = self._build_vector(user_features, feature_names)
        ranked: list[RecommendationItem] = []
        for candidate in candidates:
            candidate_features = self._candidate_features(candidate)
            result = self.model.compare_profiles(
                user_vector,
                self._build_vector(candidate_features, feature_names),
                feature_names,
            )
            ranked.append(
                RecommendationItem(
                    item_id=candidate.user_id,
                    score=result.percentage / 100,
                    reason=result.reason,
                )
            )

        ranked.sort(key=lambda item: (-item.score, item.item_id))
        return RecommendationResponse(
            user_id=request.user_id,
            recommendations=ranked[: request.limit],
            model=self.model_name,
            model_version=self.model.version,
            interaction_count=len(request.interactions),
            meta=self._metadata(),
        )

    def _profile_features(self, request: RecommendationRequest) -> set[str]:
        features = self._features(
            request.profile.genres,
            request.profile.artists,
            request.profile.songs,
        )
        normalized_preferences = self.preferences_pipeline.normalize_preference_features(
            request.preferences
        )
        features.update(
            feature if ":" in feature else f"genre:{feature}"
            for feature in normalized_preferences
        )
        features.update(self._interaction_features(request.interactions))
        return features

    @staticmethod
    def _profile_data(genres: list[str], artists: list[str], songs: list[str]) -> dict:
        return {"genres": list(genres), "artists": list(artists), "songs": list(songs)}

    @staticmethod
    def _build_vector(features: set[str], feature_names: list[str] | tuple[str, ...]) -> csr_matrix:
        positions = {name: index for index, name in enumerate(feature_names)}
        indices = [positions[name] for name in features]
        return csr_matrix(
            ([1.0] * len(indices), ([0] * len(indices), indices)),
            shape=(1, len(feature_names)),
        )

    @staticmethod
    def _interaction_features(interactions: list) -> set[str]:
        return {
            f"interaction:{interaction.type}:{interaction.target_id}"
            for interaction in interactions
        }

    @staticmethod
    def _candidate_features(candidate: CandidateProfile) -> set[str]:
        features = RecommendationService._features(
            candidate.profile.genres,
            candidate.profile.artists,
            candidate.profile.songs,
        )
        features.update(RecommendationService._interaction_features(candidate.interactions))
        return features

    @staticmethod
    def _features(genres: list[str], artists: list[str], songs: list[str]) -> set[str]:
        return (
            UserPreferencesPipeline.normalize_feature_values("genre", genres)
            | UserPreferencesPipeline.normalize_feature_values("artist", artists)
            | UserPreferencesPipeline.normalize_feature_values("song", songs)
        )

    def _empty_response(
        self,
        request: RecommendationRequest | MusicRecommendationRequest,
        reason: str,
        model_name: str | None = None,
    ) -> RecommendationResponse:
        return RecommendationResponse(
            user_id=request.user_id,
            recommendations=[],
            model=model_name or self.model_name,
            model_version=self.model.version,
            interaction_count=len(request.interactions),
            meta=self._metadata(),
        )
