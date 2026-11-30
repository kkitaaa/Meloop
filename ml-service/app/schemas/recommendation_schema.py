from typing import Literal

from pydantic import BaseModel, Field


class Interaction(BaseModel):
    type: Literal["like", "friend_added", "comment", "post_interaction"]
    target_id: str = Field(..., min_length=1, max_length=128)


class UserProfile(BaseModel):
    genres: list[str] = Field(default_factory=list)
    artists: list[str] = Field(default_factory=list)
    songs: list[str] = Field(default_factory=list)


class CandidateProfile(BaseModel):
    user_id: str = Field(..., min_length=1, max_length=64)
    profile: UserProfile = Field(default_factory=UserProfile)
    interactions: list[Interaction] = Field(
        default_factory=list,
        description="Interacciones recientes asociadas al perfil candidato.",
    )


class RecommendationRequest(BaseModel):
    user_id: str = Field(
        ..., min_length=1, max_length=64, description="ID del usuario para generar recomendaciones."
    )
    limit: int = Field(default=10, ge=1, le=50, description="Cantidad máxima de sugerencias.")
    type: Literal["all", "music", "friends"] = "all"
    preferences: list[str] = Field(
        default_factory=list, description="Gustos o categorías del usuario."
    )
    profile: UserProfile = Field(default_factory=UserProfile)
    candidate_profiles: list[CandidateProfile] = Field(
        default_factory=list,
        description="Perfiles candidatos que el modelo debe ordenar.",
    )
    interactions: list[Interaction] = Field(
        default_factory=list,
        description="Interacciones recientes del usuario.",
    )


class MusicCatalogItem(BaseModel):
    item_id: str = Field(..., min_length=1, max_length=128)
    profile: UserProfile = Field(default_factory=UserProfile)
    interactions: list[Interaction] = Field(
        default_factory=list,
        description="Señales de interacción asociadas al elemento del catálogo.",
    )


class MusicRecommendationRequest(BaseModel):
    user_id: str = Field(
        ..., min_length=1, max_length=64, description="ID del usuario para generar recomendaciones."
    )
    limit: int = Field(default=10, ge=1, le=50, description="Cantidad máxima de sugerencias.")
    preferences: list[str] = Field(
        default_factory=list, description="Gustos adicionales del usuario."
    )
    profile: UserProfile = Field(default_factory=UserProfile)
    interactions: list[Interaction] = Field(default_factory=list)
    liked_items: list[MusicCatalogItem] = Field(
        default_factory=list,
        description="Metadatos de las canciones con like, aunque no estén entre los candidatos.",
    )
    catalog: list[MusicCatalogItem] = Field(
        ...,
        description=(
            "Canciones o artistas candidatos que se deben ordenar. "
            "Puede estar vacío si no hay candidatos disponibles."
        ),
    )


class RecommendationItem(BaseModel):
    item_id: str
    score: float
    reason: str


class RecommendationMeta(BaseModel):
    weights_used: dict[str, float]
    model_version: str


class RecommendationResponse(BaseModel):
    user_id: str
    recommendations: list[RecommendationItem]
    model: str
    model_version: str
    interaction_count: int
    meta: RecommendationMeta


class HealthResponse(BaseModel):
    status: Literal["ok"]
    service: str


class ReadinessResponse(BaseModel):
    status: Literal["ready", "not_ready"]
    service: str
    model_loaded: bool
    data_pipeline_loaded: bool
    model_version: str | None = None
