package repositories_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/meloop/post-service/config"
	"github.com/meloop/post-service/controllers"
	"github.com/meloop/post-service/models"
	"github.com/meloop/post-service/repositories"
	"github.com/meloop/post-service/services"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedPersonalizationIntegration_PostgreSQLAndRedis(t *testing.T) {
	databaseURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if databaseURL == "" {
		databaseURL = "postgres://postgres:postgres@127.0.0.1:15422/meloop_test?sslmode=disable"
	}

	if err := ensureTestDatabaseExists(databaseURL); err != nil {
		t.Skipf("PostgreSQL local no disponible para integración (%v)", err)
	}

	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatalf("error abriendo GORM sobre base de pruebas: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("error obteniendo *sql.DB: %v", err)
	}
	defer sqlDB.Close()

	var currentDB string
	if err := sqlDB.QueryRowContext(context.Background(), `SELECT current_database()`).Scan(&currentDB); err != nil {
		t.Fatalf("error verificando base de datos actual: %v", err)
	}
	if !strings.Contains(strings.ToLower(currentDB), "test") {
		t.Fatalf("TEST_DATABASE_URL debe apuntar a una base de datos de pruebas (*test*), actual: %q", currentDB)
	}

	if err := applyExistingMigrationsForTest(sqlDB); err != nil {
		t.Fatalf("error aplicando migraciones SQL existentes: %v", err)
	}
	if err := db.AutoMigrate(&models.Like{}, &models.Comment{}, &models.CommentLike{}, &models.Post{}, &models.OutboxEvent{}); err != nil {
		t.Fatalf("error ejecutando AutoMigrate: %v", err)
	}

	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	viewerID := "rf26-viewer-" + runID
	authorPopID := "rf26-author-pop-" + runID
	authorRockID := "rf26-author-rock-" + runID
	songPopID := "rf26-song-pop-" + runID
	songRockID := "rf26-song-rock-" + runID
	prefID := "rf26-pref-rock-" + runID
	postPopID := uuid.NewString()
	postRockID := uuid.NewString()
	likePopID := uuid.NewString()
	commentRockID := uuid.NewString()

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = sqlDB.ExecContext(ctx, `DELETE FROM comentario WHERE id_publicacion IN ($1, $2)`, postPopID, postRockID)
		_, _ = sqlDB.ExecContext(ctx, `DELETE FROM interaccion WHERE id_publicacion IN ($1, $2)`, postPopID, postRockID)
		_, _ = sqlDB.ExecContext(ctx, `DELETE FROM publicacion WHERE id_publicacion IN ($1, $2)`, postPopID, postRockID)
		_, _ = sqlDB.ExecContext(ctx, `DELETE FROM preferencia_musical WHERE id_preferencia = $1`, prefID)
		_, _ = sqlDB.ExecContext(ctx, `DELETE FROM cancion WHERE id_cancion IN ($1, $2)`, songPopID, songRockID)
		_, _ = sqlDB.ExecContext(ctx, `DELETE FROM usuario WHERE id_usuario IN ($1, $2, $3)`, viewerID, authorPopID, authorRockID)
	})

	ctx := context.Background()
	for _, u := range []struct {
		id, username string
	}{
		{viewerID, "viewer_" + runID},
		{authorPopID, "pop_" + runID},
		{authorRockID, "rock_" + runID},
	} {
		if _, err := sqlDB.ExecContext(ctx, `
			INSERT INTO usuario (id_usuario, username, correo, contrasena_hash)
			VALUES ($1, $2, $3, 'hash-test')
		`, u.id, u.username, u.id+"@meloop.test"); err != nil {
			t.Fatalf("insert usuario %s: %v", u.id, err)
		}
	}

	// Preferencia musical por "rock" en Supabase (PREFERENCIA_MUSICAL existente)
	if _, err := sqlDB.ExecContext(ctx, `
		INSERT INTO preferencia_musical (id_preferencia, id_usuario, tipo, spotify_id)
		VALUES ($1, $2, 'GENERO', 'rock')
	`, prefID, viewerID); err != nil {
		t.Fatalf("insert preferencia_musical: %v", err)
	}

	// Dos canciones usando estrictamente las columnas actuales de CANCION
	if _, err := sqlDB.ExecContext(ctx, `
		INSERT INTO cancion (id_cancion, spotify_id, titulo, artista_nombre)
		VALUES
			($1, 'sp-pop-001', 'Summer Synth', 'Synth Wave'),
			($2, 'sp-rock-001', 'Rock Anthem - Electric Stage', 'The Rock Amplifiers')
	`, songPopID, songRockID); err != nil {
		t.Fatalf("insert cancion: %v", err)
	}

	now := time.Now().UTC()
	// Post Pop más reciente (hace 15 minutos)
	if _, err := sqlDB.ExecContext(ctx, `
		INSERT INTO publicacion (id_publicacion, id_usuario, id_cancion, texto, fecha_creacion)
		VALUES ($1, $2, $3, 'Escuchando pop sintetizado', $4)
	`, postPopID, authorPopID, songPopID, now.Add(-15*time.Minute)); err != nil {
		t.Fatalf("insert postPop: %v", err)
	}

	// Post Rock hace 90 minutos (debe rankear 1ro en modo personalizado para usuario con preferencia "rock")
	if _, err := sqlDB.ExecContext(ctx, `
		INSERT INTO publicacion (id_publicacion, id_usuario, id_cancion, texto, fecha_creacion)
		VALUES ($1, $2, $3, 'Guitarra rock en vivo', $4)
	`, postRockID, authorRockID, songRockID, now.Add(-90*time.Minute)); err != nil {
		t.Fatalf("insert postRock: %v", err)
	}

	// Interacciones reales (like y comentario)
	if _, err := sqlDB.ExecContext(ctx, `
		INSERT INTO interaccion (id_interaccion, id_usuario, id_publicacion, tipo, fecha_creacion)
		VALUES ($1, $2, $3, 'like', $4)
	`, likePopID, viewerID, postPopID, now.Add(-10*time.Minute)); err != nil {
		t.Fatalf("insert like: %v", err)
	}

	if _, err := sqlDB.ExecContext(ctx, `
		INSERT INTO comentario (id_comentario, id_publicacion, id_usuario, texto, fecha_creacion)
		VALUES ($1, $2, $3, 'Tremendo solo de guitarra!', $4)
	`, commentRockID, postRockID, viewerID, now.Add(-5*time.Minute)); err != nil {
		t.Fatalf("insert comentario: %v", err)
	}

	// Configuramos Redis real si está activo en el entorno
	redisURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
	if redisURL == "" {
		redisURL = "redis://127.0.0.1:6379/0"
	}
	feedCache := repositories.NewRedisFeedCache(redisURL, strings.TrimSpace(os.Getenv("REDIS_PASSWORD")), 30*time.Second, 60*time.Second)
	defer feedCache.Close()
	if pingErr := feedCache.Ping(ctx); pingErr == nil {
		feedCache.InvalidateUserFeed(ctx, viewerID)
		t.Cleanup(func() {
			feedCache.InvalidateUserFeed(context.Background(), viewerID)
		})
	} else {
		t.Logf("Redis con autenticación o no accesible (%v); se continúa probando degradación transparente", pingErr)
	}

	t.Setenv("FEED_WEIGHTS_FILE", filepath.Join("..", "config", "feed_weights.json"))
	cfg := config.Load()

	feedRepo := repositories.NewPostgresFeedRepository(db)
	feedService := services.NewFeedService(feedRepo, cfg.FeedWeights)
	feedService.SetCache(feedCache)
	feedController := controllers.NewFeedController(feedService)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/v1/feed", feedController.GetMainFeed)

	// 1. Petición al feed personalizado (por defecto): postRock debe ir primero y dentro del umbral (< 500ms)
	start := time.Now()
	req := httptest.NewRequest(http.MethodGet, "/v1/feed?page=1&limit=10", nil)
	req.Header.Set("X-User-ID", viewerID)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	elapsed := time.Since(start)

	if rec.Code != http.StatusOK {
		t.Fatalf("status HTTP inesperado: %d (%s)", rec.Code, rec.Body.String())
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("latencia excedió el umbral de 500ms: %v", elapsed)
	}

	var resp struct {
		Mode string            `json:"mode"`
		Data []models.FeedPost `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("error decodificando respuesta: %v", err)
	}
	if resp.Mode != models.FeedModePersonalized {
		t.Fatalf("modo esperado 'personalized', obtenido %q", resp.Mode)
	}
	if len(resp.Data) < 2 {
		t.Fatalf("se esperaban al menos 2 publicaciones en el feed, obtenidas %d", len(resp.Data))
	}
	if resp.Data[0].ID != postRockID {
		t.Fatalf("se esperaba que la publicación de rock (%s) apareciera primero, pero apareció %s (score=%.4f vs %.4f)",
			postRockID, resp.Data[0].ID, resp.Data[0].Score, resp.Data[1].Score)
	}

	// 2. Petición con ?mode=recent: postPop (más reciente) debe aparecer antes que postRock
	reqRecent := httptest.NewRequest(http.MethodGet, "/v1/feed?mode=recent&page=1&limit=10", nil)
	reqRecent.Header.Set("X-User-ID", viewerID)
	recRecent := httptest.NewRecorder()
	router.ServeHTTP(recRecent, reqRecent)

	if recRecent.Code != http.StatusOK {
		t.Fatalf("status HTTP inesperado en mode=recent: %d", recRecent.Code)
	}
	var respRecent struct {
		Mode string            `json:"mode"`
		Data []models.FeedPost `json:"data"`
	}
	if err := json.Unmarshal(recRecent.Body.Bytes(), &respRecent); err != nil {
		t.Fatalf("error decodificando respuesta mode=recent: %v", err)
	}
	if respRecent.Mode != models.FeedModeRecent || len(respRecent.Data) < 2 || respRecent.Data[0].ID != postPopID {
		t.Fatalf("en mode=recent se esperaba postPop (%s) primero, obtenido: %+v", postPopID, respRecent.Data)
	}
}

func ensureTestDatabaseExists(databaseURL string) error {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return err
	}
	targetDB := strings.TrimPrefix(parsed.Path, "/")
	if targetDB == "" {
		return fmt.Errorf("nombre de base de datos vacío en URL")
	}

	adminURL := *parsed
	adminURL.Path = "/postgres"

	adminDB, err := sql.Open("pgx", adminURL.String())
	if err != nil {
		return err
	}
	defer adminDB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var exists int
	err = adminDB.QueryRowContext(ctx, `SELECT 1 FROM pg_database WHERE datname = $1`, targetDB).Scan(&exists)
	if err == sql.ErrNoRows {
		_, err = adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE "%s"`, strings.ReplaceAll(targetDB, `"`, `""`)))
	}
	return err
}

func applyExistingMigrationsForTest(sqlDB *sql.DB) error {
	migrationsDir := filepath.Join("..", "..", "..", "supabase", "migrations")
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		return err
	}

	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, filepath.Join(migrationsDir, entry.Name()))
		}
	}
	sort.Strings(files)

	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("leer migración %s: %w", file, err)
		}
		if _, err := sqlDB.ExecContext(context.Background(), string(raw)); err != nil {
			return fmt.Errorf("ejecutar migración %s: %w", filepath.Base(file), err)
		}
	}
	return nil
}
