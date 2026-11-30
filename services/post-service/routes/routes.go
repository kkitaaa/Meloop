package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
	"github.com/minio/minio-go/v7"
)

func SetupRoutes(
	router *gin.Engine,
	authMiddleware gin.HandlerFunc,
	feedController *controllers.FeedController,
	likeController *controllers.LikeController,
	commentController *controllers.CommentController,
	postController *controllers.PostController,
	interactionController *controllers.InteractionController,
	minioClient *minio.Client,
) {
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"service": "post-service", "status": "ok"})
	})

	protected := router.Group("")
	protected.Use(authMiddleware)
	protected.POST("/posts/:postId/likes", likeController.AddLike)
	protected.DELETE("/posts/:postId/likes", likeController.RemoveLike)
	protected.POST("/api/v1/posts", postController.CreatePost)
	protected.POST("/api/v1/posts/media", controllers.UploadFile(minioClient))
	protected.PUT("/api/v1/posts/:id", postController.UpdatePost)
	protected.DELETE("/api/v1/posts/:id", postController.DeletePost)
	protected.POST("/api/v1/posts/:id/comments", commentController.CreateComment)
	protected.GET("/api/v1/posts/:id/comments", commentController.GetComments)
	protected.POST("/api/v1/posts/:id/comments/:commentId/replies", commentController.CreateReply)
	protected.DELETE("/api/v1/posts/:id/comments/:commentId", commentController.DeleteComment)
	protected.GET("/v1/feed", feedController.GetMainFeed)
	protected.POST("/v1/posts/:id/like", likeController.AddLike)
	protected.DELETE("/v1/posts/:id/like", likeController.RemoveLike)

	SetupPostRoutes(protected.Group("/api/v1"), postController, authMiddleware)
	setupInteractionRoutes(protected, interactionController)
}

// SetupCommentLikeRoutes registers comment-like operations behind identity authentication.
func SetupCommentLikeRoutes(router *gin.Engine, controller *controllers.CommentLikeController, authMiddleware gin.HandlerFunc) {
	protected := router.Group("")
	protected.Use(authMiddleware)
	protected.POST("/comments/:id/likes", controller.AddLike)
	protected.DELETE("/comments/:id/likes/:userId", controller.RemoveLike)
}
