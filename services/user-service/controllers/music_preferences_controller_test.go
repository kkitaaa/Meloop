package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/meloop/user-service/services"
)

func TestMusicPreferenceConflictResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err  error
		code string
	}{
		{services.ErrPreferenceAlreadyExists, "ALREADY_EXISTS"},
		{services.ErrPreferenceLimitReached, "PREFERENCE_LIMIT"},
	} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		writeMusicPreferenceError(ctx, tc.err)
		if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), tc.code) {
			t.Errorf("error %v: got %d %s", tc.err, recorder.Code, recorder.Body.String())
		}
	}
}
