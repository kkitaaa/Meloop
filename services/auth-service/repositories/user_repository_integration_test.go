package repositories

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TEST_DATABASE_URL debe apuntar únicamente a una base de pruebas aislada.
// Si no está definida, la prueba se omite salvo que REQUIRE_TEST_DATABASE_URL=1.
func authRoleTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	url := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if url == "" {
		if os.Getenv("REQUIRE_TEST_DATABASE_URL") == "1" {
			t.Fatal("TEST_DATABASE_URL es obligatoria para la integración de GetRoleByID")
		}
		t.Skip("TEST_DATABASE_URL no definida; se omite la prueba de integración de GetRoleByID")
	}

	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parsear TEST_DATABASE_URL: %v", err)
	}
	database := strings.ToLower(config.ConnConfig.Database)
	if !strings.Contains(database, "test") {
		t.Fatalf("TEST_DATABASE_URL debe apuntar a una base de pruebas aislada; base=%q", config.ConnConfig.Database)
	}

	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("conectar a base de pruebas: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping a base de pruebas: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func authRoleTestSuffix(t *testing.T) string {
	t.Helper()

	randomBytes := make([]byte, 4)
	if _, err := rand.Read(randomBytes); err != nil {
		t.Fatalf("generar sufijo único: %v", err)
	}
	return fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(randomBytes))
}

func authRoleCleanupUsers(t *testing.T, pool *pgxpool.Pool, ids ...string) {
	t.Helper()

	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(),
			`DELETE FROM USUARIO WHERE id_usuario = ANY($1)`, ids)
		if err != nil {
			t.Errorf("limpiar usuarios de prueba: %v", err)
		}
	})
}

func authRoleInsertUser(t *testing.T, pool *pgxpool.Pool, id, username, role string, suspended bool) {
	t.Helper()

	_, err := pool.Exec(context.Background(), `
		INSERT INTO USUARIO (
			id_usuario, username, correo, contrasena_hash,
			rol, es_moderador, suspendido
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, id, username, id+"@example.test", "auth-role-hash", role, role == "moderador", suspended)
	if err != nil {
		t.Fatalf("insertar usuario de prueba %q: %v", id, err)
	}
}

func authRoleReactivateUser(t *testing.T, pool *pgxpool.Pool, id string) {
	t.Helper()

	_, err := pool.Exec(context.Background(),
		`UPDATE USUARIO SET suspendido = FALSE WHERE id_usuario = $1`, id)
	if err != nil {
		t.Fatalf("reactivar usuario de prueba %q: %v", id, err)
	}
}

func TestGetRoleByIDPostgresIntegration(t *testing.T) {
	pool := authRoleTestPool(t)
	repo := NewUserRepository(pool)
	ctx := context.Background()

	suffix := authRoleTestSuffix(t)
	activeID := "auth-role-active-" + suffix
	suspendedID := "auth-role-suspended-" + suffix
	reactivatedID := "auth-role-reactivated-" + suffix
	missingID := "auth-role-missing-" + suffix

	username := "auth-it-" + suffix

	authRoleCleanupUsers(t, pool, activeID, suspendedID, reactivatedID, missingID)
	authRoleInsertUser(t, pool, activeID, username+"-active", "moderador", false)
	authRoleInsertUser(t, pool, suspendedID, username+"-suspended", "admin", true)
	authRoleInsertUser(t, pool, reactivatedID, username+"-reactivated", "usuario", true)

	t.Run("cuenta activa devuelve el rol correspondiente", func(t *testing.T) {
		role, err := repo.GetRoleByID(ctx, activeID)
		if err != nil {
			t.Fatalf("GetRoleByID(activo) error = %v", err)
		}
		if role != "moderador" {
			t.Fatalf("GetRoleByID(activo) = %q, want %q", role, "moderador")
		}
	})

	t.Run("cuenta suspendida devuelve ErrAccountSuspended", func(t *testing.T) {
		_, err := repo.GetRoleByID(ctx, suspendedID)
		if !errors.Is(err, ErrAccountSuspended) {
			t.Fatalf("GetRoleByID(suspendido) error = %v, want ErrAccountSuspended", err)
		}
	})

	t.Run("cuenta inexistente devuelve ErrUserNotFound", func(t *testing.T) {
		_, err := repo.GetRoleByID(ctx, missingID)
		if !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("GetRoleByID(inexistente) error = %v, want ErrUserNotFound", err)
		}
	})

	t.Run("cuenta reactivada vuelve a devolver el rol correspondiente", func(t *testing.T) {
		authRoleReactivateUser(t, pool, reactivatedID)

		role, err := repo.GetRoleByID(ctx, reactivatedID)
		if err != nil {
			t.Fatalf("GetRoleByID(reactivado) error = %v", err)
		}
		if role != "usuario" {
			t.Fatalf("GetRoleByID(reactivado) = %q, want %q", role, "usuario")
		}
	})
}
