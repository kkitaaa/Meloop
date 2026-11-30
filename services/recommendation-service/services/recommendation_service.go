package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/meloop/recommendation-service/models"
	"github.com/meloop/recommendation-service/repositories"
)

type userState struct {
	preferences  []string
	interactions []models.Interaction
}

type RecommendationService struct {
	mlClient *MLClient
	cache    *RecommendationCache
	profiles repositories.UserProfileRepository
	popular  repositories.PopularityRepository
	store    RecommendationStore
	mu       sync.RWMutex
	users    map[string]userState
}

func NewRecommendationService(mlClient *MLClient, cacheTTL time.Duration) *RecommendationService {
	return NewRecommendationServiceWithRepositoryAndStore(mlClient, cacheTTL, nil, nil)
}

func NewRecommendationServiceWithRepository(mlClient *MLClient, cacheTTL time.Duration, profiles repositories.UserProfileRepository) *RecommendationService {
	return NewRecommendationServiceWithRepositoryAndStore(mlClient, cacheTTL, profiles, nil)
}

func NewRecommendationServiceWithRepositoryAndStore(mlClient *MLClient, cacheTTL time.Duration, profiles repositories.UserProfileRepository, store RecommendationStore) *RecommendationService {
	popular, _ := profiles.(repositories.PopularityRepository)
	return &RecommendationService{
		mlClient: mlClient,
		cache:    NewRecommendationCache(cacheTTL),
		profiles: profiles,
		popular:  popular,
		store:    store,
		users:    make(map[string]userState),
	}
}

func (service *RecommendationService) Get(ctx context.Context, userID string, limit int) (models.RecommendationResponse, bool, error) {
	return service.GetByType(ctx, userID, "all", limit)
}

func (service *RecommendationService) GetByType(ctx context.Context, userID string, recommendationType string, limit int) (models.RecommendationResponse, bool, error) {
	requestType := recommendationType
	if requestType != "friends" {
		requestType = "music"
	}
	service.mu.RLock()
	state := service.users[userID]
	service.mu.RUnlock()
	profile := models.UserProfile{}
	interactions := state.interactions
	if service.profiles != nil {
		persistedProfile, persistedInteractions, err := service.profiles.Get(ctx, userID, requestType)
		if err != nil {
			return models.RecommendationResponse{}, false, fmt.Errorf("load recommendation profile: %w", err)
		}
		profile = persistedProfile
		interactions = append(persistedInteractions, interactions...)
	}
	preferences := profilePreferences(profile, state.preferences)
	filteredInteractions := filterInteractions(interactions, requestType)
	var err error
	catalog := []models.MusicCatalogItem{}
	likedItems := []models.MusicCatalogItem{}
	if requestType == "music" {
		if repository, ok := service.profiles.(repositories.MusicCatalogRepository); ok {
			catalog, err = repository.GetMusicCatalog(ctx, recommendationCacheLimit)
			if err != nil {
				return models.RecommendationResponse{}, false, fmt.Errorf("load music recommendation catalog: %w", err)
			}
		}
		if repository, ok := service.profiles.(repositories.LikedMusicRepository); ok {
			likedIDs := uniqueLikedItemIDs(filteredInteractions)
			likedItems, err = repository.GetLikedMusic(ctx, likedIDs)
			if err != nil {
				return models.RecommendationResponse{}, false, fmt.Errorf("load liked music metadata: %w", err)
			}
		}
	}
	candidateProfiles := []models.CandidateProfile{}
	if recommendationType == "friends" {
		if repository, ok := service.profiles.(repositories.FriendRecommendationCandidatesRepository); ok {
			candidateProfiles, err = repository.GetFriendRecommendationCandidates(ctx, userID, recommendationCacheLimit)
			if err != nil {
				return models.RecommendationResponse{}, false, fmt.Errorf("load friend recommendation candidates: %w", err)
			}
		}
	}
	fingerprint, err := recommendationFingerprint(preferences, filteredInteractions, profile.InteractionCount, catalog, likedItems, candidateProfiles)
	if err != nil {
		return models.RecommendationResponse{}, false, fmt.Errorf("fingerprint recommendation inputs: %w", err)
	}
	cacheKey := recommendationCacheKey(userID, recommendationType)
	localCacheKey := localRecommendationCacheKey(userID, recommendationType, fingerprint)
	if cacheStore, ok := service.store.(RecommendationCacheStore); ok {
		cached, found, cacheErr := cacheStore.GetCached(ctx, cacheKey)
		if cacheErr != nil {
			slog.Warn("recommendation_cache_read_failed", "user_id", userID, "type", recommendationType, "error", cacheErr)
		} else if found && cached.Fingerprint == fingerprint {
			service.cache.Set(localCacheKey, cached.Response)
			response, err := service.filterFriendRecommendations(ctx, userID, recommendationType, cached.Response, limit)
			return response, true, err
		} else if found {
			if err := cacheStore.InvalidateCached(ctx, userID); err != nil {
				slog.Warn("recommendation_cache_invalidate_failed", "user_id", userID, "error", err)
			}
			service.cache.InvalidateUser(userID)
		}
	}
	if response, ok := service.cache.Get(localCacheKey); ok {
		filtered, err := service.filterFriendRecommendations(ctx, userID, recommendationType, response, limit)
		return filtered, true, err
	}

	if recommendationType != "friends" &&
		personalSignalCount(preferences, filteredInteractions, profile.InteractionCount) < minimumPersonalSignals &&
		service.popular != nil {
		popular, err := service.popular.GetPopular(ctx, userID, recommendationCacheLimit)
		if err != nil {
			return models.RecommendationResponse{}, false, fmt.Errorf("load popular recommendations: %w", err)
		}
		popular = excludeLikedSongs(popular, filteredInteractions)
		if len(popular) > 0 {
			response := popularRecommendationResponse(userID, popular)
			service.saveRecommendationCache(ctx, userID, recommendationType, fingerprint, response)
			if service.store != nil {
				if err := service.store.Set(ctx, recommendationStoreKey(userID, recommendationType), response); err != nil {
					slog.Warn("recommendation_backup_write_failed", "user_id", userID, "type", recommendationType, "error", err)
				}
			}
			return limitRecommendations(response, limit), false, nil
		}
	}

	response, err := service.mlClient.Predict(ctx, models.RecommendationRequest{
		UserID: userID, Limit: recommendationCacheLimit, Type: requestType,
		Preferences: preferences, Profile: profile,
		Interactions: filteredInteractions,
		LikedItems:   likedItems, Catalog: catalog, CandidateProfiles: candidateProfiles,
	})
	if err != nil {
		slog.Warn("recommendation_ml_failed", "user_id", userID, "type", recommendationType, "error", err)
		if service.store != nil {
			storedResponse, found, storeErr := service.store.Get(ctx, recommendationStoreKey(userID, recommendationType))
			if storeErr != nil {
				slog.Warn("recommendation_backup_read_failed", "user_id", userID, "type", recommendationType, "error", storeErr)
			} else if found {
				storedResponse.FromBackup = true
				filtered, err := service.filterFriendRecommendations(ctx, userID, recommendationType, storedResponse, limit)
				return filtered, true, err
			}
		}
		fallback := fallbackResponse(userID, recommendationType, limit)
		filtered, filterErr := service.filterFriendRecommendations(ctx, userID, recommendationType, fallback, limit)
		return filtered, false, filterErr
	}
	response.CalculatedAt = time.Now().UTC()
	response.FromBackup = false
	service.saveRecommendationCache(ctx, userID, recommendationType, fingerprint, response)
	if service.store != nil {
		if err := service.store.Set(ctx, recommendationStoreKey(userID, recommendationType), response); err != nil {
			slog.Warn("recommendation_backup_write_failed", "user_id", userID, "type", recommendationType, "error", err)
		}
	}
	filtered, err := service.filterFriendRecommendations(ctx, userID, recommendationType, response, limit)
	return filtered, false, err
}

func excludeLikedSongs(popular []models.PopularContent, interactions []models.Interaction) []models.PopularContent {
	likedSongs := make(map[string]struct{})
	for _, interaction := range interactions {
		if interaction.Type == "like" && interaction.TargetID != "" {
			likedSongs[interaction.TargetID] = struct{}{}
		}
	}
	if len(likedSongs) == 0 {
		return popular
	}

	filtered := make([]models.PopularContent, 0, len(popular))
	for _, item := range popular {
		if item.Type == "song" {
			if _, liked := likedSongs[item.ID]; liked {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered
}

const minimumPersonalSignals = 3
const recommendationCacheTTL = 24 * time.Hour
const recommendationCacheLimit = 50

type recommendationFingerprintInput struct {
	Preferences       []string
	Interactions      []models.Interaction
	InteractionCount  int
	Catalog           []models.MusicCatalogItem
	LikedItems        []models.MusicCatalogItem
	CandidateProfiles []models.CandidateProfile
}

func recommendationFingerprint(preferences []string, interactions []models.Interaction, interactionCount int, catalog, likedItems []models.MusicCatalogItem, candidates []models.CandidateProfile) (string, error) {
	value, err := json.Marshal(recommendationFingerprintInput{
		Preferences:       preferences,
		Interactions:      interactions,
		InteractionCount:  interactionCount,
		Catalog:           catalog,
		LikedItems:        likedItems,
		CandidateProfiles: candidates,
	})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:]), nil
}

func uniqueLikedItemIDs(interactions []models.Interaction) []string {
	seen := make(map[string]struct{})
	likedIDs := make([]string, 0, len(interactions))
	for _, interaction := range interactions {
		if interaction.Type != "like" || interaction.TargetID == "" {
			continue
		}
		if _, exists := seen[interaction.TargetID]; exists {
			continue
		}
		seen[interaction.TargetID] = struct{}{}
		likedIDs = append(likedIDs, interaction.TargetID)
	}
	return likedIDs
}

func recommendationCacheKey(userID string, recommendationType string) string {
	return recommendationCacheKeyForUser(userID, recommendationType)
}

func recommendationCacheKeyForUser(userID, recommendationType string) string {
	return fmt.Sprintf("recommendations:calculated:%s:%s", userID, recommendationType)
}

func localRecommendationCacheKey(userID string, recommendationType, fingerprint string) string {
	return fmt.Sprintf("user:%s:%s:%s", userID, recommendationType, fingerprint)
}

func (service *RecommendationService) saveRecommendationCache(ctx context.Context, userID string, recommendationType, fingerprint string, response models.RecommendationResponse) {
	service.cache.Set(localRecommendationCacheKey(userID, recommendationType, fingerprint), response)
	if cacheStore, ok := service.store.(RecommendationCacheStore); ok {
		if err := cacheStore.SetCached(ctx, recommendationCacheKey(userID, recommendationType), CachedRecommendation{
			Fingerprint: fingerprint,
			Response:    response,
		}, recommendationCacheTTL); err != nil {
			slog.Warn("recommendation_cache_write_failed", "user_id", userID, "type", recommendationType, "error", err)
		}
	}
}

func personalSignalCount(preferences []string, interactions []models.Interaction, persistedInteractionCount int) int {
	interactionCount := len(interactions)
	if persistedInteractionCount > interactionCount {
		interactionCount = persistedInteractionCount
	}
	return len(preferences) + interactionCount
}

func popularRecommendationResponse(userID string, popular []models.PopularContent) models.RecommendationResponse {
	maxCount := int64(0)
	for _, item := range popular {
		if item.UsageCount > maxCount {
			maxCount = item.UsageCount
		}
	}

	recommendations := make([]models.RecommendationItem, 0, len(popular))
	for _, item := range popular {
		score := 0.0
		if maxCount > 0 {
			score = float64(item.UsageCount) / float64(maxCount)
		}
		recommendations = append(recommendations, models.RecommendationItem{
			ItemKey: item.ID,
			Type:    item.Type,
			Name:    item.Name,
			Score:   score,
			Reason:  "Popular en publicaciones y preferencias recientes",
		})
	}
	return models.RecommendationResponse{
		UserID:          userID,
		Recommendations: recommendations,
		Model:           "popularity",
		ModelVersion:    "1.0",
		CalculatedAt:    time.Now().UTC(),
	}
}

func recommendationStoreKey(userID string, recommendationType string) string {
	return recommendationStoreKeyForUser(userID, recommendationType)
}

func recommendationStoreKeyForUser(userID, recommendationType string) string {
	return fmt.Sprintf("recommendations:last:%s:%s", userID, recommendationType)
}

func limitRecommendations(response models.RecommendationResponse, limit int) models.RecommendationResponse {
	if limit >= 0 && len(response.Recommendations) > limit {
		response.Recommendations = response.Recommendations[:limit]
	}
	return response
}

func (service *RecommendationService) filterFriendRecommendations(ctx context.Context, userID string, recommendationType string, response models.RecommendationResponse, limit int) (models.RecommendationResponse, error) {
	if recommendationType != "friends" {
		return limitRecommendations(response, limit), nil
	}
	if limit == 0 {
		response.Recommendations = []models.RecommendationItem{}
		return response, nil
	}

	candidateIDs := make([]string, 0, len(response.Recommendations))
	seen := make(map[string]struct{}, len(response.Recommendations))
	for _, candidate := range response.Recommendations {
		if candidate.ItemID == "" || candidate.ItemID == userID {
			continue
		}
		if _, exists := seen[candidate.ItemID]; exists {
			continue
		}
		seen[candidate.ItemID] = struct{}{}
		candidateIDs = append(candidateIDs, candidate.ItemID)
	}

	eligibleIDs := make(map[string]struct{}, len(candidateIDs))
	if len(candidateIDs) > 0 {
		repository, ok := service.profiles.(repositories.FriendRecommendationEligibilityRepository)
		if !ok {
			return models.RecommendationResponse{}, fmt.Errorf("friend recommendation eligibility repository is not configured")
		}
		var err error
		eligibleIDs, err = repository.FilterEligibleFriendCandidates(ctx, userID, candidateIDs)
		if err != nil {
			return models.RecommendationResponse{}, fmt.Errorf("validate friend recommendation candidates: %w", err)
		}
	}

	capacity := len(candidateIDs)
	if limit >= 0 && capacity > limit {
		capacity = limit
	}
	filtered := make([]models.RecommendationItem, 0, capacity)
	added := make(map[string]struct{}, capacity)
	for _, candidate := range response.Recommendations {
		if _, isEligible := eligibleIDs[candidate.ItemID]; !isEligible {
			continue
		}
		if _, exists := added[candidate.ItemID]; exists {
			continue
		}
		filtered = append(filtered, candidate)
		added[candidate.ItemID] = struct{}{}
		if limit >= 0 && len(filtered) == limit {
			break
		}
	}
	response.Recommendations = filtered
	return response, nil
}

func profilePreferences(profile models.UserProfile, local []string) []string {
	preferences := make([]string, 0, len(profile.Genres)+len(profile.Artists)+len(profile.Songs)+len(local))
	for _, genre := range profile.Genres {
		preferences = append(preferences, "genre:"+genre)
	}
	for _, artist := range profile.Artists {
		preferences = append(preferences, "artist:"+artist)
	}
	for _, song := range profile.Songs {
		preferences = append(preferences, "song:"+song)
	}
	return append(preferences, local...)
}

func (service *RecommendationService) RecordInteraction(ctx context.Context, userID string, interaction models.Interaction, limit int) (models.RecommendationResponse, error) {
	if interaction.Type != "like" && interaction.Type != "friend_added" && interaction.Type != "comment" && interaction.Type != "post_interaction" {
		return models.RecommendationResponse{}, fmt.Errorf("unsupported interaction type %q", interaction.Type)
	}
	service.mu.Lock()
	state := service.users[userID]
	state.interactions = append(state.interactions, interaction)
	service.users[userID] = state
	service.mu.Unlock()
	service.cache.InvalidateUser(userID)
	if cacheStore, ok := service.store.(RecommendationCacheStore); ok {
		if err := cacheStore.InvalidateCached(ctx, userID); err != nil {
			slog.Warn("recommendation_cache_invalidate_failed", "user_id", userID, "error", err)
		}
	}

	response, _, err := service.Get(ctx, userID, limit)
	return response, err
}

func filterInteractions(interactions []models.Interaction, recommendationType string) []models.Interaction {
	if recommendationType == "all" {
		return interactions
	}
	filtered := make([]models.Interaction, 0, len(interactions))
	for _, interaction := range interactions {
		if (recommendationType == "music" && interaction.Type == "like") ||
			(recommendationType == "friends" && interaction.Type == "friend_added") {
			filtered = append(filtered, interaction)
		}
	}
	return filtered
}

func fallbackResponse(userID string, recommendationType string, limit int) models.RecommendationResponse {
	return models.RecommendationResponse{
		UserID:          userID,
		Recommendations: []models.RecommendationItem{},
		Model:           "fallback",
	}
}
