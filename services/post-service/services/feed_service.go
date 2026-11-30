package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/meloop/post-service/config"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/redis/go-redis/v9"
)

const (
	feedSnapshotTTL   = 2 * time.Minute
	maxFeedPageSize   = 50
	maxFeedCandidates = 200
)

var (
	ErrFeedSnapshotExpired     = errors.New("el cursor del feed expiró; inicia una nueva consulta")
	ErrFeedSnapshotUnavailable = errors.New("la instantánea del feed no está disponible temporalmente")
	ErrInvalidFeedMode         = errors.New("modo de feed inválido: usa 'personalized' o 'recent'")
	ErrInvalidFeedCursor       = errors.New("el cursor del feed no es válido")
	ErrInvalidFeedLimit        = errors.New("limit debe ser un entero entre 1 y 50")
	ErrInvalidFeedIdentity     = errors.New("la identidad del feed no es válida o no coincide con la sesión")
	ErrSuspendedFeedAccount    = errors.New("la cuenta está suspendida")
)

type FeedIdentityVerifier interface {
	AuthenticatedUserID(ctx context.Context, authorization string) (string, error)
}

type FeedRecommendation struct {
	PostID string
	Score  float64
}

type FeedRecommendationProvider interface {
	GetPostRecommendations(ctx context.Context, userID string, limit int) ([]FeedRecommendation, error)
}

type FeedPage struct {
	Posts      []repositories.Post
	NextCursor string
}

type feedCursor struct {
	SnapshotID string `json:"snapshot_id"`
	Offset     int    `json:"offset"`
	Mode       string `json:"mode,omitempty"`
}

type localFeedSnapshot struct {
	snapshot models.FeedSnapshot
	expires  time.Time
}

type FeedService struct {
	repo             repositories.FeedRepository
	snapshots        repositories.FeedSnapshotStore
	blockFilter      FeedBlockFilter
	recommendations  FeedRecommendationProvider
	weights          config.FeedWeights
	candidatePoolMax int
	localMu          sync.Mutex
	localSnapshots   map[string]localFeedSnapshot
}

func NewFeedService(
	repo repositories.FeedRepository,
	snapshots repositories.FeedSnapshotStore,
	blockedUsers BlockedUsersProvider,
	recommendations FeedRecommendationProvider,
) *FeedService {
	return &FeedService{
		repo:             repo,
		snapshots:        snapshots,
		blockFilter:      blockFilter,
		recommendations:  recommendations,
		localSnapshots:   make(map[string]localFeedSnapshot),
		weights:          config.FeedWeights{Recency: 0.35, Popularity: 0.25, MusicAffinity: 0.25, SocialAffinity: 0.15},
		candidatePoolMax: maxFeedCandidates,
	}
}

func (s *FeedService) SetCandidatePoolMax(limit int) {
	if limit > 0 && limit <= maxFeedCandidates {
		s.candidatePoolMax = limit
	}
}

func (s *FeedService) SetWeights(weights config.FeedWeights) {
	values := []float64{weights.Recency, weights.Popularity, weights.MusicAffinity, weights.SocialAffinity}
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return
		}
	}
	total := weights.Recency + weights.Popularity + weights.MusicAffinity + weights.SocialAffinity
	if total <= 0 || math.IsInf(total, 0) || math.IsNaN(total) {
		return
	}
	weights.Recency /= total
	weights.Popularity /= total
	weights.MusicAffinity /= total
	weights.SocialAffinity /= total
	s.weights = weights
}

func (s *FeedService) GetFeed(ctx context.Context, userID string, limit int, cursor string) (FeedPage, error) {
	return s.GetFeedWithMode(ctx, userID, limit, cursor, models.FeedModePersonalized)
}

func (s *FeedService) GetFeedWithMode(ctx context.Context, userID string, limit int, cursor, mode string) (FeedPage, error) {
	if limit < 1 || limit > maxFeedPageSize {
		return FeedPage{}, ErrInvalidFeedLimit
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = models.FeedModePersonalized
	}
	if mode != models.FeedModePersonalized && mode != models.FeedModeRecent {
		return FeedPage{}, ErrInvalidFeedMode
	}
	if userID == "" {
		return FeedPage{}, errors.New("el usuario es obligatorio")
	}
	if s.blockedUsers == nil {
		return FeedPage{}, errors.New("blocked users provider is not configured")
	}
	var snapshot models.FeedSnapshot
	var err error
	offset := 0
	if cursor == "" {
		snapshot, err = s.createSnapshot(ctx, userID, mode)
		if err != nil {
			return FeedPage{}, err
		}
	} else {
		decoded, err := decodeFeedCursor(cursor)
		if err != nil {
			return FeedPage{}, err
		}
		snapshot, err = s.getSnapshot(ctx, userID, mode)
		if err != nil {
			return FeedPage{}, err
		}
		if snapshot.ID != decoded.SnapshotID || decoded.Mode != mode {
			return FeedPage{}, ErrFeedSnapshotExpired
		}
		offset = decoded.Offset
		if offset < 0 || offset > len(snapshot.PostIDs) {
			return FeedPage{}, ErrInvalidFeedCursor
		}
	}

	if offset == len(snapshot.PostIDs) {
		return FeedPage{Posts: []repositories.Post{}}, nil
	}

	remainingIDs := snapshot.PostIDs[offset:]
	if len(remainingIDs) > maxFeedCandidates {
		return FeedPage{}, ErrInvalidFeedCursor
	}
	pageIDs := remainingIDs
	blockedAuthorIDs, err := s.blockedUsers.BlockedWith(ctx, userID, nil)
	if err != nil {
		return FeedPage{}, fmt.Errorf("get blocked feed authors: %w", err)
	}
	posts, err := s.repo.GetPostsByIDs(ctx, userID, pageIDs, blockedAuthorIDs)
	if err != nil {
		return FeedPage{}, err
	}
	blocked := blockedUserSet(blockedAuthorIDs)
	filteredPosts := make([]repositories.Post, 0, len(posts))
	for _, post := range posts {
		if _, isBlocked := blocked[post.AuthorID]; !isBlocked {
			filteredPosts = append(filteredPosts, post)
		}
	}

	posts, nextOffset := selectFeedPage(snapshot.PostIDs, offset, limit, filteredPosts)

	page := FeedPage{Posts: posts}
	if nextOffset < len(snapshot.PostIDs) {
		page.NextCursor, err = encodeFeedCursor(feedCursor{SnapshotID: snapshot.ID, Offset: nextOffset, Mode: mode})
		if err != nil {
			return FeedPage{}, fmt.Errorf("codificar cursor del feed: %w", err)
		}
	}
	return page, nil
}

func (s *FeedService) createSnapshot(ctx context.Context, userID, mode string) (models.FeedSnapshot, error) {
	var recommendations []FeedRecommendation
	recommendationScores := make(map[string]float64)
	recommendedIDs := []string{}
	if mode == models.FeedModePersonalized && s.recommendations != nil {
		items, err := s.recommendations.GetPostRecommendations(ctx, userID, s.candidatePoolMax)
		if err != nil {
			slog.Warn("feed_recommendations_unavailable", "user_id", userID, "error", err)
		} else {
			if len(items) > s.candidatePoolMax {
				items = items[:s.candidatePoolMax]
			}
			recommendations = items
			for _, item := range recommendations {
				if item.PostID == "" {
					continue
				}
				if previousScore, exists := recommendationScores[item.PostID]; exists {
					if item.Score > previousScore {
						recommendationScores[item.PostID] = item.Score
					}
				} else {
					recommendedIDs = append(recommendedIDs, item.PostID)
					recommendationScores[item.PostID] = item.Score
				}
			}
		}
	}

		candidates, err := s.repo.ListCandidates(ctx, userID, recommendedIDs, s.candidatePoolMax)
	if err != nil {
		return models.FeedSnapshot{}, err
	}
	blocked := blockedUserSet(blockedAuthorIDs)
	filteredCandidates := make([]repositories.FeedCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if _, isBlocked := blocked[candidate.AuthorID]; !isBlocked {
			filteredCandidates = append(filteredCandidates, candidate)
		}
	}
		candidates = filterCandidates(candidates, allowedAuthors)
		if mode == models.FeedModeRecent {
			sort.SliceStable(candidates, func(i, j int) bool {
				if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
					return candidates[i].CreatedAt.After(candidates[j].CreatedAt)
				}
				return candidates[i].ID < candidates[j].ID
			})
		} else {
			preferences := models.UserMusicPreferences{}
			interactionScores := map[string]float64{}
			if personalizationRepo, ok := s.repo.(repositories.FeedPersonalizationRepository); ok {
				authorIDs := make([]string, 0, len(candidates))
				for _, candidate := range candidates {
					authorIDs = append(authorIDs, candidate.AuthorID)
				}
				var wg sync.WaitGroup
				wg.Add(2)
				go func() {
					defer wg.Done()
					value, err := personalizationRepo.GetUserMusicPreferences(ctx, userID)
					if err != nil {
						slog.Warn("feed_music_preferences_unavailable", "user_id", userID, "error", err)
						return
					}
					preferences = value
				}()
				go func() {
					defer wg.Done()
					value, err := personalizationRepo.GetAuthorInteractionScores(ctx, userID, authorIDs)
					if err != nil {
						slog.Warn("feed_social_affinity_unavailable", "user_id", userID, "error", err)
						return
					}
					interactionScores = value
				}()
				wg.Wait()
		}
		maxPopularity := 0.0
		maxSocial := 0.0
		for _, candidate := range candidates {
			popularity := math.Log1p(float64(candidate.LikesCount + 2*candidate.CommentsCount))
			if popularity > maxPopularity {
				maxPopularity = popularity
			}
		}
		for _, score := range interactionScores {
			value := math.Log1p(score)
			if value > maxSocial {
				maxSocial = value
			}
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			left := personalizedFeedScore(candidates[i], recommendationScores[candidates[i].ID], preferences, interactionScores, maxPopularity, maxSocial, s.weights)
			right := personalizedFeedScore(candidates[j], recommendationScores[candidates[j].ID], preferences, interactionScores, maxPopularity, maxSocial, s.weights)
			if left != right {
				return left > right
			}
			if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
				return candidates[i].CreatedAt.After(candidates[j].CreatedAt)
			}
			return candidates[i].ID < candidates[j].ID
		})
	}
	if len(candidates) > s.candidatePoolMax {
		candidates = candidates[:s.candidatePoolMax]
	}

	postIDs := make([]string, 0, len(candidates))
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		if candidate.ID == "" {
			continue
		}
		if _, exists := seen[candidate.ID]; exists {
			continue
		}
		seen[candidate.ID] = struct{}{}
		postIDs = append(postIDs, candidate.ID)
	}

	snapshot := models.FeedSnapshot{ID: uuid.NewString(), PostIDs: postIDs}
	key := feedSnapshotKey(userID, mode)
	s.rememberSnapshot(key, snapshot)
	if s.snapshots != nil {
		if err := s.snapshots.Set(ctx, key, snapshot, feedSnapshotTTL); err != nil {
			slog.Warn("feed_snapshot_redis_write_failed", "user_id", userID, "error", err)
			// Redis is best-effort; the snapshot is already available in the local cache.
		}
	}
	return snapshot, nil
}

func (s *FeedService) allowedAuthors(ctx context.Context, userID string, posts []repositories.Post) (map[string]struct{}, error) {
	authorIDs := make([]string, 0, len(posts))
	seen := make(map[string]struct{}, len(posts))
	for _, post := range posts {
		if post.AuthorID == "" {
			continue
		}
		if _, exists := seen[post.AuthorID]; exists {
			continue
		}
		seen[post.AuthorID] = struct{}{}
		authorIDs = append(authorIDs, post.AuthorID)
	}
	if len(authorIDs) == 0 {
		return map[string]struct{}{}, nil
	}
	var allowed []string
	var err error
	if s.blockFilter == nil {
		err = errors.New("social-service block filter is not configured")
	} else {
		allowed, err = s.blockFilter.ExcludeBlocked(ctx, userID, authorIDs)
	}
	if err != nil {
		slog.Error("feed_social_block_filter_failed", "user_id", userID, "error", err)
		allowed, err = s.repo.ExcludeBlockedAuthors(ctx, userID, authorIDs)
		if err != nil {
			return nil, fmt.Errorf("social-service and PostgreSQL block filtering failed: %w", err)
		}
		slog.Warn("feed_postgres_block_filter_fallback", "user_id", userID, "author_count", len(authorIDs))
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, authorID := range allowed {
		allowedSet[authorID] = struct{}{}
	}
	return allowedSet, nil
}

func (s *FeedService) getSnapshot(ctx context.Context, userID, mode string) (models.FeedSnapshot, error) {
	key := feedSnapshotKey(userID, mode)
	if s.snapshots != nil {
		snapshot, err := s.snapshots.Get(ctx, key)
		if err == nil {
			if snapshot.ID != snapshotID {
				return models.FeedSnapshot{}, ErrFeedSnapshotExpired
			}
			s.rememberSnapshot(key, snapshot)
			return snapshot, nil
		}
		if !errors.Is(err, redis.Nil) {
			slog.Warn("feed_snapshot_redis_read_failed", "user_id", userID, "error", err)
		}
		if localSnapshot, found := s.localSnapshot(key); found {
			return localSnapshot, nil
		}
		if errors.Is(err, redis.Nil) {
			return models.FeedSnapshot{}, ErrFeedSnapshotExpired
		}
		return models.FeedSnapshot{}, fmt.Errorf("%w: no local snapshot is available", ErrFeedSnapshotExpired)
	}
	if snapshot, found := s.localSnapshot(key); found {
		return snapshot, nil
	}
	return models.FeedSnapshot{}, ErrFeedSnapshotExpired
}

func (s *FeedService) rememberSnapshot(key string, snapshot models.FeedSnapshot) {
	s.localMu.Lock()
	defer s.localMu.Unlock()
	now := time.Now()
	if cached, exists := s.localSnapshots[key]; exists &&
		cached.snapshot.ID == snapshot.ID && now.Before(cached.expires) {
		return
	}
	for existingKey, cached := range s.localSnapshots {
		if !now.Before(cached.expires) {
			delete(s.localSnapshots, existingKey)
		}
	}
	if len(s.localSnapshots) >= 5000 {
		for existingKey := range s.localSnapshots {
			delete(s.localSnapshots, existingKey)
			break
		}
	}
	s.localSnapshots[key] = localFeedSnapshot{snapshot: snapshot, expires: now.Add(feedSnapshotTTL)}
}

func (s *FeedService) localSnapshot(key string) (models.FeedSnapshot, bool) {
	s.localMu.Lock()
	defer s.localMu.Unlock()
	cached, exists := s.localSnapshots[key]
	if !exists {
		return models.FeedSnapshot{}, false
	}
	if time.Now().After(cached.expires) {
		delete(s.localSnapshots, key)
		return models.FeedSnapshot{}, false
	}
	return cached.snapshot, true
}

func personalizedFeedScore(candidate repositories.FeedCandidate, recommendationScore float64, preferences models.UserMusicPreferences, socialScores map[string]float64, maxPopularity, maxSocial float64, weights config.FeedWeights) float64 {
	ageHours := time.Since(candidate.CreatedAt).Hours()
	if ageHours < 0 {
		ageHours = 0
	}
	if ageHours > 7*24 {
		ageHours = 7 * 24
	}
	recency := 1 - ageHours/(7*24)
	popularity := math.Log1p(float64(candidate.LikesCount + 2*candidate.CommentsCount))
	if maxPopularity > 0 {
		popularity /= maxPopularity
	}
	musicAffinity := 0.0
	if candidate.MusicID != nil && containsFold(preferences.Songs, *candidate.MusicID) || containsFold(preferences.Songs, candidate.MusicSpotifyID) {
		musicAffinity = 1
	} else if containsFold(preferences.Artists, candidate.MusicArtist) || containsPhrase(preferences.Genres, candidate.MusicArtist+" "+candidate.Content) {
		musicAffinity = 1
	}
	recommendationAffinity := clamp01(recommendationScore)
	if musicAffinity < recommendationAffinity {
		musicAffinity = recommendationAffinity
	}
	socialAffinity := math.Log1p(socialScores[candidate.AuthorID])
	if maxSocial > 0 {
		socialAffinity /= maxSocial
	}
	return weights.Recency*recency + weights.Popularity*popularity + weights.MusicAffinity*musicAffinity + weights.SocialAffinity*socialAffinity + recommendationAffinity*0.5
}

func containsFold(values []string, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, item := range values {
		if strings.EqualFold(strings.TrimSpace(item), value) {
			return true
		}
	}
	return false
}

func containsPhrase(values []string, text string) bool {
	text = strings.ToLower(text)
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if len(value) >= 2 && strings.Contains(text, value) {
			return true
		}
	}
	return false
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func selectFeedPage(
	snapshotIDs []string,
	offset, limit int,
	posts []repositories.Post,
) ([]repositories.Post, int) {
	byID := make(map[string]repositories.Post, len(posts))
	for _, post := range posts {
		byID[post.ID] = post
	}
	ordered := make([]repositories.Post, 0, limit)
	nextOffset := offset
	for index := offset; index < len(snapshotIDs); index++ {
		nextOffset = index + 1
		id := snapshotIDs[index]
		if post, ok := byID[id]; ok {
			ordered = append(ordered, post)
			if len(ordered) == limit {
				break
			}
		}
	}
	return ordered, nextOffset
}

func feedSnapshotKey(userID, mode string) string {
	return "feed:" + mode + ":" + userID
}

func ValidateFeedUserID(userID string) bool {
	if userID == "" || len(userID) > 64 || strings.TrimSpace(userID) != userID {
		return false
	}
	for _, char := range userID {
		if char < 0x20 || char == 0x7f {
			return false
		}
	}
	return true
}

func encodeFeedCursor(cursor feedCursor) (string, error) {
	if cursor.Mode == "" {
		cursor.Mode = models.FeedModePersonalized
	}
	encoded, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func decodeFeedCursor(value string) (feedCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return feedCursor{}, ErrInvalidFeedCursor
	}
	var cursor feedCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.SnapshotID == "" || cursor.Offset < 0 {
		return feedCursor{}, ErrInvalidFeedCursor
	}
	if cursor.Mode == "" {
		cursor.Mode = models.FeedModePersonalized
	}
	return cursor, nil
}

func parseRecommendationUserID(userID string) (int, bool) {
	id, err := strconv.Atoi(userID)
	return id, err == nil && id > 0
}
