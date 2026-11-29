package services

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/meloop/social-service/client"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/repositories"
)

type SuggestionV1MLService struct {
	recommender client.FriendRecommendationClient
	repo        SuggestionV1Repository
	compatRepo  repositories.CompatibilityRepository
}

func NewSuggestionV1MLService(
	recommender client.FriendRecommendationClient,
	repo SuggestionV1Repository,
	compatRepo repositories.CompatibilityRepository,
) *SuggestionV1MLService {
	return &SuggestionV1MLService{
		recommender: recommender, repo: repo, compatRepo: compatRepo,
	}
}

func (s *SuggestionV1MLService) GetSuggestions(ctx context.Context, userID string, limit int) (*models.SuggestionV1Response, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidUser
	}
	if limit < 1 {
		limit = DefaultSuggestionV1Limit
	}
	if limit > MaxSuggestionV1Limit {
		return nil, client.ErrInvalidRecommendationLimit
	}

	// La comprobación de preferencias va antes de cualquier llamada externa:
	// un usuario sin música no debe depender de la disponibilidad de ML ni del
	// respaldo de Recommendation Service.
	userProfile, err := s.loadUserProfile(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !hasSuggestionPreferences(userProfile) {
		return s.emptyResponse(models.SuggestionV1SourceLocal, time.Time{}, models.SuggestionV1EmptyNoMusicPreferences), nil
	}

	recommendations, err := s.recommender.GetFriendRecommendations(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	source := sourceFromRecommendation(recommendations.Source)
	if source == "" {
		return nil, fmt.Errorf("%w: unknown recommendations source", client.ErrInvalidRecommendationResponse)
	}

	// Se interseca con la elegibilidad local: propio usuario, amistades
	// existentes y cuentas inactivas quedan fuera incluso si vienen del respaldo.
	eligibleCandidates, err := s.repo.GetEligibleCandidates(ctx, userID)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	eligible := make(map[string]struct{}, len(eligibleCandidates))
	for _, candidate := range eligibleCandidates {
		id := strings.TrimSpace(candidate.IDUsuario)
		if id != "" && id != userID && candidate.IsActive {
			eligible[id] = struct{}{}
		}
	}

	allowedIDs := make([]string, 0, len(recommendations.Recommendations))
	seen := make(map[string]struct{}, len(recommendations.Recommendations))
	for _, item := range recommendations.Recommendations {
		id := strings.TrimSpace(item.UserID)
		if id == "" || id == userID {
			continue
		}
		if _, ok := eligible[id]; !ok {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		allowedIDs = append(allowedIDs, id)
	}
	if len(allowedIDs) == 0 {
		return s.emptyResponse(source, recommendations.GeneratedAt, models.SuggestionV1EmptyNotEnoughCandidates), nil
	}

	// S-01 se reaplica a todas las fuentes, incluido el respaldo: un candidato
	// que dejó de ser elegible no debe alcanzar el límite final.
	allowedIDs, err = s.repo.ExcludeBlocked(ctx, userID, allowedIDs)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	if len(allowedIDs) == 0 {
		return s.emptyResponse(source, recommendations.GeneratedAt, models.SuggestionV1EmptyNotEnoughCandidates), nil
	}

	metadata, err := s.repo.GetSuggestionCandidateMetadata(ctx, allowedIDs)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	if metadata == nil {
		metadata = make(map[string]models.SuggestionCandidateMetadata)
	}
	eligibleIDs := make([]string, 0, len(allowedIDs))
	for _, id := range allowedIDs {
		if meta, exists := metadata[id]; exists && !meta.Suspended {
			eligibleIDs = append(eligibleIDs, id)
		}
	}
	if len(eligibleIDs) == 0 {
		return s.emptyResponse(source, recommendations.GeneratedAt, models.SuggestionV1EmptyNotEnoughCandidates), nil
	}

	mutualFriends, err := s.repo.GetMutualFriendsCount(ctx, userID, eligibleIDs)
	if err != nil {
		return nil, mapRepositoryError(err)
	}
	if mutualFriends == nil {
		mutualFriends = make(map[string]int)
	}

	profiles, err := s.loadProfiles(ctx, userID, eligibleIDs, userProfile)
	if err != nil {
		return nil, err
	}
	scoreByID, labels, err := s.buildScores(ctx, profiles, userID, eligibleIDs)
	if err != nil {
		return nil, err
	}

	// El orden de Recommendation Service se conserva: ML rankea a los usuarios
	// y Social solo enriquece y filtra antes de aplicar el límite final.
	suggestions := make([]models.SuggestionV1, 0, len(eligibleIDs))
	for _, id := range eligibleIDs {
		item := recommendationByID(recommendations.Recommendations, id)
		// El contrato de Recommendation Service entrega `reason` como texto
		// libre, sin tipo estructurado ni items. Solo se emite un motivo cuando
		// las señales locales reales permiten construirlo; no se inventa un tipo.
		reason, ok := buildSuggestionV1Reason(scoreByID[id], mutualFriends[id], labels)
		if !ok {
			continue
		}
		meta := metadata[id]
		suggestions = append(suggestions, models.SuggestionV1{
			User: models.SuggestionV1User{
				ID:        id,
				Username:  meta.Username,
				AvatarURL: meta.AvatarURL,
			},
			Compatibility: normalizeSuggestionCompatibility(item.Score),
			Reason:        reason,
		})
		if len(suggestions) == limit {
			break
		}
	}
	if len(suggestions) == 0 {
		return s.emptyResponse(source, recommendations.GeneratedAt, models.SuggestionV1EmptyNotEnoughCandidates), nil
	}

	generatedAt := ""
	if !recommendations.GeneratedAt.IsZero() {
		generatedAt = recommendations.GeneratedAt.UTC().Format(time.RFC3339)
	}
	return &models.SuggestionV1Response{
		Suggestions: suggestions,
		Meta: models.SuggestionV1Meta{
			Source:      source,
			GeneratedAt: generatedAt,
			EmptyReason: nil,
		},
	}, nil
}

func (s *SuggestionV1MLService) loadUserProfile(ctx context.Context, userID string) (*models.UserMusicalData, error) {
	if s.compatRepo == nil {
		return nil, nil
	}
	profiles, err := s.compatRepo.GetBatchMusicalProfiles(ctx, []string{userID})
	if err != nil {
		return nil, err
	}
	if profiles == nil {
		return nil, nil
	}
	return profiles[userID], nil
}

func (s *SuggestionV1MLService) loadProfiles(
	ctx context.Context,
	userID string,
	candidateIDs []string,
	userProfile *models.UserMusicalData,
) (map[string]*models.UserMusicalData, error) {
	result := make(map[string]*models.UserMusicalData, len(candidateIDs)+1)
	result[userID] = userProfile
	if s.compatRepo == nil {
		return result, nil
	}
	profiles, err := s.compatRepo.GetBatchMusicalProfiles(ctx, candidateIDs)
	if err != nil {
		return nil, err
	}
	for id, profile := range profiles {
		result[id] = profile
	}
	return result, nil
}

func (s *SuggestionV1MLService) buildScores(
	ctx context.Context,
	profiles map[string]*models.UserMusicalData,
	userID string,
	candidateIDs []string,
) (map[string]*models.CompatibilityScore, map[string]string, error) {
	scores := make(map[string]*models.CompatibilityScore, len(candidateIDs))
	values := make([]string, 0)
	for _, id := range candidateIDs {
		score := CalculateCompatibilityScore(profiles[userID], profiles[id])
		scores[id] = score
		values = appendUnique(values, score.CommonArtists...)
		values = appendUnique(values, score.CommonTracks...)
		values = appendUnique(values, score.CommonInteractedTracks...)
		values = appendUnique(values, score.CommonGenres...)
	}
	if s.repo == nil {
		return scores, make(map[string]string), nil
	}
	labels, err := s.repo.ResolveMusicalLabels(ctx, values)
	if err != nil {
		return nil, nil, mapRepositoryError(err)
	}
	if labels == nil {
		labels = make(map[string]string)
	}
	return scores, labels, nil
}

func (s *SuggestionV1MLService) emptyResponse(source string, generatedAt time.Time, reason string) *models.SuggestionV1Response {
	normalizedSource := sourceFromRecommendation(source)
	if normalizedSource == "" {
		// La única fuente local es el estado vacío previo a consultar ML.
		normalizedSource = models.SuggestionV1SourceLocal
	}
	formattedDate := ""
	if !generatedAt.IsZero() {
		formattedDate = generatedAt.UTC().Format(time.RFC3339)
	}
	emptyReason := reason
	return &models.SuggestionV1Response{
		Suggestions: []models.SuggestionV1{},
		Meta: models.SuggestionV1Meta{
			Source:      normalizedSource,
			GeneratedAt: formattedDate,
			EmptyReason: &emptyReason,
		},
	}
}

func recommendationByID(items []client.FriendRecommendation, userID string) client.FriendRecommendation {
	for _, item := range items {
		if strings.TrimSpace(item.UserID) == userID {
			return item
		}
	}
	return client.FriendRecommendation{UserID: userID}
}

func normalizeSuggestionCompatibility(score float64) int {
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return 0
	}
	if score <= 0 {
		return 0
	}
	// El contrato de ML devuelve scores en [0,1]; se toleran valores ya
	// porcentuales sin alterar el rango exigido por el contrato REST.
	if score <= 1 {
		score *= 100
	}
	value := int(math.Round(score))
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func sourceFromRecommendation(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case client.FriendRecommendationSourceML:
		return models.SuggestionV1SourceML
	case client.FriendRecommendationSourceFallback:
		return models.SuggestionV1SourceFallback
	case models.SuggestionV1SourceLocal:
		return models.SuggestionV1SourceLocal
	default:
		return ""
	}
}
