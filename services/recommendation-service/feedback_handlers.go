package main

import (
 "encoding/json"
 "errors"
 "io"
 "log/slog"
 "net/http"
 "os"
 "strconv"
 "strings"
 "time"

 "github.com/meloop/recommendation-service/repositories"
 "github.com/meloop/recommendation-service/services"
)

type recommendationFeedbackRequest struct {
 ItemType string `json:"item_type"`
 Feedback string `json:"feedback"`
 ItemID string `json:"item_id"`
}

func recommendationFeedbackCollectionHandler(service *services.RecommendationService) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) {
  if r.Method!=http.MethodPost { writeJSON(w,http.StatusMethodNotAllowed,map[string]string{"error":"method not allowed"}); return }
  userID:=authenticatedRecommendationUserID(r)
  if userID=="" { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"authenticated user is required"}); return }
  r.Body=http.MaxBytesReader(w,r.Body,1<<20)
  decoder:=json.NewDecoder(r.Body)
  decoder.DisallowUnknownFields()
  var payload recommendationFeedbackRequest
  if err:=decoder.Decode(&payload);err!=nil { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid feedback payload"}); return }
  if err:=decoder.Decode(&struct{}{});!errors.Is(err,io.EOF) { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"request must contain one JSON object"}); return }
  payload.ItemType=strings.ToLower(strings.TrimSpace(payload.ItemType))
  payload.Feedback=strings.ToLower(strings.TrimSpace(payload.Feedback))
  payload.ItemID=strings.TrimSpace(payload.ItemID)
  if (payload.ItemType!="artist"&&payload.ItemType!="song"&&payload.ItemType!="user")||payload.Feedback!="not_interested"||payload.ItemID==""||len(payload.ItemID)>64||strings.ContainsRune(payload.ItemID,0) {
   writeJSON(w,http.StatusBadRequest,map[string]string{"error":"recommendation_type or item_id is invalid"}); return
  }
  feedback,err:=service.RecordRecommendationFeedback(r.Context(),userID,payload.ItemType,payload.ItemID,payload.Feedback)
  if err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"could not save recommendation feedback"}); return }
  writeJSON(w,http.StatusCreated,feedback)
 }
}

func recommendationFeedbackItemHandler(service *services.RecommendationService) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) {
  if r.Method!=http.MethodDelete { writeJSON(w,http.StatusMethodNotAllowed,map[string]string{"error":"method not allowed"}); return }
  userID:=authenticatedRecommendationUserID(r)
  if userID=="" { writeJSON(w,http.StatusUnauthorized,map[string]string{"error":"authenticated user is required"}); return }
  const prefix="/v1/recommendations/feedback/"
  feedbackID:=strings.TrimPrefix(r.URL.Path,prefix)
  if feedbackID==""||feedbackID==r.URL.Path||strings.Contains(feedbackID,"/")||len(feedbackID)>64 { writeJSON(w,http.StatusBadRequest,map[string]string{"error":"feedback id is invalid"}); return }
  feedback,err:=service.DeleteRecommendationFeedback(r.Context(),userID,feedbackID)
  if errors.Is(err,repositories.ErrRecommendationFeedbackNotFound) { writeJSON(w,http.StatusNotFound,map[string]string{"error":"feedback not found"}); return }
  if err!=nil { writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"could not delete recommendation feedback"}); return }
  writeJSON(w,http.StatusOK,feedback)
 }
}

func authenticatedRecommendationUserID(r *http.Request) string {
 userID:=strings.TrimSpace(r.Header.Get("X-User-ID"))
 if userID==""||len(userID)>64||strings.ContainsRune(userID,0) { return "" }
 return userID
}

func feedbackTTLFromEnv(logger *slog.Logger) time.Duration {
 const defaultDays=90
 raw:=strings.TrimSpace(os.Getenv("RECOMMENDATION_FEEDBACK_TTL_DAYS"))
 if raw=="" { return defaultDays*24*time.Hour }
 days,err:=strconv.Atoi(raw)
 if err!=nil||days<1||days>3650 { logger.Warn("recommendation_feedback_ttl_invalid","value",raw,"default_days",defaultDays); days=defaultDays }
 return time.Duration(days)*24*time.Hour
}
