package services_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/meloop/social-service/client"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/services"
	"github.com/stretchr/testify/require"
)

type suggestionV1RepoFake struct {
	candidates []models.CandidateUser
	blocked    map[string]bool
	metadata   map[string]models.SuggestionCandidateMetadata
	mutual     map[string]int
	labels     map[string]string
}

func (f *suggestionV1RepoFake) GetEligibleCandidates(context.Context, string) ([]models.CandidateUser, error) {
	return f.candidates, nil
}

func (f *suggestionV1RepoFake) ExcludeBlocked(_ context.Context, _ string, candidateIDs []string) ([]string, error) {
	allowed := make([]string, 0, len(candidateIDs))
	for _, id := range candidateIDs {
		if !f.blocked[id] {
			allowed = append(allowed, id)
		}
	}
	return allowed, nil
}

func (f *suggestionV1RepoFake) GetMutualFriendsCount(_ context.Context, _ string, candidateIDs []string) (map[string]int, error) {
	result := make(map[string]int, len(candidateIDs))
	for _, id := range candidateIDs {
		result[id] = f.mutual[id]
	}
	return result, nil
}

func (f *suggestionV1RepoFake) GetSuggestionCandidateMetadata(_ context.Context, userIDs []string) (map[string]models.SuggestionCandidateMetadata, error) {
	result := make(map[string]models.SuggestionCandidateMetadata, len(userIDs))
	for _, id := range userIDs {
		if meta, ok := f.metadata[id]; ok {
			result[id] = meta
		}
	}
	return result, nil
}

func (f *suggestionV1RepoFake) ResolveMusicalLabels(_ context.Context, _ []string) (map[string]string, error) {
	if f.labels == nil {
		return map[string]string{}, nil
	}
	return f.labels, nil
}

type suggestionV1CompatRepoFake struct {
	profiles map[string]*models.UserMusicalData
}

func (f *suggestionV1CompatRepoFake) GetMusicalProfiles(_ context.Context, userAID, userBID string) (*models.UserMusicalData, *models.UserMusicalData, error) {
	return f.profile(userAID), f.profile(userBID), nil
}

func (f *suggestionV1CompatRepoFake) GetBatchMusicalProfiles(_ context.Context, userIDs []string) (map[string]*models.UserMusicalData, error) {
	result := make(map[string]*models.UserMusicalData, len(userIDs))
	for _, id := range userIDs {
		result[id] = f.profile(id)
	}
	return result, nil
}

func (f *suggestionV1CompatRepoFake) profile(id string) *models.UserMusicalData {
	if profile, ok := f.profiles[id]; ok && profile != nil {
		return profile
	}
	return &models.UserMusicalData{
		UserID:           id,
		Genres:           []string{},
		Artists:          []string{},
		Tracks:           []string{},
		InteractedTracks: []string{},
	}
}

func candidate(id string, active bool) models.CandidateUser {
	return models.CandidateUser{
		IDUsuario: id,
		Username:  "user-" + id,
		IsActive:  active,
	}
}

func requireV1Meta(t *testing.T, response *models.SuggestionV1Response, source string, emptyReason *string, generatedAt string) {
	t.Helper()
	require.Equal(t, source, response.Meta.Source)
	require.Equal(t, emptyReason, response.Meta.EmptyReason)
	require.Equal(t, generatedAt, response.Meta.GeneratedAt)
}

func requireAllowedReasonType(t *testing.T, reasonType string) {
	t.Helper()
	require.Contains(t, []string{
		models.SuggestionV1ReasonSharedArtists,
		models.SuggestionV1ReasonSharedGenres,
		models.SuggestionV1ReasonSharedSongs,
		models.SuggestionV1ReasonMutualFriends,
	}, reasonType)
}

func fixedSuggestionDate() time.Time {
	return time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
}

func TestSuggestionV1EmptyStates(t *testing.T) {
	t.Run("sin preferencias musicales, sin consultar ML", func(t *testing.T) {
		repo := &suggestionV1RepoFake{}
		compatRepo := &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
			"user-1": {UserID: "user-1"},
		}}
		recommender := &fakeFriendRecommender{err: client.ErrRecommendationUnavailable}
		service := services.NewSuggestionV1MLService(recommender, repo, compatRepo)

		response, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.NoError(t, err)
		require.Empty(t, response.Suggestions)
		require.Zero(t, recommender.calls)
		expected := models.SuggestionV1EmptyNoMusicPreferences
		requireV1Meta(t, response, models.SuggestionV1SourceLocal, &expected, "")
	})

	t.Run("sin candidatos suficientes", func(t *testing.T) {
		repo := &suggestionV1RepoFake{}
		compatRepo := &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
			"user-1": {UserID: "user-1", Genres: []string{"jazz"}},
		}}
		recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, fixedSuggestionDate())}
		service := services.NewSuggestionV1MLService(recommender, repo, compatRepo)

		response, err := service.GetSuggestions(context.Background(), "user-1", 10)
		require.NoError(t, err)
		require.Empty(t, response.Suggestions)
		require.Equal(t, 1, recommender.calls)
		expected := models.SuggestionV1EmptyNotEnoughCandidates
		requireV1Meta(t, response, models.SuggestionV1SourceML, &expected, "2026-11-28T10:00:00Z")
	})
}

func TestSuggestionV1AppliesFiltersBeforeLimit(t *testing.T) {
	repo := &suggestionV1RepoFake{
		candidates: []models.CandidateUser{
			candidate("a-suspended", true),
			candidate("b-blocked", true),
			candidate("c-inactive", false),
			candidate("user-1", true),
			candidate("c1", true),
			candidate("c2", true),
			candidate("c4", true),
			candidate("c9", true),
		},
		blocked: map[string]bool{"b-blocked": true},
		metadata: map[string]models.SuggestionCandidateMetadata{
			"a-suspended": {ID: "a-suspended", Suspended: true},
			"b-blocked":   {ID: "b-blocked"},
			"c-inactive":  {ID: "c-inactive"},
			"c1":          {ID: "c1", Username: "user-c1", AvatarURL: "https://cdn.test/c1.png"},
			"c2":          {ID: "c2", Username: "user-c2", AvatarURL: "https://cdn.test/c2.png"},
			"c4":          {ID: "c4", Username: "user-c4"},
			"c9":          {ID: "c9", Username: "user-c9"},
		},
		labels: map[string]string{"track-id": "Song One"},
	}
	compatRepo := &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
		"user-1":      {UserID: "user-1", Artists: []string{"radiohead"}, Tracks: []string{"track-id"}, Genres: []string{"indie"}},
		"a-suspended": {UserID: "a-suspended", Artists: []string{"radiohead"}},
		"b-blocked":   {UserID: "b-blocked", Artists: []string{"radiohead"}},
		"c-inactive":  {UserID: "c-inactive", Artists: []string{"radiohead"}},
		"c1":          {UserID: "c1", Artists: []string{"radiohead"}},
		"c2":          {UserID: "c2", Tracks: []string{"track-id"}},
		"c4":          {UserID: "c4", Genres: []string{"indie"}},
		"c9":          {UserID: "c9"},
	}}
	ids := []string{"a-suspended", "b-blocked", "c-inactive", "user-1", "c1", "c2", "c4", "c9"}
	items := make([]client.FriendRecommendation, 0, len(ids))
	for _, id := range ids {
		items = append(items, client.FriendRecommendation{UserID: id, Score: 0.5})
	}
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, fixedSuggestionDate(), items...)}
	service := services.NewSuggestionV1MLService(recommender, repo, compatRepo)

	response, err := service.GetSuggestions(context.Background(), "user-1", 2)
	require.NoError(t, err)
	require.Len(t, response.Suggestions, 2)
	requireV1Meta(t, response, models.SuggestionV1SourceML, nil, "2026-11-28T10:00:00Z")

	require.Equal(t, "c1", response.Suggestions[0].User.ID)
	require.Equal(t, "user-c1", response.Suggestions[0].User.Username)
	require.Equal(t, "https://cdn.test/c1.png", response.Suggestions[0].User.AvatarURL)
	require.Equal(t, 50, response.Suggestions[0].Compatibility)
	require.Equal(t, models.SuggestionV1ReasonSharedArtists, response.Suggestions[0].Reason.Type)
	require.Equal(t, []string{"radiohead"}, response.Suggestions[0].Reason.Items)
	requireAllowedReasonType(t, response.Suggestions[0].Reason.Type)

	require.Equal(t, "c2", response.Suggestions[1].User.ID)
	require.Equal(t, "https://cdn.test/c2.png", response.Suggestions[1].User.AvatarURL)
	require.Equal(t, models.SuggestionV1ReasonSharedSongs, response.Suggestions[1].Reason.Type)
	require.Equal(t, []string{"Song One"}, response.Suggestions[1].Reason.Items)
	requireAllowedReasonType(t, response.Suggestions[1].Reason.Type)

	for _, suggestion := range response.Suggestions {
		require.NotContains(t, []string{"a-suspended", "b-blocked", "c-inactive", "user-1", "c9"}, suggestion.User.ID)
		require.GreaterOrEqual(t, suggestion.Compatibility, 0)
		require.LessOrEqual(t, suggestion.Compatibility, 100)
		require.NotEmpty(t, suggestion.Reason.Items)
	}
}

func TestSuggestionV1MutualFriendsAndGenreReasons(t *testing.T) {
	repo := &suggestionV1RepoFake{
		candidates: []models.CandidateUser{candidate("c1", true), candidate("c2", true)},
		metadata: map[string]models.SuggestionCandidateMetadata{
			"c1": {ID: "c1", Username: "user-c1"},
			"c2": {ID: "c2", Username: "user-c2"},
		},
		mutual: map[string]int{"c1": 1},
	}
	compatRepo := &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
		"user-1": {UserID: "user-1", Genres: []string{"jazz"}},
		"c1":     {UserID: "c1"},
		"c2":     {UserID: "c2", Genres: []string{"jazz"}},
	}}
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, fixedSuggestionDate(),
		client.FriendRecommendation{UserID: "c1", Score: 0.5},
		client.FriendRecommendation{UserID: "c2", Score: 0.5},
	)}
	service := services.NewSuggestionV1MLService(recommender, repo, compatRepo)

	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Len(t, response.Suggestions, 2)

	byID := make(map[string]models.SuggestionV1, len(response.Suggestions))
	for _, suggestion := range response.Suggestions {
		byID[suggestion.User.ID] = suggestion
		requireAllowedReasonType(t, suggestion.Reason.Type)
	}

	require.Equal(t, models.SuggestionV1ReasonMutualFriends, byID["c1"].Reason.Type)
	require.Equal(t, "Tienen 1 amigo en común", byID["c1"].Reason.Text)
	require.Equal(t, []string{}, byID["c1"].Reason.Items)

	require.Equal(t, models.SuggestionV1ReasonSharedGenres, byID["c2"].Reason.Type)
	require.Equal(t, []string{"jazz"}, byID["c2"].Reason.Items)
}

func TestSuggestionV1OmitsOpaqueSpotifyIDs(t *testing.T) {
	const opaqueID = "3KkXRkHbMCARz0aVfEt68P"
	repo := &suggestionV1RepoFake{
		candidates: []models.CandidateUser{candidate("c1", true)},
		metadata:   map[string]models.SuggestionCandidateMetadata{"c1": {ID: "c1", Username: "user-c1"}},
	}
	compatRepo := &suggestionV1CompatRepoFake{profiles: map[string]*models.UserMusicalData{
		"user-1": {UserID: "user-1", Tracks: []string{opaqueID}},
		"c1":     {UserID: "c1", Tracks: []string{opaqueID}},
	}}
	recommender := &fakeFriendRecommender{result: mlResult(client.FriendRecommendationSourceML, fixedSuggestionDate(),
		client.FriendRecommendation{UserID: "c1", Score: 0.5, Reason: opaqueID},
	)}
	service := services.NewSuggestionV1MLService(recommender, repo, compatRepo)

	response, err := service.GetSuggestions(context.Background(), "user-1", 10)
	require.NoError(t, err)
	require.Empty(t, response.Suggestions)
	expected := models.SuggestionV1EmptyNotEnoughCandidates
	requireV1Meta(t, response, models.SuggestionV1SourceML, &expected, "2026-11-28T10:00:00Z")
	for _, suggestion := range response.Suggestions {
		require.NotContains(t, suggestion.Reason.Items, opaqueID)
	}
}

func TestSuggestionV1LimitIsRejectedWithoutSilentTruncation(t *testing.T) {
	recommender := &fakeFriendRecommender{}
	service := services.NewSuggestionV1MLService(recommender, &suggestionV1RepoFake{}, &suggestionV1CompatRepoFake{})

	_, err := service.GetSuggestions(context.Background(), "user-1", 51)
	require.ErrorIs(t, err, client.ErrInvalidRecommendationLimit)
	require.Zero(t, recommender.calls)

	_, err = service.GetSuggestions(context.Background(), "", 10)
	require.True(t, errors.Is(err, services.ErrInvalidUser))
}
