package repositories

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "errors"
 "fmt"
 "time"

 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgxpool"
 "github.com/meloop/recommendation-service/models"
)

var ErrRecommendationFeedbackNotFound = errors.New("recommendation feedback not found")

type RecommendationFeedbackRepository interface {
 CreateOrRefresh(context.Context, string, string, string, string, time.Duration) (models.RecommendationFeedback, error)
 DeleteForUser(context.Context, string, string) (models.RecommendationFeedback, error)
 ListActive(context.Context, string, string) ([]models.RecommendationFeedback, error)
}

type postgresRecommendationFeedbackRepository struct { pool *pgxpool.Pool }

func NewRecommendationFeedbackRepository(pool *pgxpool.Pool) RecommendationFeedbackRepository {
 return &postgresRecommendationFeedbackRepository{pool: pool}
}

func (repository *postgresRecommendationFeedbackRepository) CreateOrRefresh(ctx context.Context, userID, itemType, itemID, feedbackValue string, ttl time.Duration) (models.RecommendationFeedback, error) {
 if repository.pool == nil { return models.RecommendationFeedback{}, errors.New("database connection pool is not initialized") }
 if ttl <= 0 { return models.RecommendationFeedback{}, errors.New("feedback expiration must be positive") }
 idBytes := make([]byte, 16)
 if _, err := rand.Read(idBytes); err != nil { return models.RecommendationFeedback{}, fmt.Errorf("generate feedback id: %w", err) }
 id := hex.EncodeToString(idBytes)
 var feedback models.RecommendationFeedback
 err := repository.pool.QueryRow(ctx, `
  INSERT INTO recommendation_feedback (id_feedback,id_usuario,item_type,item_id,feedback,created_at,expires_at)
  VALUES ($1,$2,$3,$4,$5,NOW(),NOW()+($6 * interval '1 second'))
  ON CONFLICT (id_usuario,item_type,item_id)
  DO UPDATE SET feedback=EXCLUDED.feedback,created_at=NOW(),expires_at=EXCLUDED.expires_at
  RETURNING id_feedback,item_type,item_id,feedback,created_at,expires_at`,
  id,userID,itemType,itemID,feedbackValue,int64(ttl/time.Second),
 ).Scan(&feedback.ID,&feedback.ItemType,&feedback.ItemID,&feedback.Feedback,&feedback.CreatedAt,&feedback.ExpiresAt)
 if err != nil { return models.RecommendationFeedback{}, fmt.Errorf("upsert recommendation feedback: %w",err) }
 return feedback,nil
}

func (repository *postgresRecommendationFeedbackRepository) DeleteForUser(ctx context.Context,userID,feedbackID string) (models.RecommendationFeedback,error) {
 if repository.pool == nil { return models.RecommendationFeedback{},errors.New("database connection pool is not initialized") }
 var feedback models.RecommendationFeedback
 err:=repository.pool.QueryRow(ctx,`
  DELETE FROM recommendation_feedback WHERE id_feedback=$1 AND id_usuario=$2
  RETURNING id_feedback,item_type,item_id,feedback,created_at,expires_at`,feedbackID,userID,
 ).Scan(&feedback.ID,&feedback.ItemType,&feedback.ItemID,&feedback.Feedback,&feedback.CreatedAt,&feedback.ExpiresAt)
 if errors.Is(err,pgx.ErrNoRows) { return models.RecommendationFeedback{},ErrRecommendationFeedbackNotFound }
 if err!=nil { return models.RecommendationFeedback{},fmt.Errorf("delete recommendation feedback: %w",err) }
 return feedback,nil
}

func (repository *postgresRecommendationFeedbackRepository) ListActive(ctx context.Context,userID,recommendationType string) ([]models.RecommendationFeedback,error) {
 if repository.pool == nil { return nil,errors.New("database connection pool is not initialized") }
 rows,err:=repository.pool.Query(ctx,`
  SELECT id_feedback,item_type,item_id,feedback,created_at,expires_at
  FROM recommendation_feedback
  WHERE id_usuario=$1 AND expires_at>NOW()
    AND ($2='all' OR ($2='music' AND item_type IN ('artist','song')) OR item_type=$2)
  ORDER BY item_type,item_id`,userID,recommendationType)
 if err!=nil { return nil,fmt.Errorf("query active feedback: %w",err) }
 defer rows.Close()
 feedback:=make([]models.RecommendationFeedback,0)
 for rows.Next() {
  var item models.RecommendationFeedback
  if err:=rows.Scan(&item.ID,&item.ItemType,&item.ItemID,&item.Feedback,&item.CreatedAt,&item.ExpiresAt);err!=nil{return nil,fmt.Errorf("scan feedback: %w",err)}
  feedback=append(feedback,item)
 }
 if err:=rows.Err();err!=nil{return nil,fmt.Errorf("read feedback: %w",err)}
 return feedback,nil
}
