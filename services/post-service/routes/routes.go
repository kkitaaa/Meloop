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
	// /health es la única ruta pública; todas las rutas de producto requieren JWT.
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"service": "post-service", "status": "ok"})
	})

	protected := router.Group("")
	protected.Use(authMiddleware)

	// Estas se quedan igual porque están en la ruta base /posts, no en /api/v1/posts
	protected.POST("/posts/:postId/likes", likeController.AddLike)
	protected.DELETE("/posts/:postId/likes", likeController.RemoveLike)

	api := protected.Group("/api/v1/posts")
	{
		// 1. Creación de publicaciones
		api.POST("", postController.CreatePost)
		api.POST("/media", controllers.UploadFile(minioClient))

		// 2. Operaciones sobre una publicación específica (CRUD)
		api.PUT("/:id", postController.UpdatePost)
		api.DELETE("/:id", postController.DeletePost)

		// 3. Comentarios y respuestas (Usamos :id en vez de :postId para evitar colisión)
		api.POST("/:id/comments", commentController.CreateComment)
		api.GET("/:id/comments", commentController.GetComments)
		api.POST("/:id/comments/:commentId/replies", commentController.CreateReply)
	}

	protected.GET("/v1/feed", feedController.GetMainFeed)
	protected.POST("/v1/posts/:id/like", likeController.AddLike)
	protected.DELETE("/v1/posts/:id/like", likeController.RemoveLike)

	setupPostRoutes(protected.Group("/api/v1"), postController)
	setupInteractionRoutes(protected, interactionController)
}

// SetupCommentLikeRoutes registers comment-like operations behind identity authentication.
func SetupCommentLikeRoutes(router *gin.Engine, controller *controllers.CommentLikeController, authMiddleware gin.HandlerFunc) {
	protected := router.Group("")
	protected.Use(authMiddleware)
	protected.POST("/comments/:id/likes", controller.AddLike)
	protected.DELETE("/comments/:id/likes/:userId", controller.RemoveLike)
}

func SetupFeedRoutes(
	router *gin.Engine,
	feedController *controllers.FeedController,
	validator controllers.SessionValidator,
) {
	v1 := router.Group("/v1")
	v1.Use(controllers.AuthRequired(validator))
	{
		v1.GET("/feed", feedController.GetMainFeed)
	}
}
