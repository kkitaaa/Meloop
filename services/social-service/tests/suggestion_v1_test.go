package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/repositories"
	"github.com/meloop/social-service/routes"
	"github.com/meloop/social-service/services"
	"github.com/stretchr/testify/require"
)

func TestVersionedSuggestionsPostgresFiltersAndEmptyReason(t *testing.T) {
	fixture := setupFixture(t)
	owner := fixture.userIDs[0]
	candidate := fixture.userIDs[1]
	suspended := fixture.userIDs[2]
	blocked := fixture.userIDs[3]
	friend := fixture.createUser(t, "versioned-suggestion-friend")
	noPreferences := fixture.createUser(t, "versioned-suggestion-no-prefs")

	runID := time.Now().UnixNano()
	addPreference := func(index int, userID, preferenceType, value string) {
		t.Helper()
		_, err := fixture.pool.Exec(t.Context(), `
			INSERT INTO preferencia_musical (id_preferencia, id_usuario, tipo, spotify_id)
			VALUES ($1, $2, $3, $4)`,
			fmt.Sprintf("suggestion-v1-pref-%d-%d", runID, index), userID, preferenceType, value)
		require.NoError(t, err)
	}
	addPreference(1, owner, "GENERO", "jazz")
	addPreference(2, owner, "ARTISTA", "Radiohead")
	addPreference(3, candidate, "ARTISTA", "Radiohead")
	addPreference(4, suspended, "ARTISTA", "Radiohead")
	addPreference(5, blocked, "ARTISTA", "Radiohead")
	addPreference(6, friend, "ARTISTA", "Radiohead")

	_, err := fixture.pool.Exec(t.Context(), `
		INSERT INTO perfil (id_perfil, id_usuario, foto_perfil)
		VALUES ($1, $2, $3)`,
		fmt.Sprintf("suggestion-v1-profile-%d", runID), candidate, "https://cdn.example.test/candidate.png")
	require.NoError(t, err)

	_, err = fixture.pool.Exec(t.Context(), `UPDATE usuario SET suspendido = TRUE WHERE id_usuario = $1`, suspended)
	require.NoError(t, err)
	_, err = fixture.pool.Exec(t.Context(), `
		INSERT INTO bloqueo (id_bloqueo, id_usuario_bloqueador, id_usuario_bloqueado)
		VALUES ($1, $2, $3)`,
		fmt.Sprintf("suggestion-v1-block-%d", runID), owner, blocked)
	require.NoError(t, err)
	fixture.createFriendshipIDs(t, owner, friend, "ACEPTADA")

	gin.SetMode(gin.TestMode)
	suggestionService := services.NewSuggestionV1Service(
		repositories.NewSuggestionV1Repository(fixture.pool),
		repositories.NewCompatibilityRepository(fixture.pool),
	)
	router := gin.New()
	routes.SetupRoutes(
		router,
		controllers.NewFriendshipController(fixture.databaseService()),
		testSessionValidator{},
		controllers.NewSuggestionV1Controller(suggestionService),
	)

	requestVersioned := func(userID string, query string) models.SuggestionV1Response {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/v1/social/suggestions"+query, nil)
		setTestSession(request, userID)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code)
		var body models.SuggestionV1Response
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body
	}

	response := requestVersioned(owner, "?limit=10")
	require.Len(t, response.Suggestions, 1)
	require.Equal(t, candidate, response.Suggestions[0].User.ID)
	require.Equal(t, "https://cdn.example.test/candidate.png", response.Suggestions[0].User.AvatarURL)
	require.Equal(t, models.SuggestionV1ReasonSharedArtists, response.Suggestions[0].Reason.Type)
	require.Equal(t, []string{"Radiohead"}, response.Suggestions[0].Reason.Items)
	require.Equal(t, models.SuggestionV1SourceLocal, response.Meta.Source)
	require.Nil(t, response.Meta.EmptyReason)

	empty := requestVersioned(noPreferences, "?limit=10")
	require.Empty(t, empty.Suggestions)
	require.NotNil(t, empty.Meta.EmptyReason)
	require.Equal(t, models.SuggestionV1EmptyNoMusicPreferences, *empty.Meta.EmptyReason)
}
