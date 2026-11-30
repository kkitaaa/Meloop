package services

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "testing"
 "time"

 "github.com/meloop/recommendation-service/models"
)

type feedbackRepositoryStub struct {
 active []models.RecommendationFeedback
 owner, item, kind, deleted string
}
func (stub *feedbackRepositoryStub) CreateOrRefresh(_ context.Context,userID,kind,itemID,value string,ttl time.Duration)(models.RecommendationFeedback,error){
 stub.owner,stub.kind,stub.item=userID,kind,itemID
 now:=time.Now().UTC()
 return models.RecommendationFeedback{ID:"feedback-1",ItemType:kind,ItemID:itemID,Feedback:value,CreatedAt:now,ExpiresAt:now.Add(ttl)},nil
}
func (stub *feedbackRepositoryStub) DeleteForUser(_ context.Context,userID,id string)(models.RecommendationFeedback,error){
 stub.owner,stub.deleted=userID,id
 return models.RecommendationFeedback{ID:id},nil
}
func (stub *feedbackRepositoryStub) ListActive(_ context.Context,userID,kind string)([]models.RecommendationFeedback,error){
 stub.owner,stub.kind=userID,kind
 return stub.active,nil
}

func TestFeedbackFiltersMLAndCachedRecommendations(t *testing.T){
 calls:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++
  _=json.NewEncoder(w).Encode(models.RecommendationResponse{UserID:42,Model:"test",Recommendations:[]models.RecommendationItem{
   {ItemKey:"rejected-track",Type:"song"},{ItemKey:"kept-track",Type:"song"},
  }})
 }))
 defer server.Close()
 feedback:=&feedbackRepositoryStub{active:[]models.RecommendationFeedback{{ItemType:"song",ItemID:"rejected-track",Feedback:"not_interested"}}}
 service:=NewRecommendationService(NewMLClient(server.URL),time.Minute)
 service.SetFeedbackRepository(feedback,90*24*time.Hour)
 first,cached,err:=service.GetByTypeForUser(context.Background(),42,"owner-42","music",10)
 if err!=nil||cached {t.Fatalf("first request cached=%v err=%v",cached,err)}
 if len(first.Recommendations)!=1||first.Recommendations[0].ItemKey!="kept-track" {t.Fatalf("rejected item returned: %+v",first.Recommendations)}
 second,cached,err:=service.GetByTypeForUser(context.Background(),42,"owner-42","music",10)
 if err!=nil||!cached {t.Fatalf("expected cache hit cached=%v err=%v",cached,err)}
 if len(second.Recommendations)!=1||second.Recommendations[0].ItemKey!="kept-track"||calls!=1 {t.Fatalf("cached response incorrect: calls=%d items=%+v",calls,second.Recommendations)}
 if feedback.owner!="owner-42" {t.Fatalf("feedback lookup used wrong owner %q",feedback.owner)}
}

func TestRecommendationRequestSendsExcludedIDsToML(t *testing.T) {
	var received models.RecommendationRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode ML request: %v", err)
		}
		_ = json.NewEncoder(w).Encode(models.RecommendationResponse{UserID: 42, Model: "test"})
	}))
	defer server.Close()

	feedback := &feedbackRepositoryStub{active: []models.RecommendationFeedback{
		{ItemType: "song", ItemID: "track-1", Feedback: "not_interested"},
		{ItemType: "artist", ItemID: "artist-2", Feedback: "not_interested"},
	}}
	service := NewRecommendationService(NewMLClient(server.URL), time.Minute)
	service.SetFeedbackRepository(feedback, 90*24*time.Hour)
	if _, _, err := service.GetByTypeForUser(context.Background(), 42, "owner-42", "music", 10); err != nil {
		t.Fatal(err)
	}
	if len(received.ExcludedIDs) != 2 || received.ExcludedIDs[0] != "artist-2" && received.ExcludedIDs[1] != "artist-2" {
		t.Fatalf("ML did not receive explicit exclusions: %+v", received.ExcludedIDs)
	}
}

func TestFeedbackChangeChangesRecommendationFingerprint(t *testing.T){
 calls:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++
  _=json.NewEncoder(w).Encode(models.RecommendationResponse{UserID:42,Model:"test",Recommendations:[]models.RecommendationItem{
   {ItemKey:"track-1",Type:"song"},{ItemKey:"track-2",Type:"song"},
  }})
 }))
 defer server.Close()
 feedback:=&feedbackRepositoryStub{}
 service:=NewRecommendationService(NewMLClient(server.URL),time.Minute)
 service.SetFeedbackRepository(feedback,90*24*time.Hour)
 if _,_,err:=service.GetByTypeForUser(context.Background(),42,"owner-42","music",10);err!=nil{t.Fatal(err)}
 feedback.active=[]models.RecommendationFeedback{{ItemType:"song",ItemID:"track-1",Feedback:"not_interested"}}
 response,cached,err:=service.GetByTypeForUser(context.Background(),42,"owner-42","music",10)
 if err!=nil||cached||calls!=2 {t.Fatalf("expected cache refresh calls=%d cached=%v err=%v",calls,cached,err)}
 if len(response.Recommendations)!=1||response.Recommendations[0].ItemKey!="track-2"{t.Fatalf("feedback was not applied: %+v",response.Recommendations)}
}

func TestFeedbackCreateAndDeleteInvalidateRedisCache(t *testing.T){
 feedback:=&feedbackRepositoryStub{}
 store:=&recommendationStoreFake{}
 service:=NewRecommendationServiceWithRepositoryAndStore(NewMLClient("http://127.0.0.1:1"),time.Minute,nil,store)
 service.SetFeedbackRepository(feedback,48*time.Hour)
 created,err:=service.RecordRecommendationFeedback(context.Background(),"owner-42","user","friend-9","not_interested")
 if err!=nil{t.Fatal(err)}
 if feedback.owner!="owner-42"||feedback.item!="friend-9"||len(store.invalidatedUserIDs)!=1||store.invalidatedUserIDs[0]!="owner-42"{t.Fatalf("create failed: feedback=%+v invalidations=%v",feedback,store.invalidatedUserIDs)}
 if _,err:=service.DeleteRecommendationFeedback(context.Background(),"owner-42",created.ID);err!=nil{t.Fatal(err)}
 if feedback.deleted!=created.ID||len(store.invalidatedUserIDs)!=2{t.Fatalf("delete failed: deleted=%q invalidations=%v",feedback.deleted,store.invalidatedUserIDs)}
}

func TestRecommendationCacheInvalidatesOpaqueUserID(t *testing.T){
 cache:=NewRecommendationCache(time.Minute)
 cache.Set("user:opaque-a:music:fingerprint",models.RecommendationResponse{Model:"cached"})
 cache.Set("user:opaque-b:music:fingerprint",models.RecommendationResponse{Model:"other"})
 cache.InvalidateUserID("opaque-a")
 if _,ok:=cache.Get("user:opaque-a:music:fingerprint");ok{t.Fatal("expected owner cache invalidated")}
 if _,ok:=cache.Get("user:opaque-b:music:fingerprint");!ok{t.Fatal("another user's cache was removed")}
}
