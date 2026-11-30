package tests

import (
	"context"
	"database/sql"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/routes"
	"github.com/meloop/post-service/services"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// spyMediaCleaner registra las URLs eliminadas cuando falla la inserción de una publicación (PST-01)
type spyMediaCleaner struct {
	mu          sync.Mutex
	deletedURLs []string
}

func (s *spyMediaCleaner) DeleteByURLs(_ context.Context, urls []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletedURLs = append(s.deletedURLs, urls...)
	return nil
}

func (s *spyMediaCleaner) Deleted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.deletedURLs))
	copy(out, s.deletedURLs)
	return out
}

func (s *spyMediaCleaner) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletedURLs = nil
}

type suiteCommentPostAccess struct{}

func (suiteCommentPostAccess) EnsureCanInteract(context.Context, string, string) error {
	return nil
}

func (suiteCommentPostAccess) EnsureCanInteractWithUser(context.Context, string, string) error {
	return nil
}

type suiteDatabaseBlockedUsers struct {
	db *sql.DB
}

func (provider suiteDatabaseBlockedUsers) BlockedWith(ctx context.Context, userID string, _ []string) ([]string, error) {
	if provider.db == nil {
		return nil, fmt.Errorf("test blocked-users database is not configured")
	}
	rows, err := provider.db.QueryContext(ctx, `
		SELECT CASE
			WHEN id_usuario_bloqueador = $1 THEN id_usuario_bloqueado
			ELSE id_usuario_bloqueador
		END
		FROM bloqueo
		WHERE id_usuario_bloqueador = $1 OR id_usuario_bloqueado = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	blocked := make([]string, 0)
	for rows.Next() {
		var blockedID string
		if err := rows.Scan(&blockedID); err != nil {
			return nil, err
		}
		blocked = append(blocked, blockedID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return blocked, nil
}

type suiteFriendshipValidator struct{}

func (suiteFriendshipValidator) ValidateFriendship(context.Context, string, string, string) error {
	return nil
}

type suitePostShareSender struct{}

func (suitePostShareSender) SendPostShare(context.Context, string, string, string) (string, error) {
	return "test-message-id", nil
}

type PostAndFeedSuite struct {
	suite.Suite
	db              *gorm.DB
	sqlDB           *sql.DB
	router          *gin.Engine
	postRepo        *repositories.SQLPostRepository
	postService     *services.PostService
	commentRepo     *repositories.PostgresCommentRepository
	likeRepo        *repositories.PostgresLikeRepository
	likeService     *services.LikeService
	commentLikeRepo *repositories.PostgresCommentLikeRepository
	mediaSpy        *spyMediaCleaner
}

func TestPostAndFeedSuite(t *testing.T) {
	suite.Run(t, new(PostAndFeedSuite))
}

func resolveTestDatabaseURL(t *testing.T) string {
	t.Helper()
	if envURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); envURL != "" {
		return envURL
	}
	return "postgres://postgres:postgres@127.0.0.1:15422/meloop_test?sslmode=disable"
}

func ensureTestDatabaseExists(t *testing.T, testDSN string) {
	t.Helper()
	parsed, err := url.Parse(testDSN)
	require.NoError(t, err)

	targetDB := strings.TrimPrefix(parsed.Path, "/")
	require.Contains(t, strings.ToLower(targetDB), "test", "La base de datos de pruebas debe contener 'test' en su nombre")

	adminURL := *parsed
	adminURL.Path = "/postgres"

	adminDB, err := sql.Open("pgx", adminURL.String())
	if err != nil {
		t.Skipf("No se pudo abrir conexión administrativa PostgreSQL (%v); configura TEST_DATABASE_URL", err)
	}
	defer adminDB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := adminDB.PingContext(ctx); err != nil {
		t.Skipf("PostgreSQL no disponible localmente (%v); configura TEST_DATABASE_URL para ejecutar la suite", err)
	}

	var exists int
	err = adminDB.QueryRowContext(ctx, `SELECT 1 FROM pg_database WHERE datname = $1`, targetDB).Scan(&exists)
	if err == sql.ErrNoRows {
		_, createErr := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE %q`, targetDB))
		require.NoError(t, createErr)
	} else {
		require.NoError(t, err)
	}
}

func (s *PostAndFeedSuite) applyCleanMigrations() {
	migrationsDir := filepath.Join("..", "..", "..", "supabase", "migrations")
	entries, err := os.ReadDir(migrationsDir)
	require.NoError(s.T(), err, "Debe existir el directorio de migraciones SQL")

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, filepath.Join(migrationsDir, e.Name()))
		}
	}
	sort.Strings(files)

	for _, file := range files {
		rawSQL, readErr := os.ReadFile(file)
		require.NoError(s.T(), readErr)
		_, execErr := s.sqlDB.Exec(string(rawSQL))
		require.NoError(s.T(), execErr, "Error aplicando migración %s", filepath.Base(file))
	}

	err = s.db.AutoMigrate(&models.Like{}, &models.Comment{}, &models.CommentLike{}, &models.Post{}, &models.OutboxEvent{})
	require.NoError(s.T(), err)

	_, err = s.sqlDB.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS uq_interaccion_post_like
		ON interaccion (id_usuario, id_publicacion)
		WHERE LOWER(tipo) = 'like'
	`)
	require.NoError(s.T(), err)
}

func (s *PostAndFeedSuite) SetupSuite() {
	gin.SetMode(gin.TestMode)
	dsn := resolveTestDatabaseURL(s.T())
	ensureTestDatabaseExists(s.T(), dsn)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(s.T(), err)

	sqlDB, err := db.DB()
	require.NoError(s.T(), err)

	var dbName string
	err = sqlDB.QueryRow(`SELECT current_database()`).Scan(&dbName)
	require.NoError(s.T(), err)
	require.Contains(s.T(), strings.ToLower(dbName), "test")

	s.db = db
	s.sqlDB = sqlDB
	s.applyCleanMigrations()

	s.mediaSpy = &spyMediaCleaner{}

	blockedUsers := suiteDatabaseBlockedUsers{db: sqlDB}

	s.postRepo = repositories.NewPostRepository(sqlDB)
	s.postService = services.NewPostService(s.postRepo)
	s.postService.SetBlockedUsersProvider(blockedUsers)
	s.postService.SetSharingDependencies(suiteFriendshipValidator{}, suitePostShareSender{})
	postController := controllers.NewPostController(s.postService)

	s.likeRepo = repositories.NewPostgresLikeRepository(db)
	s.likeService = services.NewLikeService(s.likeRepo)
	likeController := controllers.NewLikeController(s.likeService, s.postService)

	s.commentRepo = repositories.NewPostgresCommentRepository(db)
	commentService := services.NewCommentService(s.commentRepo)
	commentController := controllers.NewCommentController(commentService, suiteCommentPostAccess{}, blockedUsers)

	s.commentLikeRepo = repositories.NewPostgresCommentLikeRepository(db)
	commentLikeService := services.NewCommentLikeService(s.commentLikeRepo)
	commentLikeController := controllers.NewCommentLikeController(commentLikeService)

	feedRepo := repositories.NewPostgresFeedRepository(db)
	feedService := services.NewFeedService(feedRepo, nil, blockedUsers, nil)
	feedController := controllers.NewFeedController(feedService, 480*time.Millisecond)

	interactionController := controllers.NewInteractionController(s.postService)

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(func(c *gin.Context) {
		if userID := c.GetHeader("X-User-ID"); userID != "" {
			c.Set("userID", userID)
		}
		c.Next()
	})

	testAuth := func(c *gin.Context) {
		if userID := c.GetHeader("X-User-ID"); userID != "" {
			c.Set("userID", userID)
		}
		c.Next()
	}
	routes.SetupRoutes(router, testAuth, feedController, likeController, commentController, postController, interactionController, nil)
	routes.SetupCommentLikeRoutes(router, commentLikeController, testAuth)

	s.router = router
}

func (s *PostAndFeedSuite) TearDownSuite() {
	if s.sqlDB != nil {
		_ = s.sqlDB.Close()
	}
}

func (s *PostAndFeedSuite) SetupTest() {
	s.mediaSpy.Reset()

	_, err := s.sqlDB.Exec(`
		TRUNCATE TABLE
			event_outbox,
			comentario,
			interaccion,
			publicacion,
			cancion,
			bloqueo,
			amistad,
			configuracion_privacidad,
			usuario
		RESTART IDENTITY CASCADE
	`)
	require.NoError(s.T(), err)
}

func (s *PostAndFeedSuite) createPost(authorID, content string) (*repositories.Post, error) {
	return s.postService.CreatePost(context.Background(), services.CreatePostInput{AuthorID: authorID, Content: content})
}

func (s *PostAndFeedSuite) seedUser(id, username string) string {
	if id == "" {
		id = uuid.NewString()
	}
	_, err := s.sqlDB.Exec(`
		INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
		VALUES ($1, $2, $3, $4)
	`, id, username, username+"@meloop.test", "hash-prueba-123")
	require.NoError(s.T(), err)
	return id
}

func (s *PostAndFeedSuite) seedSong(id, spotifyID, title, artist string) string {
	if id == "" {
		id = uuid.NewString()
	}
	_, err := s.sqlDB.Exec(`
		INSERT INTO cancion (id_cancion, spotify_id, titulo, artista_nombre)
		VALUES ($1, $2, $3, $4)
	`, id, spotifyID, title, artist)
	require.NoError(s.T(), err)
	return id
}

func (s *PostAndFeedSuite) seedFriendship(user1, user2, status string) {
	_, err := s.sqlDB.Exec(`
		INSERT INTO amistad (id_amistad, id_usuario_1, id_usuario_2, estado)
		VALUES ($1, $2, $3, $4)
	`, uuid.NewString(), user1, user2, status)
	require.NoError(s.T(), err)
}

func (s *PostAndFeedSuite) seedBlock(blockerID, blockedID string) {
	_, err := s.sqlDB.Exec(`
		INSERT INTO bloqueo (id_bloqueo, id_usuario_bloqueador, id_usuario_bloqueado)
		VALUES ($1, $2, $3)
	`, uuid.NewString(), blockerID, blockedID)
	require.NoError(s.T(), err)
}

func (s *PostAndFeedSuite) seedPrivacy(userID, postVisibility string) {
	_, err := s.sqlDB.Exec(`
		INSERT INTO configuracion_privacidad (id_privacidad, id_usuario, visibilidad_publicaciones)
		VALUES ($1, $2, $3)
		ON CONFLICT (id_usuario) DO UPDATE SET visibilidad_publicaciones = EXCLUDED.visibilidad_publicaciones
	`, uuid.NewString(), userID, postVisibility)
	require.NoError(s.T(), err)
}

func (s *PostAndFeedSuite) performJSON(method, path, userID string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if userID != "" {
		req.Header.Set("X-User-ID", userID)
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	return rec
}

func (s *PostAndFeedSuite) assertStatus(rec *httptest.ResponseRecorder, expected int) {
	s.Equal(expected, rec.Code, "Respuesta inesperada (%s)", rec.Body.String())
}
