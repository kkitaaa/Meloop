package tests

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/social-service/controllers"
	"github.com/meloop/social-service/models"
	"github.com/meloop/social-service/routes"
	"github.com/stretchr/testify/require"
)

const ownBlocksPath = "/v1/social/me/blocked"

type blockListResponse struct {
	Data []models.BlockedUser `json:"data"`
	Next string               `json:"next_cursor"`
}

type stubAvatarResolver struct{}

func (*stubAvatarResolver) ResolveProfileImageURLs(_ context.Context, objectKeys []string) (map[string]string, error) {
	urls := make(map[string]string)
	for _, key := range objectKeys {
		if strings.HasPrefix(key, "profiles/") {
			urls[key] = "https://media.test/signed-avatar?signature=test"
		}
	}
	return urls, nil
}

func blockAPI(t *testing.T, f *fixture) func(string, string, string, string, int) string {
	t.Helper()
	router := gin.New()
	routes.SetupRoutes(router, controllers.NewFriendshipController(f.databaseService(), &stubAvatarResolver{}), testSessionValidator{})
	return func(method, path, actor, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User-ID", f.userIDs[0]) // Never a source of identity.
		if actor != "" {
			setTestSession(req, actor)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s: %s", method, path, w.Body.String())
		return w.Body.String()
	}
}

func TestOwnBlockLifecyclePostgres(t *testing.T) {
	f := setupFixture(t)
	call := blockAPI(t, f)
	a, b := f.userIDs[0], f.userIDs[1]
	accepted := f.createFriendship(t, 0, 1, models.FriendshipAccepted)
	pending := f.createFriendship(t, 1, 0, models.FriendshipPending)
	payload := func(target string) string { return `{"id_usuario":"` + target + `"}` }
	list := func(actor string) []models.BlockedUser {
		var p blockListResponse
		require.NoError(t, json.Unmarshal([]byte(call("GET", ownBlocksPath+"?user_id="+a, actor, "", 200)), &p))
		require.NotNil(t, p.Data)
		return p.Data
	}
	unblock := "/v1/social/blocks/"
	call("GET", ownBlocksPath, "", "", 401)
	call("DELETE", unblock+b, "", "", 401)
	call("POST", "/friends/blocks", a, payload(b), 200)
	items := list(a)
	require.Len(t, items, 1)
	require.Equal(t, b, items[0].ID)
	require.NotEmpty(t, items[0].Username)
	require.False(t, items[0].BlockedAt.IsZero())
	require.Empty(t, list(b))
	missing := call("DELETE", unblock+a, b, "", 404)
	require.Equal(t, missing, call("DELETE", unblock+f.userIDs[2], b, "", 404))
	checkRestricted := func(actor, target string) {
		for _, response := range []string{
			call("GET", "/friends/validate-interaction?id_usuario="+target, actor, "", 403),
			call("POST", "/friends/requests", actor, payload(target), 403),
		} {
			require.NotContains(t, strings.ToLower(response), "bloqu")
			require.NotContains(t, strings.ToLower(response), "block")
		}
	}
	checkRestricted(b, a)
	call("POST", "/friends/blocks", b, payload(a), 200)
	call("DELETE", unblock+b, a, "", 200)
	require.Empty(t, list(a))
	require.Len(t, list(b), 1)
	checkRestricted(a, b)
	checkRestricted(b, a)
	call("DELETE", "/friends/blocks/"+a, b, "", 200)
	require.Empty(t, list(b))
	for id, want := range map[models.FriendshipID]string{accepted: models.FriendshipDeleted, pending: models.FriendshipCanceled} {
		var status string
		require.NoError(t, f.pool.QueryRow(context.Background(), "SELECT estado FROM amistad WHERE id_amistad=$1", string(id)).Scan(&status))
		require.Equal(t, want, status)
	}
	call("GET", "/friends/validate-interaction?id_usuario="+b, a, "", 200)
	result := call("POST", "/friends/requests", a, payload(b), 201)
	var sent struct {
		Data models.FriendRequest `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(result), &sent))
	call("POST", "/friends/requests/"+string(sent.Data.ID)+"/cancel", a, "", 200)
	call("POST", "/friends/requests", b, payload(a), 201)
}

func TestOwnBlockCursorPostgres(t *testing.T) {
	f := setupFixture(t)
	call := blockAPI(t, f)
	owner := f.userIDs[0]
	for i := 1; i <= 3; i++ {
		insertBlock(t, f, 0, i)
	}
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := f.pool.Exec(context.Background(), "UPDATE bloqueo SET fecha_creacion=$2 WHERE id_usuario_bloqueador=$1", owner, ts)
	require.NoError(t, err)
	avatarKey := "profiles/" + f.userIDs[3] + "/foto.png"
	_, err = f.pool.Exec(context.Background(), `INSERT INTO perfil(id_perfil,id_usuario,foto_perfil) VALUES($1,$1,$2)`, f.userIDs[3], avatarKey)
	require.NoError(t, err)
	call("GET", ownBlocksPath+"?cursor=invalid", owner, "", 400)
	call("GET", ownBlocksPath+"?limit=0", owner, "", 400)
	cursor := ""
	for i := 3; i >= 1; i-- {
		var p blockListResponse
		body := call("GET", ownBlocksPath+"?limit=1&cursor="+url.QueryEscape(cursor), owner, "", 200)
		require.NoError(t, json.Unmarshal([]byte(body), &p))
		require.Len(t, p.Data, 1)
		u := p.Data[0]
		require.Equal(t, f.userIDs[i], u.ID)
		require.True(t, ts.Equal(u.BlockedAt))
		if i == 3 {
			require.NotNil(t, u.AvatarURL)
			require.Equal(t, "https://media.test/signed-avatar?signature=test", *u.AvatarURL)
			require.NotContains(t, body, avatarKey)
		} else {
			require.Contains(t, body, `"avatar_url":null`)
		}
		cursor = p.Next
		if i > 1 {
			require.NotEmpty(t, cursor)
			var foreign blockListResponse
			require.NoError(t, json.Unmarshal([]byte(call("GET", ownBlocksPath+"?cursor="+url.QueryEscape(cursor), f.userIDs[i], "", 200)), &foreign))
			require.Empty(t, foreign.Data)
		}
	}
	require.Empty(t, cursor)
}
