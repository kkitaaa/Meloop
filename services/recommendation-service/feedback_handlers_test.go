package main

import (
 "context"
 "log/slog"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"

 "github.com/meloop/recommendation-service/models"
 "github.com/meloop/recommendation-service/repositories"
 "github.com/meloop/recommendation-service/services"
)

type feedbackHTTPRepositoryStub struct {
 owner,item,kind,deleted string
 notFound bool
}
func (stub *feedbackHTTPRepositoryStub) CreateOrRefresh(_ context.Context,userID,kind,item,value string,ttl time.Duration)(models.RecommendationFeedback,error){
 stub.owner,stub.kind,stub.item=userID,kind,item
 now:=time.Now().UTC()
 return models.RecommendationFeedback{ID:"feedback-123",ItemType:kind,ItemID:item,Feedback:value,CreatedAt:now,ExpiresAt:now.Add(ttl)},nil
}
func (stub *feedbackHTTPRepositoryStub) DeleteForUser(_ context.Context,userID,id string)(models.RecommendationFeedback,error){
 stub.owner,stub.deleted=userID,id
 if stub.notFound{return models.RecommendationFeedback{},repositories.ErrRecommendationFeedbackNotFound}
 return models.RecommendationFeedback{ID:id},nil
}
func (*feedbackHTTPRepositoryStub) ListActive(context.Context,string,string)([]models.RecommendationFeedback,error){return nil,nil}

func TestFeedbackPostRequiresGatewayIdentity(t *testing.T){
 service:=services.NewRecommendationService(services.NewMLClient("http://127.0.0.1:1"),time.Minute)
 req:=httptest.NewRequest(http.MethodPost,"/v1/recommendations/feedback",strings.NewReader(`{"item_type":"song","item_id":"track-1","feedback":"not_interested"}`))
 res:=httptest.NewRecorder()
 recommendationFeedbackCollectionHandler(service).ServeHTTP(res,req)
 if res.Code!=http.StatusUnauthorized{t.Fatalf("expected 401, got %d",res.Code)}
}

func TestFeedbackPostUsesAuthenticatedOwnerAndValidatesBody(t *testing.T){
 repo:=&feedbackHTTPRepositoryStub{}
 service:=services.NewRecommendationService(services.NewMLClient("http://127.0.0.1:1"),time.Minute)
 service.SetFeedbackRepository(repo,90*24*time.Hour)
 req:=httptest.NewRequest(http.MethodPost,"/v1/recommendations/feedback",strings.NewReader(`{"item_type":"song","item_id":"track-1","feedback":"not_interested","user_id":"victim"}`))
 req.Header.Set("X-User-ID","trusted-owner")
 res:=httptest.NewRecorder()
 recommendationFeedbackCollectionHandler(service).ServeHTTP(res,req)
 if res.Code!=http.StatusBadRequest{t.Fatalf("client-supplied owner should be rejected, got %d",res.Code)}
 req=httptest.NewRequest(http.MethodPost,"/v1/recommendations/feedback",strings.NewReader(`{"item_type":"song","item_id":"track-1","feedback":"not_interested"}`))
 req.Header.Set("X-User-ID","trusted-owner")
 res=httptest.NewRecorder()
 recommendationFeedbackCollectionHandler(service).ServeHTTP(res,req)
 if res.Code!=http.StatusCreated{t.Fatalf("expected 201, got %d: %s",res.Code,res.Body.String())}
 if repo.owner!="trusted-owner"||repo.item!="track-1"||repo.kind!="song"{t.Fatalf("wrong feedback owner or item: %+v",repo)}
}

func TestFeedbackDeleteIsScopedToAuthenticatedOwner(t *testing.T){
 repo:=&feedbackHTTPRepositoryStub{}
 service:=services.NewRecommendationService(services.NewMLClient("http://127.0.0.1:1"),time.Minute)
 service.SetFeedbackRepository(repo,90*24*time.Hour)
 req:=httptest.NewRequest(http.MethodDelete,"/v1/recommendations/feedback/feedback-123",nil)
 req.Header.Set("X-User-ID","trusted-owner")
 res:=httptest.NewRecorder()
 recommendationFeedbackItemHandler(service).ServeHTTP(res,req)
 if res.Code!=http.StatusOK||repo.owner!="trusted-owner"||repo.deleted!="feedback-123"{t.Fatalf("unexpected delete: status=%d repo=%+v",res.Code,repo)}
 repo.notFound=true
 req=httptest.NewRequest(http.MethodDelete,"/v1/recommendations/feedback/foreign-id",nil)
 req.Header.Set("X-User-ID","other-owner")
 res=httptest.NewRecorder()
 recommendationFeedbackItemHandler(service).ServeHTTP(res,req)
 if res.Code!=http.StatusNotFound{t.Fatalf("foreign feedback should return 404, got %d",res.Code)}
}

func TestFeedbackTTLConfiguration(t *testing.T){
 t.Setenv("RECOMMENDATION_FEEDBACK_TTL_DAYS","30")
 if got:=feedbackTTLFromEnv(slog.Default());got!=30*24*time.Hour{t.Fatalf("expected 30 days, got %s",got)}
 t.Setenv("RECOMMENDATION_FEEDBACK_TTL_DAYS","0")
 if got:=feedbackTTLFromEnv(slog.Default());got!=90*24*time.Hour{t.Fatalf("expected 90-day fallback, got %s",got)}
}
