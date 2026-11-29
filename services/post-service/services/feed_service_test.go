package services_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/config"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/services"
)

type stubFeedRepo struct {
	candidates    []models.FeedPost
	recentFeed    []models.FeedPost
	preferences   models.UserMusicPreferences
	socialScores  map[string]float64
	candidateHits int
}

func (r *stubFeedRepo) GetMainFeed(_ string, limit, offset int) ([]models.FeedPost, error) {
	if offset >= len(r.recentFeed) {
		return []models.FeedPost{}, nil
	}
	end := offset + limit
	if end > len(r.recentFeed) {
		end = len(r.recentFeed)
	}
	return r.recentFeed[offset:end], nil
}

func (r *stubFeedRepo) GetCandidatePosts(_ context.Context, _ string, _ int) ([]models.FeedPost, error) {
	r.candidateHits++
	return r.candidates, nil
}

func (r *stubFeedRepo) GetUserMusicPreferences(_ context.Context, _ string) (models.UserMusicPreferences, error) {
	return r.preferences, nil
}

func (r *stubFeedRepo) GetAuthorInteractionScores(_ context.Context, _ string, _ []string) (map[string]float64, error) {
	return r.socialScores, nil
}

type memoryFeedCache struct {
	pages map[string][]models.FeedPost
	prefs map[string]models.UserMusicPreferences
}

func newMemoryFeedCache() *memoryFeedCache {
	return &memoryFeedCache{
		pages: make(map[string][]models.FeedPost),
		prefs: make(map[string]models.UserMusicPreferences),
	}
}

func (m *memoryFeedCache) GetFeedPage(_ context.Context, userID, mode string, page, limit int) ([]models.FeedPost, bool) {
	key := fmt.Sprintf("%s:%s:%d:%d", userID, mode, page, limit)
	val, ok := m.pages[key]
	return val, ok
}

func (m *memoryFeedCache) SetFeedPage(_ context.Context, userID, mode string, page, limit int, posts []models.FeedPost) {
	key := fmt.Sprintf("%s:%s:%d:%d", userID, mode, page, limit)
	m.pages[key] = posts
}

func (m *memoryFeedCache) GetUserMusicPreferences(_ context.Context, userID string) (models.UserMusicPreferences, bool) {
	val, ok := m.prefs[userID]
	return val, ok
}

func (m *memoryFeedCache) SetUserMusicPreferences(_ context.Context, userID string, prefs models.UserMusicPreferences) {
	m.prefs[userID] = prefs
}

func (m *memoryFeedCache) InvalidateUserFeed(_ context.Context, _ string) {
	m.pages = make(map[string][]models.FeedPost)
}

func TestConfigLoadsExternalFeedWeights(t *testing.T) {
	weightsPath := filepath.Join("..", "config", "feed_weights.json")
	t.Setenv("FEED_WEIGHTS_FILE", weightsPath)

	cfg := config.Load()
	if math.Abs(cfg.FeedWeights.Recency-0.35) > 1e-9 ||
		math.Abs(cfg.FeedWeights.Popularity-0.25) > 1e-9 ||
		math.Abs(cfg.FeedWeights.MusicAffinity-0.25) > 1e-9 ||
		math.Abs(cfg.FeedWeights.SocialAffinity-0.15) > 1e-9 {
		t.Fatalf("pesos cargados inesperados: %+v", cfg.FeedWeights)
	}

	t.Setenv("FEED_WEIGHT_MUSIC_AFFINITY", "0.40")
	cfgOverride := config.Load()
	if math.Abs(cfgOverride.FeedWeights.MusicAffinity-0.40) > 1e-9 {
		t.Fatalf("esperado w3=0.40 desde env, obtenido %v", cfgOverride.FeedWeights.MusicAffinity)
	}
}

func TestFeedPersonalization_RockPreferenceRanksRockPostFirstAndRecentModeChronological(t *testing.T) {
	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)

	popMusicID := "song-pop-1"
	rockMusicID := "song-rock-1"
	jazzMusicID := "song-jazz-1"

	// Publicación 1: más reciente (hace 30 min), género Pop (sin afinidad con "rock")
	popPost := models.FeedPost{
		ID:             "post-pop",
		Content:        "Nuevo tema pop del verano",
		MusicID:        &popMusicID,
		SongTitle:      "Neon Lights",
		SongArtist:     "Pop Star",
		SongGenre:      "pop",
		CreatedAt:      now.Add(-30 * time.Minute),
		AuthorID:       "author-pop",
		AuthorUsername: "pop_lover",
		LikesCount:     4,
		CommentsCount:  1,
	}

	// Publicación 2: hace 2 horas, género Rock (coincide con preferencia "rock" del usuario)
	rockPost := models.FeedPost{
		ID:             "post-rock",
		Content:        "Clásico de rock alternativo en vivo",
		MusicID:        &rockMusicID,
		SongTitle:      "Echoes of Thunder",
		SongArtist:     "The Riffers",
		SongGenre:      "rock",
		CreatedAt:      now.Add(-2 * time.Hour),
		AuthorID:       "author-rock",
		AuthorUsername: "rock_fan",
		LikesCount:     5,
		CommentsCount:  2,
	}

	// Publicación 3: hace 6 horas, género Jazz con más likes pero sin afinidad musical ni social
	jazzPost := models.FeedPost{
		ID:             "post-jazz",
		Content:        "Sesión nocturna de saxofón",
		MusicID:        &jazzMusicID,
		SongTitle:      "Blue Midnight",
		SongArtist:     "Miles Trio",
		SongGenre:      "jazz",
		CreatedAt:      now.Add(-6 * time.Hour),
		AuthorID:       "author-jazz",
		AuthorUsername: "jazz_cat",
		LikesCount:     10,
		CommentsCount:  2,
	}

	repo := &stubFeedRepo{
		candidates: []models.FeedPost{popPost, rockPost, jazzPost},
		recentFeed: []models.FeedPost{popPost, rockPost, jazzPost},
		preferences: models.UserMusicPreferences{
			Genres: []string{"rock"},
		},
		socialScores: map[string]float64{
			"author-rock": 3.0,
		},
	}

	weights := config.FeedWeights{
		Recency:        0.35,
		Popularity:     0.25,
		MusicAffinity:  0.25,
		SocialAffinity: 0.15,
	}

	cache := newMemoryFeedCache()
	svc := services.NewFeedService(repo, weights)
	svc.SetNowFunc(func() time.Time { return now })
	svc.SetCache(cache)

	// 1. Modo personalizado por defecto: usuario con preferencia "rock" ve primero el post de rock
	start := time.Now()
	personalized, err := svc.GetFeedWithMode(context.Background(), "user-rock-1", 1, 10, "")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("error inesperado en GetFeedWithMode: %v", err)
	}
	if len(personalized) != 3 {
		t.Fatalf("se esperaban 3 publicaciones, se obtuvieron %d", len(personalized))
	}
	if personalized[0].ID != "post-rock" {
		t.Fatalf("se esperaba 'post-rock' primero, obtenido '%s' (scores: %+v)", personalized[0].ID, personalized)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("latencia excedió el umbral esperado: %v", elapsed)
	}

	// 2. Segunda lectura usa caché sin reconsultar candidatos en BD
	_, err = svc.GetFeedWithMode(context.Background(), "user-rock-1", 1, 10, models.FeedModePersonalized)
	if err != nil {
		t.Fatalf("error inesperado en segunda lectura cacheada: %v", err)
	}
	if repo.candidateHits != 1 {
		t.Fatalf("se esperaba 1 consulta a BD y hit en caché, hubo %d consultas", repo.candidateHits)
	}

	// 3. Parámetro ?mode=recent devuelve orden puramente cronológico (popPost primero)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	controller := controllers.NewFeedController(svc)
	router.GET("/v1/feed", controller.GetMainFeed)

	req := httptest.NewRequest(http.MethodGet, "/v1/feed?mode=recent&page=1&limit=10", nil)
	req.Header.Set("X-User-ID", "user-rock-1")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status HTTP inesperado: %d (%s)", rec.Code, rec.Body.String())
	}

	var payload struct {
		Mode string            `json:"mode"`
		Data []models.FeedPost `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("error decodificando respuesta JSON: %v", err)
	}
	if payload.Mode != models.FeedModeRecent || len(payload.Data) == 0 || payload.Data[0].ID != "post-pop" {
		t.Fatalf("en mode=recent se esperaba 'post-pop' primero, obtenido: %+v", payload)
	}
}
