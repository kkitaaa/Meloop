package services

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/meloop/post-service/config"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
)

var ErrInvalidFeedMode = errors.New("modo de feed inválido: use 'personalized' o 'recent'")

type FeedService struct {
	repo             repositories.FeedRepository
	cache            repositories.FeedCache
	weights          config.FeedWeights
	candidatePoolMax int
	nowFunc          func() time.Time
}

func NewFeedService(repo repositories.FeedRepository, weights config.FeedWeights) *FeedService {
	return &FeedService{
		repo:             repo,
		weights:          weights,
		candidatePoolMax: 200,
		nowFunc:          time.Now,
	}
}

func (s *FeedService) SetCache(cache repositories.FeedCache) {
	s.cache = cache
}

func (s *FeedService) SetCandidatePoolMax(max int) {
	if max > 0 {
		s.candidatePoolMax = max
	}
}

func (s *FeedService) SetNowFunc(fn func() time.Time) {
	if fn != nil {
		s.nowFunc = fn
	}
}

func (s *FeedService) SetWeights(weights config.FeedWeights) {
	s.weights = weights
}

// GetFeed mantiene compatibilidad usando el modo personalizado por defecto (RF-26).
func (s *FeedService) GetFeed(userID string, page, limit int) ([]models.FeedPost, error) {
	return s.GetFeedWithMode(context.Background(), userID, page, limit, models.FeedModePersonalized)
}

// GetFeedWithMode retorna el feed personalizado (RF-26) por defecto o cronológico puro cuando mode=recent.
func (s *FeedService) GetFeedWithMode(ctx context.Context, userID string, page, limit int, mode string) ([]models.FeedPost, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}

	normalizedMode := strings.ToLower(strings.TrimSpace(mode))
	if normalizedMode == "" {
		normalizedMode = models.FeedModePersonalized
	}

	switch normalizedMode {
	case models.FeedModeRecent, models.FeedModePersonalized:
	default:
		return nil, ErrInvalidFeedMode
	}

	if s.cache != nil {
		if cached, hit := s.cache.GetFeedPage(ctx, userID, normalizedMode, page, limit); hit {
			return cached, nil
		}
	}

	offset := (page - 1) * limit

	if normalizedMode == models.FeedModeRecent {
		feed, err := s.repo.GetMainFeed(userID, limit, offset)
		if err != nil {
			return nil, err
		}
		if feed == nil {
			feed = []models.FeedPost{}
		}
		if s.cache != nil {
			s.cache.SetFeedPage(ctx, userID, normalizedMode, page, limit, feed)
		}
		return feed, nil
	}

	candidateLimit := s.candidatePoolMax
	if minRequired := page * limit * 3; minRequired > candidateLimit {
		candidateLimit = minRequired
	}

	candidates, err := s.repo.GetCandidatePosts(ctx, userID, candidateLimit)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return []models.FeedPost{}, nil
	}

	prefs, err := s.loadUserMusicPreferences(ctx, userID)
	if err != nil {
		prefs = models.UserMusicPreferences{}
	}

	authorIDs := collectUniqueAuthorIDs(candidates)
	socialRaw, err := s.repo.GetAuthorInteractionScores(ctx, userID, authorIDs)
	if err != nil {
		socialRaw = map[string]float64{}
	}

	ranked := s.rankCandidates(candidates, prefs, socialRaw)

	if offset >= len(ranked) {
		return []models.FeedPost{}, nil
	}
	end := offset + limit
	if end > len(ranked) {
		end = len(ranked)
	}

	pageSlice := ranked[offset:end]
	if s.cache != nil {
		s.cache.SetFeedPage(ctx, userID, normalizedMode, page, limit, pageSlice)
	}
	return pageSlice, nil
}

func (s *FeedService) loadUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, error) {
	if s.cache != nil {
		if cached, hit := s.cache.GetUserMusicPreferences(ctx, userID); hit {
			return cached, nil
		}
	}

	prefs, err := s.repo.GetUserMusicPreferences(ctx, userID)
	if err != nil {
		return models.UserMusicPreferences{}, err
	}

	if s.cache != nil {
		s.cache.SetUserMusicPreferences(ctx, userID, prefs)
	}
	return prefs, nil
}

// rankCandidates aplica la fórmula RF-26:
// score = w1*recencia + w2*popularidad + w3*afinidad_musical + w4*afinidad_social
func (s *FeedService) rankCandidates(
	candidates []models.FeedPost,
	prefs models.UserMusicPreferences,
	socialRaw map[string]float64,
) []models.FeedPost {
	now := s.nowFunc()

	rawPopularities := make([]float64, len(candidates))
	maxPopularity := 0.0

	for i, post := range candidates {
		likes := math.Max(0, float64(post.LikesCount))
		comments := math.Max(0, float64(post.CommentsCount))
		rawPop := math.Log1p(likes + 2.0*comments)
		rawPopularities[i] = rawPop
		if rawPop > maxPopularity {
			maxPopularity = rawPop
		}
	}

	maxSocial := 0.0
	for _, post := range candidates {
		if val := socialRaw[post.AuthorID]; val > maxSocial {
			maxSocial = val
		}
	}

	scored := make([]models.FeedPost, len(candidates))
	copy(scored, candidates)

	for i := range scored {
		hoursSinceCreation := now.Sub(scored[i].CreatedAt).Hours()
		if hoursSinceCreation < 0 {
			hoursSinceCreation = 0
		}
		recency := math.Exp(-hoursSinceCreation / 24.0)

		popularity := 0.0
		if maxPopularity > 0 {
			popularity = rawPopularities[i] / maxPopularity
		}

		musicAffinity := computeMusicAffinity(scored[i], prefs)

		socialAffinity := 0.0
		if maxSocial > 0 {
			socialAffinity = socialRaw[scored[i].AuthorID] / maxSocial
		}

		score := s.weights.Recency*recency +
			s.weights.Popularity*popularity +
			s.weights.MusicAffinity*musicAffinity +
			s.weights.SocialAffinity*socialAffinity

		scored[i].Score = math.Round(score*1e6) / 1e6
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if math.Abs(scored[i].Score-scored[j].Score) > 1e-9 {
			return scored[i].Score > scored[j].Score
		}
		if !scored[i].CreatedAt.Equal(scored[j].CreatedAt) {
			return scored[i].CreatedAt.After(scored[j].CreatedAt)
		}
		return scored[i].ID > scored[j].ID
	})

	return scored
}

// computeMusicAffinity retorna 1 si el artista, género o canción de la publicación coincide con las preferencias del usuario, 0 si no.
func computeMusicAffinity(post models.FeedPost, prefs models.UserMusicPreferences) float64 {
	postGenre := normalizeToken(post.SongGenre)
	postArtist := normalizeToken(post.SongArtist)
	postTitle := normalizeToken(post.SongTitle)
	postContent := normalizeToken(post.Content)
	postSpotifyID := normalizeToken(post.SongSpotifyID)
	postMusicID := ""
	if post.MusicID != nil {
		postMusicID = normalizeToken(*post.MusicID)
	}

	hasSong := postMusicID != "" || postSpotifyID != "" || postArtist != "" || postTitle != "" || postGenre != ""
	if !hasSong {
		return 0
	}

	for _, prefGenre := range prefs.Genres {
		g := normalizeToken(prefGenre)
		if g == "" {
			continue
		}
		if postGenre != "" && (postGenre == g || strings.Contains(postGenre, g) || strings.Contains(g, postGenre)) {
			return 1
		}
		// Respaldo cuando CANCION aún no tiene columna física 'genero'
		if postGenre == "" && (strings.Contains(postArtist, g) || strings.Contains(postTitle, g) || strings.Contains(postContent, g)) {
			return 1
		}
	}

	if postArtist != "" {
		for _, prefArtist := range prefs.Artists {
			a := normalizeToken(prefArtist)
			if a != "" && (postArtist == a || strings.Contains(postArtist, a) || strings.Contains(a, postArtist)) {
				return 1
			}
		}
	}

	for _, prefSong := range prefs.Songs {
		s := normalizeToken(prefSong)
		if s == "" {
			continue
		}
		if (postSpotifyID != "" && postSpotifyID == s) || (postMusicID != "" && postMusicID == s) {
			return 1
		}
	}

	return 0
}

func normalizeToken(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func collectUniqueAuthorIDs(posts []models.FeedPost) []string {
	seen := make(map[string]struct{}, len(posts))
	authors := make([]string, 0, len(posts))
	for _, post := range posts {
		if post.AuthorID == "" {
			continue
		}
		if _, exists := seen[post.AuthorID]; !exists {
			seen[post.AuthorID] = struct{}{}
			authors = append(authors, post.AuthorID)
		}
	}
	return authors
}
