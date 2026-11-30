package config

import (
	"math"
	"testing"
)

func TestLoadFeedWeightsUsesSafeDefaultsWhenFileIsMissing(t *testing.T) {
	t.Setenv("FEED_WEIGHTS_FILE", t.TempDir()+"/missing.json")
	t.Setenv("FEED_WEIGHT_RECENCY", "NaN")
	t.Setenv("FEED_WEIGHT_POPULARITY", "-1")
	t.Setenv("FEED_WEIGHT_MUSIC_AFFINITY", "")
	t.Setenv("FEED_WEIGHT_SOCIAL_AFFINITY", "")

	weights := loadFeedWeights()
	if weights != (FeedWeights{Recency: 0.35, Popularity: 0.25, MusicAffinity: 0.25, SocialAffinity: 0.15}) {
		t.Fatalf("weights = %+v, want safe defaults", weights)
	}
	if math.IsNaN(weights.Recency) || math.IsInf(weights.Recency, 0) {
		t.Fatalf("recency weight must be finite, got %v", weights.Recency)
	}
}
