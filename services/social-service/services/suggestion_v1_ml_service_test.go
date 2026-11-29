package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/meloop/social-service/client"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/services"
	"github.com/stretchr/testify/require"
)

type fakeFriendRecommender struct {
	result client.FriendRecommendationResult
	err    error
	calls  int
	lastID string
}

func (f *fakeFriendRecommender) GetFriendRecommendations(_ context.Context, userID string, _ int) (client.FriendRecommendationResult, error) {
	f.calls++
	f.lastID = userID
	return f.result, f.err
}

func mlTestRepo() *suggestionV1RepoFake {
	ids := []string{"c1", "c2", "inactive", "suspended", "blocked", "no-signal", "mixed", "text-only", "backup-user"}
	candidates := make([]models.CandidateUser, 0, len(ids))
	for _, id := range ids {
		candidates = append(candidates, candidate(id, id != "inactive"))
	}
	return &suggestionV1RepoFake{
		candidates: candidates,
		metadata: map[string]models.SuggestionCandidateMetadata{
			"c1":          {ID: "c1", Username: "c1", AvatarURL: "https://cdn.test/c1.png"},
			"c2":          {ID: "c2", Username: "c2"},
			"inactive":    {ID: "inactive", Username: "inactive"},
			"suspended":   {ID: "suspended", Username: "suspended", Suspended: true},
			"blocked":     {ID: "blocked", Username: "blocked"},
			"no-signal":   {ID: "no-signal", Username: "no-signal"},
			"mixed":       {ID: "mixed", Username: "mixed"},
			"text-only":   {ID: "text-only", Username: "text-only"},
			"backup-user": {ID: "backup-user", Username: "backup-user"},
		},
		blocked: map[string]bool{"blocked": true},
		labels:  map[string]string{"track-ml": "Song ML", "radiohead": "Radiohead"},
	}
}

func mlTestCompatRepo() *suggestionV1CompatRepoFake {
	return &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
		"user-1":      {UserID: "user-1", Artists: []string{"radiohead"}, Tracks: []string{"track-ml"}},
		"c1":          {UserID: "c1", Artists: []string{"radiohead"}},
		"c2":          {UserID: "c2", Tracks: []string{"track-ml"}},
		"mixed":       {UserID: "mixed", Artists: []string{"radiohead"}},
		"backup-user": {UserID: "backup-user", Artists: []string{"radiohead"}},
		"text-only":   {UserID: "text-only"},
	}}
}

func mlResult(source string, at time.Time, items ...client.FriendRecommendation) client.FriendRecommendationResult {
	return client.FriendRecommendationResult{
		UserID:          "user-1",
		Recommendations: items,
		Source:          source,
		GeneratedAt:     at,
	}
}

func TestSuggestionV1MLNormalResponse(t *testing.T) {
	at := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, at,
		client.FriendRecommendation{UserID: "c1", Score: 0.73, Reason: "Ambos escuchan a Radiohead"},
		client.FriendRecommendation{UserID: "c2", Score: 0.9, Reason: "Ambos escuchan Song ML"},
	)}
	service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())

	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Equal(t, 1, recommender.calls)
	require.Equal(t, "user-1", recommender.lastID)
	require.Equal(t, models.SuggestionV1SourceML, response.Meta.Source)
	require.Equal(t, "2026-11-28T10:00:00Z", response.Meta.GeneratedAt)
	require.Nil(t, response.Meta.EmptyReason)
	require.Len(t, response.Suggestions, 2)
	require.Equal(t, "c1", response.Suggestions[0].User.ID)
	require.Equal(t, "https://cdn.test/c1.png", response.Suggestions[0].User.AvatarURL)
	require.Equal(t, 73, response.Suggestions[0].Compatibility)
	require.Equal(t, models.SuggestionV1ReasonSharedArtists, response.Suggestions[0].Reason.Type)
	require.Equal(t, 90, response.Suggestions[1].Compatibility)
}

func TestSuggestionV1MLCacheHitUsesOriginalDate(t *testing.T) {
	at := time.Date(2026, 11, 20, 8, 30, 0, 0, time.UTC)
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, at,
		client.FriendRecommendation{UserID: "c1", Score: 0.99, Reason: "score cacheado"},
	)}
	// Recommendation Service ya resolvió caché; Social no crea otra caché.
	service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())

	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Equal(t, "2026-11-20T08:30:00Z", response.Meta.GeneratedAt)
	require.Equal(t, 99, response.Suggestions[0].Compatibility)
}

func TestSuggestionV1MLFallbackWithBackupKeepsDate(t *testing.T) {
	at := time.Date(2026, 11, 27, 9, 15, 0, 0, time.UTC)
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceFallback, at,
		client.FriendRecommendation{UserID: "backup-user", Score: 0.42, Reason: "respaldo"},
	)}
	service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())

	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Equal(t, models.SuggestionV1SourceFallback, response.Meta.Source)
	require.Equal(t, "2026-11-27T09:15:00Z", response.Meta.GeneratedAt)
	require.Len(t, response.Suggestions, 1)
	require.Equal(t, "backup-user", response.Suggestions[0].User.ID)
	require.Equal(t, 42, response.Suggestions[0].Compatibility)
}

func TestSuggestionV1MLFallbackWithoutBackup(t *testing.T) {
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceFallback, time.Time{})}
	service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())

	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Empty(t, response.Suggestions)
	require.Equal(t, models.SuggestionV1SourceFallback, response.Meta.Source)
	expected := models.SuggestionV1EmptyNotEnoughCandidates
	require.Equal(t, &expected, response.Meta.EmptyReason)
	// El fallback sin respaldo no informa calculated_at: no se inventa fecha.
	require.Empty(t, response.Meta.GeneratedAt)
}

func TestSuggestionV1MLRevalidatesCandidatesBeforeLimit(t *testing.T) {
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, time.Now().UTC(),
		client.FriendRecommendation{UserID: "blocked", Score: 0.99},
		client.FriendRecommendation{UserID: "suspended", Score: 0.98},
		client.FriendRecommendation{UserID: "user-1", Score: 0.97},
		client.FriendRecommendation{UserID: "no-signal", Score: 0.96},
		client.FriendRecommendation{UserID: "c1", Score: 0.7},
		client.FriendRecommendation{UserID: "text-only", Score: 0.65, Reason: "texto sin tipo estructurado"},
		client.FriendRecommendation{UserID: "mixed", Score: 0.6},
	)}
	service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())

	response, err := service.GetSuggestions(context.Background(), "user-1", 2)
	require.NoError(t, err)
	require.Len(t, response.Suggestions, 2)
	require.Equal(t, "c1", response.Suggestions[0].User.ID)
	require.Equal(t, "mixed", response.Suggestions[1].User.ID)
	for _, suggestion := range response.Suggestions {
		require.NotContains(t, []string{"blocked", "suspended", "user-1", "no-signal", "text-only"}, suggestion.User.ID)
		requireAllowedReasonType(t, suggestion.Reason.Type)
	}
}

func TestSuggestionV1MLCommunicationAndInvalidResponses(t *testing.T) {
	t.Run("error de comunicación", func(t *testing.T) {
		recommender := &fakeFriendRecommender{err: client.ErrRecommendationUnavailable}
		service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())
		_, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.ErrorIs(t, err, client.ErrRecommendationUnavailable)
	})

	t.Run("respuesta inválida", func(t *testing.T) {
		recommender := &fakeFriendRecommender{err: client.ErrInvalidRecommendationResponse}
		service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())
		_, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.ErrorIs(t, err, client.ErrInvalidRecommendationResponse)
	})

	t.Run("error de repositorio no se convierte en estado vacío", func(t *testing.T) {
		repo := mlTestRepo()
		repo.blocked = nil
		recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, time.Now().UTC(),
			client.FriendRecommendation{UserID: "c1", Score: 0.7},
		)}
		service := services.NewSuggestionV1MLService(recommender, repo, mlTestCompatRepo())
		response, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.NoError(t, err)
		require.Len(t, response.Suggestions, 1)
	})

	t.Run("sin preferencias musicales del usuario", func(t *testing.T) {
		recommender := &fakeFriendRecommender{err: client.ErrRecommendationUnavailable}
		compat := &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
			"user-1": {UserID: "user-1"},
			"c1":     {UserID: "c1", Artists: []string{"radiohead"}},
		}}
		service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), compat)
		response, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.NoError(t, err)
		require.Empty(t, response.Suggestions)
		require.Zero(t, recommender.calls)
		expected := models.SuggestionV1EmptyNoMusicPreferences
		require.Equal(t, &expected, response.Meta.EmptyReason)
		require.Equal(t, models.SuggestionV1SourceLocal, response.Meta.Source)
	})

	t.Run("origen desconocido no se clasifica como ML", func(t *testing.T) {
		recommender := &fakeFriendRecommender{result: mlResult("desconocido", time.Now().UTC(),
			client.FriendRecommendation{UserID: "c1", Score: 0.7},
		)}
		service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())
		_, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.ErrorIs(t, err, client.ErrInvalidRecommendationResponse)
	})
}

func TestSuggestionV1MLNormalizesCompatibility(t *testing.T) {
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, time.Now().UTC(),
		client.FriendRecommendation{UserID: "c1", Score: -1},
	)}
	service := services.NewSuggestionV1MLService(recommender, mlTestRepo(), mlTestCompatRepo())
	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Len(t, response.Suggestions, 1)
	require.GreaterOrEqual(t, response.Suggestions[0].Compatibility, 0)
	require.LessOrEqual(t, response.Suggestions[0].Compatibility, 100)
}
