package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/middlewares"
	"github.com/meloop/post-service/services"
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
	authValidator services.SessionValidator,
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
		// 1. Creación de publicaciones (protegida por sesión Bearer)
		api.POST("", middlewares.AuthRequired(authValidator), postController.CreatePost)
		api.POST("/media", controllers.UploadFile(minioClient))

		// 2. Búsquedas y filtros (deben ir antes de /:id para no confundirse)
		api.GET("/search", postController.Search)
		api.GET("/author/:authorId", postController.GetPostsByAuthor)

		// 3. Operaciones sobre una publicación específica (CRUD)
		api.GET("/:id", postController.GetPostByID)
		api.PUT("/:id", middlewares.AuthRequired(authValidator), postController.UpdatePost)
		api.DELETE("/:id", middlewares.AuthRequired(authValidator), postController.DeletePost)

		// 4. Comentarios y respuestas (Lectura pública; escritura protegida por sesión Bearer)
		api.GET("/:id/comments", commentController.GetComments)
		authComments := api.Group("", middlewares.AuthRequired(authValidator))
		{
			authComments.POST("/:id/comments", commentController.CreateComment)
			authComments.POST("/:id/comments/:commentId/replies", commentController.CreateReply)
			authComments.DELETE("/:id/comments/:commentId", commentController.DeleteComment)
		}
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
