package services

import (
	"context"
	"strings"

	"github.com/meloop/social-service/models"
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

// SuggestionV1Service es el contrato consumido por el controlador versionado.
// La única implementación en producción es SuggestionV1MLService.
type SuggestionV1Service interface {
	GetSuggestions(ctx context.Context, userID string, limit int) (*models.SuggestionV1Response, error)
}

const (
	DefaultSuggestionV1Limit = 10
	MaxSuggestionV1Limit     = 50
)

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
