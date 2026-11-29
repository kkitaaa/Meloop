from functools import lru_cache
from math import fsum
from pathlib import Path
from typing import ClassVar

from pydantic import BaseModel, ConfigDict, Field, model_validator
from pydantic_settings import (
    BaseSettings,
    PydanticBaseSettingsSource,
    SettingsConfigDict,
    YamlConfigSettingsSource,
)


class SimilarityWeights(BaseModel):
    model_config = ConfigDict(extra="forbid")

    genres: float = Field(ge=0, le=1)
    artists: float = Field(ge=0, le=1)
    songs: float = Field(ge=0, le=1)
    interactions: float = Field(ge=0, le=1)

    @model_validator(mode="after")
    def validate_total(self) -> "SimilarityWeights":
        total = fsum(self.model_dump().values())
        if not abs(total - 1.0) <= 1e-6:
            raise ValueError("La suma de los pesos de similitud debe ser exactamente 1.0")
        return self


class RecommendationSettings(BaseSettings):
    model_config = SettingsConfigDict(
        env_prefix="MELOOP_",
        env_nested_delimiter="__",
        extra="ignore",
        validate_default=True,
    )

    weights: SimilarityWeights

    CONFIG_FILE: ClassVar[Path] = (
        Path(__file__).resolve().parents[1] / "config" / "weights.yaml"
    )

    @classmethod
    def settings_customise_sources(
        cls,
        settings_cls: type[BaseSettings],
        init_settings: PydanticBaseSettingsSource,
        env_settings: PydanticBaseSettingsSource,
        dotenv_settings: PydanticBaseSettingsSource,
        file_secret_settings: PydanticBaseSettingsSource,
    ) -> tuple[PydanticBaseSettingsSource, ...]:
        return (
            init_settings,
            env_settings,
            YamlConfigSettingsSource(settings_cls, yaml_file=cls.CONFIG_FILE),
            dotenv_settings,
            file_secret_settings,
        )


@lru_cache
def get_settings() -> RecommendationSettings:
    """Load and validate settings once when the service process starts."""
    return RecommendationSettings()
