from scipy.sparse import csr_matrix, vstack

from app.models.recommendation_model import RecommendationModel
from app.schemas.recommendation_schema import (
    CandidateProfile,
    MusicRecommendationRequest,
    RecommendationItem,
    RecommendationMeta,
    RecommendationRequest,
    RecommendationResponse,
)
from app.settings import RecommendationSettings, get_settings
from data_processing import UserPreferencesPipeline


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
        excluded_ids = set(request.excluded_ids)
        user_data = self._profile_data(
            [*request.profile.genres, *request.preferences],
            request.profile.artists,
            request.profile.songs,
        )
        user_data["user_id"] = request.user_id
        processed_user = self.preferences_pipeline.transform(user_data)
        if not processed_user.preference_features and not request.interactions:
            return self._empty_response(
                request,
                "El usuario no tiene historial musical suficiente",
                model_name="music_content_similarity",
            )

        processed_catalog = [
            self.preferences_pipeline.transform(
                self._profile_data(item.profile.genres, item.profile.artists, item.profile.songs)
            )
            for item in request.catalog
        ]
        user_features = set(processed_user.preference_features)
        user_features.update(self._interaction_features(request.interactions))
        catalog_features = [
            set(processed.preference_features) | self._interaction_features(item.interactions)
            for processed, item in zip(processed_catalog, request.catalog, strict=True)
        ]
        feature_names = tuple(
            sorted(
                user_features | {feature for features in catalog_features for feature in features}
            )
        )
        user_vector = self._build_vector(user_features, feature_names)
        catalog_vectors = vstack(
            [self._build_vector(features, feature_names) for features in catalog_features]
        )
        ranked = self.model.recommend_catalog(
            user_vector,
            catalog_vectors,
            [item.item_id for item in request.catalog],
            feature_names,
            request.limit,
        )
        return RecommendationResponse(
            user_id=request.user_id,
            recommendations=[
                RecommendationItem(
                    item_id=item.item_id,
                    score=item.score,
                    reason=CompatibilityReason.from_features(item.matching_features),
                )
                for item in ranked
                if str(item.item_id) not in excluded_ids
            ],
            model="music_content_similarity",
            model_version=self.model.version,
            interaction_count=len(request.interactions),
            meta=self._metadata(),
        )

    def generate(self, request: RecommendationRequest) -> RecommendationResponse:
        if request.candidate_profiles:
            return self.generate_friend_recommendations(request)

        excluded_ids = set(request.excluded_ids)
        recommendations: list[RecommendationItem] = []
        interaction_count = len(request.interactions)
        liked_items = {
            interaction.target_id
            for interaction in request.interactions
            if interaction.type == "like"
        }
        recommendation_offset = interaction_count * 10

        for index in range(1, min(request.limit, 5) + 1):
            item_id = request.user_id + recommendation_offset + index
            if item_id in liked_items:
                item_id += 1000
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
            recommendations=[
                item for item in recommendations if str(item.item_id) not in excluded_ids
            ],
            model=self.model_name,
            model_version=self.model.version,
            interaction_count=interaction_count,
            meta=self._metadata(),
        )

    def generate_friend_recommendations(
        self, request: RecommendationRequest
    ) -> RecommendationResponse:
        excluded_ids = set(request.excluded_ids)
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
            recommendations=[item for item in ranked if str(item.item_id) not in excluded_ids][
                : request.limit
            ],
            model=self.model_name,
            model_version=self.model.version,
            interaction_count=len(request.interactions),
            meta=self._metadata(),
        )

    @staticmethod
    def _profile_features(request: RecommendationRequest) -> set[str]:
        features = RecommendationService._features(
            request.profile.genres,
            request.profile.artists,
            request.profile.songs,
        )
        features.update(
            f"genre:{value.casefold().strip()}" for value in request.preferences if value.strip()
        )
        features.update(RecommendationService._interaction_features(request.interactions))
        return features

    @staticmethod
    def _profile_data(genres: list[str], artists: list[str], songs: list[str]) -> dict:
        return {"genres": genres, "artists": artists, "songs": songs}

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
        return {
            *{f"genre:{value.casefold().strip()}" for value in genres if value.strip()},
            *{f"artist:{value.casefold().strip()}" for value in artists if value.strip()},
            *{f"song:{value.casefold().strip()}" for value in songs if value.strip()},
        }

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
