package services

import (
	"context"
	"strings"
	"time"

	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/repositories"
)

// SuggestionV1Repository reúne exactamente las operaciones locales que necesita
// el contrato versionado. No extiende FriendshipRepository para no romper los
// fakes existentes ni el comportamiento de las rutas legacy.
type SuggestionV1Repository interface {
	GetEligibleCandidates(ctx context.Context, userID string) ([]models.CandidateUser, error)
	ExcludeBlocked(ctx context.Context, userID string, candidateIDs []string) ([]string, error)
	GetMutualFriendsCount(ctx context.Context, userID string, candidateIDs []string) (map[string]int, error)
	GetSuggestionCandidateMetadata(ctx context.Context, userIDs []string) (map[string]models.SuggestionCandidateMetadata, error)
	ResolveMusicalLabels(ctx context.Context, values []string) (map[string]string, error)
}

// SuggestionV1Service implementa el endpoint GET /v1/social/suggestions con
// origen local provisional. No consulta ML ni aplica el fallback de REI-06.
type SuggestionV1Service interface {
	GetSuggestions(ctx context.Context, userID string, limit int) (*models.SuggestionV1Response, error)
}

type suggestionV1Service struct {
	repo       SuggestionV1Repository
	compatRepo repositories.CompatibilityRepository
	now        func() time.Time
}

func NewSuggestionV1Service(repo SuggestionV1Repository, compatRepo repositories.CompatibilityRepository, clock ...func() time.Time) SuggestionV1Service {
	now := func() time.Time { return time.Now().UTC() }
	if len(clock) > 0 && clock[0] != nil {
		now = clock[0]
	}
	return &suggestionV1Service{repo: repo, compatRepo: compatRepo, now: now}
}

func (s *suggestionV1Service) GetSuggestions(ctx context.Context, userID string, limit int) (*models.SuggestionV1Response, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidUser
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}

	candidates, err := s.repo.GetEligibleCandidates(ctx, userID)
	if err != nil {
		return nil, mapRepositoryError(err)
	}

	candidateIDs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		id := strings.TrimSpace(candidate.IDUsuario)
		if id == "" || id == userID || !candidate.IsActive {
			continue
		}
		candidateIDs = append(candidateIDs, id)
	}

	// S-01: se reaplica la regla de bloqueos bidireccionales antes de cualquier
	// otra decisión sobre el listado devuelto.
	allowedIDs, err := s.repo.ExcludeBlocked(ctx, userID, candidateIDs)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	allowed := make(map[string]struct{}, len(allowedIDs))
	for _, id := range allowedIDs {
		allowed[strings.TrimSpace(id)] = struct{}{}
	}

	metadata, err := s.repo.GetSuggestionCandidateMetadata(ctx, allowedIDs)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	if metadata == nil {
		metadata = make(map[string]models.SuggestionCandidateMetadata)
	}

	validCandidates := make([]models.CandidateUser, 0, len(candidates))
	for _, candidate := range candidates {
		id := strings.TrimSpace(candidate.IDUsuario)
		candidateMeta, exists := metadata[id]
		if id == "" || id == userID || !candidate.IsActive {
			continue
		}
		if _, isAllowed := allowed[id]; !isAllowed {
			continue
		}
		// Los usuarios suspendidos no son elegibles en el contrato versionado.
		if !exists || candidateMeta.Suspended {
			continue
		}
		candidate.IDUsuario = id
		validCandidates = append(validCandidates, candidate)
	}

	profileIDs := append([]string{userID}, allowedIDs...)
	profiles := make(map[string]*models.UserMusicalData)
	if s.compatRepo != nil {
		profiles, err = s.compatRepo.GetBatchMusicalProfiles(ctx, profileIDs)
		if err != nil {
			return nil, err
		}
	}
	if profiles == nil {
		profiles = make(map[string]*models.UserMusicalData)
	}

	if !hasSuggestionPreferences(profiles[userID]) {
		return s.emptyResponse(models.SuggestionV1EmptyNoMusicPreferences), nil
	}
	if len(validCandidates) == 0 {
		return s.emptyResponse(models.SuggestionV1EmptyNotEnoughCandidates), nil
	}

	scoreByID := make(map[string]*models.CompatibilityScore, len(validCandidates))
	labelValues := make([]string, 0)
	for _, candidate := range validCandidates {
		score := CalculateCompatibilityScore(profiles[userID], profiles[candidate.IDUsuario])
		scoreByID[candidate.IDUsuario] = score
		labelValues = appendUnique(labelValues, score.CommonArtists...)
		labelValues = appendUnique(labelValues, score.CommonTracks...)
		labelValues = appendUnique(labelValues, score.CommonInteractedTracks...)
		labelValues = appendUnique(labelValues, score.CommonGenres...)
	}

	labels, err := s.repo.ResolveMusicalLabels(ctx, labelValues)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	if labels == nil {
		labels = make(map[string]string)
	}

	mutualFriends, err := s.repo.GetMutualFriendsCount(ctx, userID, allowedIDs)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	if mutualFriends == nil {
		mutualFriends = make(map[string]int)
	}

	ranked := RankSuggestions(validCandidates, scoreByID, mutualFriends)
	suggestions := make([]models.SuggestionV1, 0, len(ranked))
	for _, rankedSuggestion := range ranked {
		id := rankedSuggestion.IDUsuario
		reason, ok := buildSuggestionV1Reason(scoreByID[id], rankedSuggestion.MutualFriends, labels)
		if !ok {
			// No se inventan motivos: solo se devuelven señales compartidas reales.
			continue
		}
		meta := metadata[id]
		compatibility := 0
		if score := scoreByID[id]; score != nil {
			compatibility = score.MatchScore
			if compatibility < 0 {
				compatibility = 0
			}
			if compatibility > 100 {
				compatibility = 100
			}
		}
		suggestions = append(suggestions, models.SuggestionV1{
			User: models.SuggestionV1User{
				ID:        id,
				Username:  rankedSuggestion.Username,
				AvatarURL: meta.AvatarURL,
			},
			Compatibility: compatibility,
			Reason:        reason,
		})
		if len(suggestions) == limit {
			break
		}
	}

	if len(suggestions) == 0 {
		return s.emptyResponse(models.SuggestionV1EmptyNotEnoughCandidates), nil
	}

	return &models.SuggestionV1Response{
		Suggestions: suggestions,
		Meta: models.SuggestionV1Meta{
			Source:      models.SuggestionV1SourceLocal,
			GeneratedAt: s.generatedAt(),
			EmptyReason: nil,
		},
	}, nil
}

func (s *suggestionV1Service) generatedAt() string {
	if s.now == nil {
		return time.Now().UTC().Format(time.RFC3339)
	}
	return s.now().UTC().Format(time.RFC3339)
}

func (s *suggestionV1Service) emptyResponse(reason string) *models.SuggestionV1Response {
	emptyReason := reason
	return &models.SuggestionV1Response{
		Suggestions: []models.SuggestionV1{},
		Meta: models.SuggestionV1Meta{
			Source:      models.SuggestionV1SourceLocal,
			GeneratedAt: s.generatedAt(),
			EmptyReason: &emptyReason,
		},
	}
}

func hasSuggestionPreferences(profile *models.UserMusicalData) bool {
	if profile == nil {
		return false
	}
	return len(profile.Genres) > 0 || len(profile.Artists) > 0 || len(profile.Tracks) > 0
}

func appendUnique(values []string, additions ...string) []string {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		seen[value] = struct{}{}
	}
	for _, addition := range additions {
		value := strings.TrimSpace(addition)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	return values
}

func buildSuggestionV1Reason(score *models.CompatibilityScore, mutualFriends int, labels map[string]string) (models.SuggestionV1Reason, bool) {
	artists := displayableSuggestionItems(commonItems(score, "artists"), labels)
	tracks := displayableSuggestionItems(commonItems(score, "tracks"), labels)
	interactions := displayableSuggestionItems(commonItems(score, "interactions"), labels)
	genres := displayableSuggestionItems(commonItems(score, "genres"), labels)
	songs := appendUnique(append([]string{}, tracks...), interactions...)

	reasonType := ""
	items := []string{}
	switch {
	case len(artists) > 0:
		reasonType = models.SuggestionV1ReasonSharedArtists
		items = artists
	case len(songs) > 0:
		reasonType = models.SuggestionV1ReasonSharedSongs
		items = songs
	case mutualFriends > 0:
		reasonType = models.SuggestionV1ReasonMutualFriends
	case len(genres) > 0:
		reasonType = models.SuggestionV1ReasonSharedGenres
		items = genres
	default:
		return models.SuggestionV1Reason{}, false
	}

	// Se reutiliza el redactor existente con un score saneado: solo contiene
	// señales mostrables, por lo que nunca devuelve el texto de fallback ni
	// expone identificadores opacos de Spotify.
	reasonScore := &models.CompatibilityScore{
		CommonArtists:          artists,
		CommonTracks:           tracks,
		CommonInteractedTracks: interactions,
		CommonGenres:           genres,
	}
	text := DetermineSuggestionReason(reasonScore, mutualFriends)
	if text == "" || text == "Sugerencia de la comunidad" {
		return models.SuggestionV1Reason{}, false
	}
	return models.SuggestionV1Reason{
		Type:  reasonType,
		Text:  text,
		Items: items,
	}, true
}

func commonItems(score *models.CompatibilityScore, kind string) []string {
	if score == nil {
		return nil
	}
	switch kind {
	case "artists":
		return score.CommonArtists
	case "tracks":
		return score.CommonTracks
	case "interactions":
		return score.CommonInteractedTracks
	case "genres":
		return score.CommonGenres
	default:
		return nil
	}
}

func displayableSuggestionItems(rawItems []string, labels map[string]string) []string {
	items := make([]string, 0, len(rawItems))
	seen := make(map[string]struct{}, len(rawItems))
	for _, raw := range rawItems {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		label := strings.TrimSpace(labels[raw])
		if label == "" {
			if isOpaqueSpotifyID(raw) {
				continue
			}
			label = raw
		}
		if label == "" || isOpaqueSpotifyID(label) {
			continue
		}
		if _, exists := seen[label]; exists {
			continue
		}
		seen[label] = struct{}{}
		items = append(items, label)
	}
	return items
}

func isOpaqueSpotifyID(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "spotify:") || strings.Contains(lower, "open.spotify.com/") {
		return true
	}
	if len(trimmed) != 22 {
		return false
	}
	for _, char := range trimmed {
		isAlpha := (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z')
		isDigit := char >= '0' && char <= '9'
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}
