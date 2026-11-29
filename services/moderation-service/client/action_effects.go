package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type ActionEffects struct {
	postURL, userURL, token string
	client                  *http.Client
}

func NewActionEffects(postURL, userURL, token string) *ActionEffects {
	return &ActionEffects{strings.TrimRight(postURL, "/"), strings.TrimRight(userURL, "/"), token, &http.Client{Timeout: 5 * time.Second}}
}
func (e *ActionEffects) Apply(ctx context.Context, action, targetType, targetID string, days int, reason string) error {
	var method, url string
	var body []byte
	switch action {
	case "hide_post", "delete_post":
		method = http.MethodPatch
		url = e.postURL + "/internal/v1/posts/" + targetID + "/visibility"
		value := "hidden"
		if action == "delete_post" {
			value = "deleted"
		}
		body, _ = json.Marshal(map[string]string{"visibility": value, "reason": reason})
	case "delete_comment":
		method = http.MethodDelete
		url = e.postURL + "/internal/v1/comments/" + targetID
	case "warn_user", "restrict_user":
		method = http.MethodPost
		url = e.userURL + "/internal/v1/users/" + targetID + "/restrictions"
		level := "warning"
		if action == "restrict_user" {
			level = "temporary"
		}
		body, _ = json.Marshal(map[string]any{"level": level, "reason": reason, "duration_days": days})
	default:
		return fmt.Errorf("unsupported moderation action")
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("destination returned HTTP %d", resp.StatusCode)
	}
	return nil
}
