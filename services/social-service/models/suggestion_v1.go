package models

// Contrato versionado de sugerencias de amistad. Este modelo es independiente
// del formato legacy FriendSuggestion y no se envuelve en SuccessResponse.
const (
	SuggestionV1SourceLocal    = "local"
	SuggestionV1SourceML       = "ml"
	SuggestionV1SourceFallback = "fallback"

	SuggestionV1EmptyNoMusicPreferences  = "NO_MUSIC_PREFERENCES"
	SuggestionV1EmptyNotEnoughCandidates = "NOT_ENOUGH_CANDIDATES"

	SuggestionV1ReasonSharedArtists = "shared_artists"
	SuggestionV1ReasonSharedGenres  = "shared_genres"
	SuggestionV1ReasonSharedSongs   = "shared_songs"
	SuggestionV1ReasonMutualFriends = "mutual_friends"
)

// SuggestionCandidateMetadata contiene datos locales necesarios para filtrar y
// construir el contrato versionado sin alterar el modelo legacy CandidateUser.
type SuggestionCandidateMetadata struct {
	ID        string
	Username  string
	Suspended bool
	AvatarURL string
}

// SuggestionV1Response es la respuesta exacta de GET /v1/social/suggestions.
type SuggestionV1Response struct {
	Suggestions []SuggestionV1   `json:"suggestions"`
	Meta        SuggestionV1Meta `json:"meta"`
}

// SuggestionV1 representa una sugerencia en el contrato versionado.
type SuggestionV1 struct {
	User          SuggestionV1User   `json:"user"`
	Compatibility int                `json:"compatibility"`
	Reason        SuggestionV1Reason `json:"reason"`
}

// SuggestionV1User expone únicamente la identidad pública del candidato.
type SuggestionV1User struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatar_url"`
}

// SuggestionV1Reason describe una señal real compartida con el candidato.
type SuggestionV1Reason struct {
	Type  string   `json:"type"`
	Text  string   `json:"text"`
	Items []string `json:"items"`
}

// SuggestionV1Meta describe el origen de los datos y el estado vacío, si aplica.
type SuggestionV1Meta struct {
	Source      string  `json:"source"`
	GeneratedAt string  `json:"generated_at"`
	EmptyReason *string `json:"empty_reason"`
}
