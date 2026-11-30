package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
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
	feedback repositories.RecommendationFeedbackRepository
	feedbackTTL time.Duration
	mu       sync.RWMutex
	users    map[int]userState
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
		feedbackTTL: defaultRecommendationFeedbackTTL,
		users:    make(map[int]userState),
	}
}

func (service *RecommendationService) Get(ctx context.Context, userID, limit int) (models.RecommendationResponse, bool, error) {
	return service.GetByType(ctx, userID, "all", limit)
}

const defaultRecommendationFeedbackTTL = 90 * 24 * time.Hour

func (service *RecommendationService) SetFeedbackRepository(repository repositories.RecommendationFeedbackRepository, ttl time.Duration) {
	service.feedback = repository
	if ttl > 0 { service.feedbackTTL = ttl }
}

func (service *RecommendationService) RecordRecommendationFeedback(ctx context.Context, userID, itemType, itemID, feedbackValue string) (models.RecommendationFeedback, error) {
	userID = strings.TrimSpace(userID)
	itemID = strings.TrimSpace(itemID)
	itemType = strings.ToLower(strings.TrimSpace(itemType))
	feedbackValue = strings.ToLower(strings.TrimSpace(feedbackValue))
	if userID == "" || len(userID) > 64 || strings.ContainsRune(userID, '\x00') {
		return models.RecommendationFeedback{}, fmt.Errorf("invalid authenticated user id")
	}
	if itemType != "artist" && itemType != "song" && itemType != "user" {
		return models.RecommendationFeedback{}, fmt.Errorf("unsupported feedback item type %q", itemType)
	}
	if feedbackValue != "not_interested" {
		return models.RecommendationFeedback{}, fmt.Errorf("unsupported feedback value %q", feedbackValue)
	}
	if itemID == "" || len(itemID) > 64 || strings.ContainsRune(itemID, '\x00') {
		return models.RecommendationFeedback{}, fmt.Errorf("invalid recommendation item id")
	}
	if service.feedback == nil {
		return models.RecommendationFeedback{}, fmt.Errorf("recommendation feedback repository is not configured")
	}
	feedback, err := service.feedback.CreateOrRefresh(ctx, userID, itemType, itemID, feedbackValue, service.feedbackTTL)
	if err != nil { return models.RecommendationFeedback{}, fmt.Errorf("persist recommendation feedback: %w", err) }
	if err := service.MarkRecommendationsStale(ctx, userID); err != nil {
		return models.RecommendationFeedback{}, fmt.Errorf("invalidate recommendations after feedback: %w", err)
	}
	return feedback, nil
}

func (service *RecommendationService) DeleteRecommendationFeedback(ctx context.Context, userID, feedbackID string) (models.RecommendationFeedback, error) {
	userID = strings.TrimSpace(userID)
	feedbackID = strings.TrimSpace(feedbackID)
	if userID == "" || feedbackID == "" {
		return models.RecommendationFeedback{}, fmt.Errorf("invalid feedback owner or id")
	}
	if service.feedback == nil {
		return models.RecommendationFeedback{}, fmt.Errorf("recommendation feedback repository is not configured")
	}
	feedback, err := service.feedback.DeleteForUser(ctx, userID, feedbackID)
	if err != nil { return models.RecommendationFeedback{}, err }
	if err := service.MarkRecommendationsStale(ctx, userID); err != nil {
		return models.RecommendationFeedback{}, fmt.Errorf("invalidate recommendations after feedback deletion: %w", err)
	}
	return feedback, nil
}

func (service *RecommendationService) GetByType(ctx context.Context, userID int, recommendationType string, limit int) (models.RecommendationResponse, bool, error) {
	return service.GetByTypeForUser(ctx, userID, strconv.Itoa(userID), recommendationType, limit)
}

// GetByTypeForUser separates the numeric identifier consumed by the ML model
// from the authenticated identity used to read profile and feedback data.
func (service *RecommendationService) GetByTypeForUser(ctx context.Context, userID int, ownerID, recommendationType string, limit int) (models.RecommendationResponse, bool, error) {
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" { return models.RecommendationResponse{}, false, fmt.Errorf("authenticated recommendation owner is required") }
	service.mu.RLock()
	state := service.users[userID]
	service.mu.RUnlock()
	profile := models.UserProfile{}
	interactions := state.interactions
	if service.profiles != nil {
		persistedProfile, persistedInteractions, err := service.profiles.Get(ctx, ownerID, recommendationType)
		if err != nil { return models.RecommendationResponse{}, false, fmt.Errorf("load recommendation profile: %w", err) }
		profile = persistedProfile
		interactions = append(persistedInteractions, interactions...)
	}
	feedbackType := recommendationType
	if feedbackType == "friends" { feedbackType = "user" }
	var activeFeedback []models.RecommendationFeedback
	if service.feedback != nil {
		var feedbackErr error
		activeFeedback, feedbackErr = service.feedback.ListActive(ctx, ownerID, feedbackType)
		if feedbackErr != nil { return models.RecommendationResponse{}, false, fmt.Errorf("load active recommendation feedback: %w", feedbackErr) }
	}
	feedbackFingerprint := make([]string, 0, len(activeFeedback))
	for _, item := range activeFeedback {
		feedbackFingerprint = append(feedbackFingerprint, item.ItemType+"\x00"+item.ItemID+"\x00"+item.Feedback)
	}
	preferences := profilePreferences(profile, state.preferences)
	filteredInteractions := filterInteractions(interactions, recommendationType)
	fingerprint, err := recommendationFingerprint(preferences, filteredInteractions, profile.InteractionCount, feedbackFingerprint)
	if err != nil { return models.RecommendationResponse{}, false, fmt.Errorf("fingerprint recommendation inputs: %w", err) }

	cacheKey := recommendationCacheKeyForUser(ownerID, recommendationType)
	localCacheKey := localRecommendationCacheKeyForUser(ownerID, recommendationType, fingerprint)
	if cacheStore, ok := service.store.(RecommendationCacheStore); ok {
		cached, found, cacheErr := cacheStore.GetCached(ctx, cacheKey)
		if cacheErr != nil {
			slog.Warn("recommendation_cache_read_failed", "user_id", ownerID, "type", recommendationType, "error", cacheErr)
		} else if found && cached.Fingerprint == fingerprint {
			service.cache.Set(localCacheKey, cached.Response)
			response, filterErr := service.filterRecommendations(ctx, userID, ownerID, recommendationType, activeFeedback, cached.Response, limit)
			return response, true, filterErr
		} else if found {
			if ownerID == strconv.Itoa(userID) {
				if err := cacheStore.InvalidateCached(ctx, userID); err != nil {
					slog.Warn("recommendation_cache_invalidate_failed", "user_id", ownerID, "error", err)
				}
			} else if userStore, ok := service.store.(interface { InvalidateCachedForUser(context.Context, string) error }); ok {
				if err := userStore.InvalidateCachedForUser(ctx, ownerID); err != nil {
					slog.Warn("recommendation_cache_invalidate_failed", "user_id", ownerID, "error", err)
				}
			}
			service.cache.InvalidateUserID(ownerID)
		}
	}
	if response, ok := service.cache.Get(localCacheKey); ok {
		filtered, filterErr := service.filterRecommendations(ctx, userID, ownerID, recommendationType, activeFeedback, response, limit)
		return filtered, true, filterErr
	}

	if recommendationType != "friends" &&
		personalSignalCount(preferences, filteredInteractions, profile.InteractionCount) < minimumPersonalSignals &&
		service.popular != nil {
		popular, err := service.popular.GetPopular(ctx, ownerID, recommendationCacheLimit)
		if err != nil { return models.RecommendationResponse{}, false, fmt.Errorf("load popular recommendations: %w", err) }
		if len(popular) > 0 {
			response := popularRecommendationResponse(userID, popular)
			service.saveRecommendationCache(ctx, ownerID, recommendationType, fingerprint, response)
			if service.store != nil {
				if err := service.store.Set(ctx, recommendationStoreKeyForUser(ownerID, recommendationType), response); err != nil {
					slog.Warn("recommendation_backup_write_failed", "user_id", ownerID, "type", recommendationType, "error", err)
				}
			}
			filtered, filterErr := service.filterRecommendations(ctx, userID, ownerID, recommendationType, activeFeedback, response, limit)
			return filtered, false, filterErr
		}
	}

	response, err := service.mlClient.Predict(ctx, models.RecommendationRequest{
		UserID: userID, Limit: recommendationCacheLimit, Type: recommendationType,
		Preferences: preferences, Profile: profile, Interactions: filteredInteractions,
		ExcludedIDs: recommendationExcludedIDs(recommendationType, activeFeedback),
	})
	if err != nil {
		slog.Warn("recommendation_ml_failed", "user_id", ownerID, "type", recommendationType, "error", err)
		if service.store != nil {
			storedResponse, found, storeErr := service.store.Get(ctx, recommendationStoreKeyForUser(ownerID, recommendationType))
			if storeErr != nil {
				slog.Warn("recommendation_backup_read_failed", "user_id", ownerID, "type", recommendationType, "error", storeErr)
			} else if found {
				storedResponse.FromBackup = true
				filtered, filterErr := service.filterRecommendations(ctx, userID, ownerID, recommendationType, activeFeedback, storedResponse, limit)
				return filtered, true, filterErr
			}
		}
		fallback := fallbackResponse(userID, recommendationType, limit)
		filtered, filterErr := service.filterRecommendations(ctx, userID, ownerID, recommendationType, activeFeedback, fallback, limit)
		return filtered, false, filterErr
	}
	response.CalculatedAt = time.Now().UTC()
	response.FromBackup = false
	service.saveRecommendationCache(ctx, ownerID, recommendationType, fingerprint, response)
	if service.store != nil {
		if err := service.store.Set(ctx, recommendationStoreKeyForUser(ownerID, recommendationType), response); err != nil {
			slog.Warn("recommendation_backup_write_failed", "user_id", ownerID, "type", recommendationType, "error", err)
		}
	}
	filtered, filterErr := service.filterRecommendations(ctx, userID, ownerID, recommendationType, activeFeedback, response, limit)
	return filtered, false, filterErr
}

const minimumPersonalSignals = 3
const recommendationCacheTTL = 24 * time.Hour
const recommendationCacheLimit = 50

type recommendationFingerprintInput struct {
	Feedback         []string
	Preferences      []string
	Interactions     []models.Interaction
	InteractionCount int
}

func recommendationFingerprint(preferences []string, interactions []models.Interaction, interactionCount int, feedbackValues ...[]string) (string, error) {
	feedback := []string(nil)
	if len(feedbackValues) > 0 { feedback = feedbackValues[0] }
	value, err := json.Marshal(recommendationFingerprintInput{
		Feedback:         feedback,
		Preferences:      preferences,
		Interactions:     interactions,
		InteractionCount: interactionCount,
	})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:]), nil
}

func recommendationCacheKey(userID int, recommendationType string) string {
	return recommendationCacheKeyForUser(strconv.Itoa(userID), recommendationType)
}

func recommendationCacheKeyForUser(userID, recommendationType string) string {
	return fmt.Sprintf("recommendations:calculated:%s:%s", userID, recommendationType)
}

func localRecommendationCacheKey(userID int, recommendationType, fingerprint string) string {
	return localRecommendationCacheKeyForUser(strconv.Itoa(userID), recommendationType, fingerprint)
}

func localRecommendationCacheKeyForUser(userID, recommendationType, fingerprint string) string {
	return fmt.Sprintf("user:%s:%s:%s", userID, recommendationType, fingerprint)
}

func (service *RecommendationService) saveRecommendationCache(ctx context.Context, userID, recommendationType, fingerprint string, response models.RecommendationResponse) {
	service.cache.Set(localRecommendationCacheKeyForUser(userID, recommendationType, fingerprint), response)
	if cacheStore, ok := service.store.(RecommendationCacheStore); ok {
		if err := cacheStore.SetCached(ctx, recommendationCacheKeyForUser(userID, recommendationType), CachedRecommendation{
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

func popularRecommendationResponse(userID int, popular []models.PopularContent) models.RecommendationResponse {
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

func recommendationStoreKey(userID int, recommendationType string) string {
	return recommendationStoreKeyForUser(strconv.Itoa(userID), recommendationType)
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

func (service *RecommendationService) filterRecommendations(ctx context.Context, userID int, ownerID, recommendationType string, feedback []models.RecommendationFeedback, response models.RecommendationResponse, limit int) (models.RecommendationResponse, error) {
	response = excludeRecommendationFeedback(response, recommendationType, feedback)
	return service.filterFriendRecommendations(ctx, userID, ownerID, recommendationType, response, limit)
}

func recommendationExcludedIDs(recommendationType string, feedback []models.RecommendationFeedback) []string {
	ids := make([]string, 0, len(feedback))
	for _, item := range feedback {
		if recommendationType == "friends" && item.ItemType != "user" { continue }
		if recommendationType == "music" && item.ItemType == "user" { continue }
		ids = append(ids, item.ItemID)
	}
	return ids
}

func excludeRecommendationFeedback(response models.RecommendationResponse, recommendationType string, feedback []models.RecommendationFeedback) models.RecommendationResponse {
	if len(feedback) == 0 || len(response.Recommendations) == 0 { return response }
	rejected := make(map[string]struct{}, len(feedback))
	for _, item := range feedback { rejected[item.ItemType+"\x00"+item.ItemID] = struct{}{} }
	filtered := make([]models.RecommendationItem, 0, len(response.Recommendations))
	for _, item := range response.Recommendations {
		category := recommendationType
		if category == "friends" { category = "user" } else if category == "music" { category = strings.ToLower(item.Type); if category != "artist" && category != "song" { category = "song" } } else if category == "all" {
			switch strings.ToLower(item.Type) {
			case "user", "friend", "friends": category = "user"
			default: category = "music"
			}
		}
		itemID := strings.TrimSpace(item.ItemKey)
		if itemID == "" && item.ItemID > 0 { itemID = strconv.Itoa(item.ItemID) }
		if _, exists := rejected[category+"\x00"+itemID]; exists { continue }
		filtered = append(filtered, item)
	}
	response.Recommendations = filtered
	return response
}

func (service *RecommendationService) filterFriendRecommendations(ctx context.Context, userID int, ownerID, recommendationType string, response models.RecommendationResponse, limit int) (models.RecommendationResponse, error) {
	if recommendationType != "friends" {
		return limitRecommendations(response, limit), nil
	}
	if limit == 0 {
		response.Recommendations = []models.RecommendationItem{}
		return response, nil
	}

	candidateIDs := make([]int, 0, len(response.Recommendations))
	seen := make(map[int]struct{}, len(response.Recommendations))
	for _, candidate := range response.Recommendations {
		if candidate.ItemID < 1 || candidate.ItemID == userID {
			continue
		}
		if _, exists := seen[candidate.ItemID]; exists {
			continue
		}
		seen[candidate.ItemID] = struct{}{}
		candidateIDs = append(candidateIDs, candidate.ItemID)
	}

	eligibleIDs := make(map[int]struct{}, len(candidateIDs))
	if len(candidateIDs) > 0 {
		repository, ok := service.profiles.(repositories.FriendRecommendationEligibilityRepository)
		if !ok {
			return models.RecommendationResponse{}, fmt.Errorf("friend recommendation eligibility repository is not configured")
		}
		var err error
		eligibleIDs, err = repository.FilterEligibleFriendCandidates(ctx, ownerID, candidateIDs)
		if err != nil {
			return models.RecommendationResponse{}, fmt.Errorf("validate friend recommendation candidates: %w", err)
		}
	}

	capacity := len(candidateIDs)
	if limit >= 0 && capacity > limit {
		capacity = limit
	}
	filtered := make([]models.RecommendationItem, 0, capacity)
	added := make(map[int]struct{}, capacity)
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

func (service *RecommendationService) RecordInteraction(ctx context.Context, userID int, interaction models.Interaction, limit int) (models.RecommendationResponse, error) {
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

func fallbackResponse(userID int, recommendationType string, limit int) models.RecommendationResponse {
	if recommendationType == "friends" {
		return models.RecommendationResponse{
			UserID:          userID,
			Recommendations: []models.RecommendationItem{},
			Model:           "fallback",
		}
	}
	if limit > 5 {
		limit = 5
	}
	recommendations := make([]models.RecommendationItem, 0, limit)
	base := userID * 1000
	if recommendationType == "friends" {
		base += 500000
	}
	for index := 1; index <= limit; index++ {
		recommendations = append(recommendations, models.RecommendationItem{
			ItemID: base + index,
			Score:  0,
			Reason: "Sugerencia temporal mientras el motor de recomendaciones no está disponible",
		})
	}
	return models.RecommendationResponse{
		UserID:          userID,
		Recommendations: recommendations,
		Model:           "fallback",
	}
}
