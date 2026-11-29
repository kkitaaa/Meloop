package repositories

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meloop/user-service/models"
)

// ProfileRepository define las operaciones de persistencia para el diseño y personalización de perfil (RF-06, RF-07)
type ProfileRepository interface {
	GetProfile(ctx context.Context, userID string) (*models.ProfileResponse, error)
	UpdateProfile(ctx context.Context, userID string, profile *models.Profile) (*models.ProfileResponse, error)

	// Métodos para consulta de perfiles propios y de terceros (RF-06)
	GetFullProfileData(ctx context.Context, userID string) (*models.UserProfileData, error)
	IsBlocked(ctx context.Context, user1ID, user2ID string) (bool, error)
	IsFriend(ctx context.Context, user1ID, user2ID string) (bool, error)
	GetFriendshipRelation(ctx context.Context, viewerID, targetID string) (*models.FriendshipRelation, error)
	SearchUsers(ctx context.Context, viewerID, query string, limit int) ([]models.UserSearchItem, error)
}

type postgresProfileRepository struct {
	pool *pgxpool.Pool
}

// NewProfileRepository crea una nueva instancia de ProfileRepository
func NewProfileRepository(pool *pgxpool.Pool) ProfileRepository {
	return &postgresProfileRepository{pool: pool}
}

// GetProfile recupera la información de perfil desde la tabla PERFIL junto a sus preferencias musicales
func (r *postgresProfileRepository) GetProfile(ctx context.Context, userID string) (*models.ProfileResponse, error) {
	if r.pool == nil {
		return nil, errors.New("el pool de base de datos no está inicializado")
	}

	var resp models.ProfileResponse
	var bio, foto, banner, tema *string
	var coloresBytes []byte

	query := `
		SELECT u.id_usuario::text, u.username, 
		       COALESCE(p.biografia, ''), 
		       COALESCE(p.foto_perfil, ''), 
		       COALESCE(p.banner, ''), 
		       COALESCE(p.tema, 'default'), 
		       COALESCE(p.colores, '{}'::jsonb)
		FROM USUARIO u
		LEFT JOIN PERFIL p ON p.id_usuario = u.id_usuario
		WHERE u.id_usuario = $1
	`
	err := r.pool.QueryRow(ctx, query, userID).Scan(
		&resp.IDUsuario,
		&resp.Username,
		&bio,
		&foto,
		&banner,
		&tema,
		&coloresBytes,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("error al consultar perfil de usuario: %w", err)
	}

	if bio != nil {
		resp.Biografia = *bio
	}
	if foto != nil {
		resp.FotoPerfil = *foto
	}
	if banner != nil {
		resp.Banner = *banner
	}
	if tema != nil {
		resp.Tema = *tema
	} else {
		resp.Tema = "default"
	}

	resp.Colores = make(map[string]interface{})
	if len(coloresBytes) > 0 {
		_ = json.Unmarshal(coloresBytes, &resp.Colores)
	}

	// Consultar información musical asociada
	musicPrefs, err := r.getMusicalPreferences(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	resp.InformacionMusical = musicPrefs

	return &resp, nil
}

// UpdateProfile actualiza o inserta atómicamente el perfil del usuario en la tabla PERFIL dentro de una transacción
func (r *postgresProfileRepository) UpdateProfile(ctx context.Context, userID string, profile *models.Profile) (*models.ProfileResponse, error) {
	if r.pool == nil {
		return nil, errors.New("el pool de base de datos no está inicializado")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("error al iniciar transacción: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// 1. Obtener username de la tabla USUARIO (sin modificar USUARIO)
	var username string
	err = tx.QueryRow(ctx, "SELECT username FROM USUARIO WHERE id_usuario = $1", userID).Scan(&username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("error al verificar usuario: %w", err)
	}

	coloresJSON, err := json.Marshal(profile.Colores)
	if err != nil {
		coloresJSON = []byte("{}")
	}

	// 2. Insertar o actualizar exclusivamente en la tabla PERFIL
	var updatedUser models.ProfileResponse
	updatedUser.IDUsuario = userID
	updatedUser.Username = username

	var bio, foto, banner, tema *string
	var coloresBytes []byte

	idPerfil := generateRandomID()

	queryUpsert := `
		INSERT INTO PERFIL (
			id_perfil,
			id_usuario,
			biografia,
			foto_perfil,
			banner,
			tema,
			colores,
			fecha_actualizacion
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (id_usuario) DO UPDATE
		SET biografia = EXCLUDED.biografia,
		    foto_perfil = EXCLUDED.foto_perfil,
		    banner = EXCLUDED.banner,
		    tema = EXCLUDED.tema,
		    colores = EXCLUDED.colores,
		    fecha_actualizacion = NOW()
		RETURNING COALESCE(biografia, ''), 
		          COALESCE(foto_perfil, ''), 
		          COALESCE(banner, ''), 
		          COALESCE(tema, 'default'), 
		          COALESCE(colores, '{}'::jsonb)
	`
	err = tx.QueryRow(
		ctx,
		queryUpsert,
		idPerfil,
		userID,
		profile.Biografia,
		profile.FotoPerfil,
		profile.Banner,
		profile.Tema,
		coloresJSON,
	).Scan(
		&bio,
		&foto,
		&banner,
		&tema,
		&coloresBytes,
	)
	if err != nil {
		return nil, fmt.Errorf("error al persistir en la tabla PERFIL: %w", err)
	}

	if bio != nil {
		updatedUser.Biografia = *bio
	}
	if foto != nil {
		updatedUser.FotoPerfil = *foto
	}
	if banner != nil {
		updatedUser.Banner = *banner
	}
	if tema != nil {
		updatedUser.Tema = *tema
	}
	updatedUser.Colores = make(map[string]interface{})
	if len(coloresBytes) > 0 {
		_ = json.Unmarshal(coloresBytes, &updatedUser.Colores)
	}

	// 3. Si se proporcionó información musical, actualizar en PREFERENCIA_MUSICAL dentro de la misma transacción
	if profile.InformacionMusical != nil {
		preferences := []struct {
			dbType string
			values []string
		}{
			{dbType: "GENERO", values: profile.InformacionMusical.Generos},
			{dbType: "ARTISTA", values: profile.InformacionMusical.Artistas},
			{dbType: "CANCION", values: profile.InformacionMusical.Canciones},
		}
		for _, preference := range preferences {
			if err := syncProfileMusicPreferences(ctx, tx, userID, preference.dbType, preference.values); err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("error al confirmar transacción de perfil: %w", err)
	}

	// Obtener preferencias actualizadas
	updatedPrefs, err := r.getMusicalPreferences(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	updatedUser.InformacionMusical = updatedPrefs

	return &updatedUser, nil
}

func syncProfileMusicPreferences(
	ctx context.Context,
	tx pgx.Tx,
	userID string,
	dbType string,
	values []string,
) error {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`, userID, dbType); err != nil {
		return fmt.Errorf("bloquear preferencias musicales de perfil: %w", err)
	}
	if len(normalized) == 0 {
		if _, err := tx.Exec(ctx, `
			DELETE FROM PREFERENCIA_MUSICAL
			WHERE id_usuario = $1 AND UPPER(TRIM(tipo)) = $2
		`, userID, dbType); err != nil {
			return fmt.Errorf("eliminar preferencias musicales de perfil: %w", err)
		}
		return nil
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM PREFERENCIA_MUSICAL
		WHERE id_usuario = $1
		  AND UPPER(TRIM(tipo)) = $2
		  AND (spotify_id IS NULL OR TRIM(spotify_id) <> ALL($3::text[]))
	`, userID, dbType, normalized); err != nil {
		return fmt.Errorf("sincronizar preferencias musicales de perfil: %w", err)
	}

	for _, value := range normalized {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM PREFERENCIA_MUSICAL
				WHERE id_usuario = $1 AND UPPER(TRIM(tipo)) = $2 AND TRIM(spotify_id) = $3
			)
		`, userID, dbType, value).Scan(&exists); err != nil {
			return fmt.Errorf("consultar preferencia musical de perfil: %w", err)
		}
		if exists {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO PREFERENCIA_MUSICAL (id_preferencia, id_usuario, tipo, spotify_id)
			VALUES ($1, $2, $3, $4)
		`, generateRandomID(), userID, dbType, value); err != nil {
			return fmt.Errorf("insertar preferencia musical de perfil: %w", err)
		}
	}
	return nil
}

func (r *postgresProfileRepository) getMusicalPreferences(ctx context.Context, userID string, tx pgx.Tx) (*models.MusicalPreferences, error) {
	query := `
		SELECT UPPER(TRIM(tipo)), TRIM(spotify_id)
		FROM PREFERENCIA_MUSICAL
		WHERE id_usuario = $1 AND spotify_id IS NOT NULL AND TRIM(spotify_id) != ''
	`
	var rows pgx.Rows
	var err error

	if tx != nil {
		rows, err = tx.Query(ctx, query, userID)
	} else {
		rows, err = r.pool.Query(ctx, query, userID)
	}
	if err != nil {
		return nil, fmt.Errorf("error al consultar preferencias musicales: %w", err)
	}
	defer rows.Close()

	prefs := &models.MusicalPreferences{
		Generos:   make([]string, 0),
		Artistas:  make([]string, 0),
		Canciones: make([]string, 0),
	}

	for rows.Next() {
		var tipo, spotifyID string
		if err := rows.Scan(&tipo, &spotifyID); err != nil {
			return nil, err
		}

		switch tipo {
		case "GENERO":
			prefs.Generos = append(prefs.Generos, spotifyID)
		case "ARTISTA":
			prefs.Artistas = append(prefs.Artistas, spotifyID)
		case "CANCION":
			prefs.Canciones = append(prefs.Canciones, spotifyID)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return prefs, nil
}

func generateRandomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// GetFullProfileData consolida toda la información disponible del usuario para RF-06
func (r *postgresProfileRepository) GetFullProfileData(ctx context.Context, userID string) (*models.UserProfileData, error) {
	if r.pool == nil {
		return nil, errors.New("el pool de base de datos no está inicializado")
	}

	var data models.UserProfileData
	var bio, foto, banner, tema *string
	var coloresBytes []byte

	query := `
		SELECT 
			u.id_usuario::text, 
			u.username, 
			u.experiencia, 
			u.id_nivel,
			COALESCE(n.numero, u.id_nivel, 1),
			COALESCE(p.biografia, ''), 
			COALESCE(p.foto_perfil, ''), 
			COALESCE(p.banner, ''), 
			COALESCE(p.tema, 'default'), 
			COALESCE(p.colores, '{}'::jsonb)
		FROM USUARIO u
		LEFT JOIN NIVEL n ON n.id_nivel = u.id_nivel
		LEFT JOIN PERFIL p ON p.id_usuario = u.id_usuario
		WHERE u.id_usuario = $1
	`
	err := r.pool.QueryRow(ctx, query, userID).Scan(
		&data.IDUsuario,
		&data.Username,
		&data.Experiencia,
		&data.IDNivel,
		&data.NivelNumero,
		&bio,
		&foto,
		&banner,
		&tema,
		&coloresBytes,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("error al consultar perfil consolidado de usuario: %w", err)
	}

	if bio != nil {
		data.Biografia = *bio
	}
	if foto != nil {
		data.FotoPerfil = *foto
	}
	if banner != nil {
		data.Banner = *banner
	}
	if tema != nil {
		data.Tema = *tema
	} else {
		data.Tema = "default"
	}

	data.Colores = make(map[string]interface{})
	if len(coloresBytes) > 0 {
		_ = json.Unmarshal(coloresBytes, &data.Colores)
	}

	// 1. Consultar insignias (RECOMPENSA de tipo 'INSIGNIA' y habilitada = TRUE)
	data.Insignias = make([]models.InsigniaDTO, 0)
	queryInsignias := `
		SELECT i.id_recompensa, COALESCE(r.tipo, 'INSIGNIA'), i.equipada, COALESCE(i.fecha_desbloqueo, NOW())
		FROM INVENTARIO i
		JOIN RECOMPENSA r ON i.id_recompensa = r.id_recompensa
		WHERE i.id_usuario = $1
		  AND UPPER(TRIM(r.tipo)) = 'INSIGNIA'
		  AND COALESCE(r.habilitada, TRUE) = TRUE
		ORDER BY i.fecha_desbloqueo DESC, i.id_inventario ASC
	`
	rowsIns, err := r.pool.Query(ctx, queryInsignias, userID)
	if err == nil {
		for rowsIns.Next() {
			var ins models.InsigniaDTO
			if err := rowsIns.Scan(&ins.IDRecompensa, &ins.Tipo, &ins.Equipada, &ins.FechaDesbloqueo); err == nil {
				data.Insignias = append(data.Insignias, ins)
			}
		}
		rowsIns.Close()
	}

	// 2. Consultar elementos de personalización equipados (INVENTARIO con equipada = TRUE y recompensa habilitada)
	data.ElementosEquipados = make([]models.EquippedItemDTO, 0)
	queryEquipados := `
		SELECT i.id_inventario, i.id_recompensa, COALESCE(r.tipo, ''), COALESCE(i.fecha_desbloqueo, NOW())
		FROM INVENTARIO i
		JOIN RECOMPENSA r ON i.id_recompensa = r.id_recompensa
		WHERE i.id_usuario = $1
		  AND i.equipada = TRUE
		  AND COALESCE(r.habilitada, TRUE) = TRUE
		ORDER BY i.fecha_desbloqueo DESC, i.id_inventario ASC
	`
	rowsEq, err := r.pool.Query(ctx, queryEquipados, userID)
	if err == nil {
		for rowsEq.Next() {
			var eq models.EquippedItemDTO
			if err := rowsEq.Scan(&eq.IDInventario, &eq.IDRecompensa, &eq.Tipo, &eq.FechaDesbloqueo); err == nil {
				data.ElementosEquipados = append(data.ElementosEquipados, eq)
			}
		}
		rowsEq.Close()
	}

	// 3. Consultar preferencias musicales
	musicPrefs, err := r.getMusicalPreferences(ctx, userID, nil)
	if err != nil || musicPrefs == nil {
		data.InformacionMusical = &models.MusicalPreferences{
			Generos:   make([]string, 0),
			Artistas:  make([]string, 0),
			Canciones: make([]string, 0),
		}
	} else {
		data.InformacionMusical = musicPrefs
	}

	// 4. Consultar estadísticas consolidadas (publicaciones y amigos aceptados)
	queryStats := `
		SELECT 
			COALESCE((SELECT COUNT(*) FROM PUBLICACION WHERE id_usuario = $1), 0),
			COALESCE((SELECT COUNT(*) FROM AMISTAD WHERE (id_usuario_1 = $1 OR id_usuario_2 = $1) AND estado = 'ACEPTADA'), 0)
	`
	_ = r.pool.QueryRow(ctx, queryStats, userID).Scan(&data.Estadisticas.Publicaciones, &data.Estadisticas.Amigos)

	return &data, nil
}

// IsBlocked verifica si existe un bloqueo bidireccional entre dos usuarios (RN-09)
func (r *postgresProfileRepository) IsBlocked(ctx context.Context, user1ID, user2ID string) (bool, error) {
	if r.pool == nil {
		return false, errors.New("el pool de base de datos no está inicializado")
	}

	var blocked bool
	query := `
		SELECT EXISTS (
			SELECT 1 FROM BLOQUEO
			WHERE (id_usuario_bloqueador = $1 AND id_usuario_bloqueado = $2)
			   OR (id_usuario_bloqueador = $2 AND id_usuario_bloqueado = $1)
		)
	`
	err := r.pool.QueryRow(ctx, query, user1ID, user2ID).Scan(&blocked)
	if err != nil {
		return false, fmt.Errorf("error al verificar bloqueo entre usuarios: %w", err)
	}
	return blocked, nil
}

// IsFriend verifica si dos usuarios son amigos aceptados en la tabla AMISTAD
func (r *postgresProfileRepository) IsFriend(ctx context.Context, user1ID, user2ID string) (bool, error) {
	if r.pool == nil {
		return false, errors.New("el pool de base de datos no está inicializado")
	}

	var isFriend bool
	query := `
		SELECT EXISTS (
			SELECT 1 FROM AMISTAD
			WHERE ((id_usuario_1 = $1 AND id_usuario_2 = $2)
			    OR (id_usuario_1 = $2 AND id_usuario_2 = $1))
			  AND estado = 'ACEPTADA'
		)
	`
	err := r.pool.QueryRow(ctx, query, user1ID, user2ID).Scan(&isFriend)
	if err != nil {
		return false, fmt.Errorf("error al verificar amistad entre usuarios: %w", err)
	}
	return isFriend, nil
}

// GetFriendshipRelation retorna el estado real de amistad (none, friends, pending_sent, pending_received) y el id_amistad si aplica.
func (r *postgresProfileRepository) GetFriendshipRelation(ctx context.Context, viewerID, targetID string) (*models.FriendshipRelation, error) {
	if r.pool == nil {
		return nil, errors.New("el pool de base de datos no está inicializado")
	}

	var idAmistad, u1, u2, estado string
	query := `
		SELECT id_amistad::text, id_usuario_1::text, id_usuario_2::text, UPPER(TRIM(estado))
		FROM AMISTAD
		WHERE ((id_usuario_1::text = $1 AND id_usuario_2::text = $2)
		    OR (id_usuario_1::text = $2 AND id_usuario_2::text = $1))
		  AND UPPER(TRIM(estado)) IN ('PENDIENTE', 'ACEPTADA')
		ORDER BY CASE WHEN UPPER(TRIM(estado)) = 'ACEPTADA' THEN 0 ELSE 1 END, id_amistad DESC
		LIMIT 1
	`
	err := r.pool.QueryRow(ctx, query, viewerID, targetID).Scan(&idAmistad, &u1, &u2, &estado)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &models.FriendshipRelation{Status: "none"}, nil
		}
		return nil, fmt.Errorf("error al consultar relación de amistad: %w", err)
	}

	switch estado {
	case "ACEPTADA":
		return &models.FriendshipRelation{Status: "friends", IDAmistad: idAmistad}, nil
	case "PENDIENTE":
		if u1 == viewerID {
			return &models.FriendshipRelation{Status: "pending_sent", IDAmistad: idAmistad}, nil
		}
		return &models.FriendshipRelation{Status: "pending_received", IDAmistad: idAmistad}, nil
	default:
		return &models.FriendshipRelation{Status: "none"}, nil
	}
}

func escapeLikePattern(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

// SearchUsers busca usuarios reales por username excluyendo al solicitante, cuentas bloqueadas bidireccionalmente y cuentas inactivas.
func (r *postgresProfileRepository) SearchUsers(ctx context.Context, viewerID, query string, limit int) ([]models.UserSearchItem, error) {
	if r.pool == nil {
		return nil, errors.New("el pool de base de datos no está inicializado")
	}

	cleanQuery := strings.TrimSpace(query)
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	escaped := escapeLikePattern(cleanQuery)
	containsPattern := "%" + escaped + "%"
	prefixPattern := escaped + "%"

	sqlQuery := `
		SELECT
			u.id_usuario::text,
			u.username,
			COALESCE(p.foto_perfil, ''),
			COALESCE(n.numero, u.id_nivel, 1),
			COALESCE(a.id_amistad::text, ''),
			CASE
				WHEN UPPER(TRIM(COALESCE(a.estado, ''))) = 'ACEPTADA' THEN 'friends'
				WHEN UPPER(TRIM(COALESCE(a.estado, ''))) = 'PENDIENTE' AND a.id_usuario_1::text = $1 THEN 'pending_sent'
				WHEN UPPER(TRIM(COALESCE(a.estado, ''))) = 'PENDIENTE' AND a.id_usuario_2::text = $1 THEN 'pending_received'
				ELSE 'none'
			END AS friend_status
		FROM USUARIO u
		LEFT JOIN PERFIL p ON p.id_usuario = u.id_usuario
		LEFT JOIN NIVEL n ON n.id_nivel = u.id_nivel
		LEFT JOIN LATERAL (
			SELECT id_amistad, id_usuario_1, id_usuario_2, estado
			FROM AMISTAD
			WHERE ((id_usuario_1::text = $1 AND id_usuario_2 = u.id_usuario)
			    OR (id_usuario_2::text = $1 AND id_usuario_1 = u.id_usuario))
			  AND UPPER(TRIM(estado)) IN ('PENDIENTE', 'ACEPTADA')
			ORDER BY CASE WHEN UPPER(TRIM(estado)) = 'ACEPTADA' THEN 0 ELSE 1 END, id_amistad DESC
			LIMIT 1
		) a ON TRUE
		WHERE u.id_usuario::text <> $1
		  AND ($2 = '' OR u.username ILIKE $3 ESCAPE '\')
		  AND NOT EXISTS (
			SELECT 1 FROM BLOQUEO b
			WHERE (b.id_usuario_bloqueador::text = $1 AND b.id_usuario_bloqueado = u.id_usuario)
			   OR (b.id_usuario_bloqueado::text = $1 AND b.id_usuario_bloqueador = u.id_usuario)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM ACCION_MODERACION am
			WHERE am.id_usuario_afectado = u.id_usuario
			  AND UPPER(am.tipo_accion) IN ('BAN', 'SUSPENSION', 'INACTIVO', 'DESACTIVADO')
		  )
		ORDER BY
			CASE
				WHEN $2 <> '' AND LOWER(u.username) = LOWER($2) THEN 0
				WHEN $2 <> '' AND LOWER(u.username) LIKE LOWER($4) ESCAPE '\' THEN 1
				ELSE 2
			END,
			u.username ASC
		LIMIT $5
	`

	rows, err := r.pool.Query(ctx, sqlQuery, viewerID, cleanQuery, containsPattern, prefixPattern, limit)
	if err != nil {
		return nil, fmt.Errorf("error al buscar usuarios: %w", err)
	}
	defer rows.Close()

	items := make([]models.UserSearchItem, 0)
	for rows.Next() {
		var item models.UserSearchItem
		var foto string
		var nivel int
		if err := rows.Scan(
			&item.IDUsuario,
			&item.Username,
			&foto,
			&nivel,
			&item.IDAmistad,
			&item.FriendStatus,
		); err != nil {
			return nil, fmt.Errorf("error al leer resultado de búsqueda de usuarios: %w", err)
		}
		item.FotoPerfil = foto
		item.AvatarURL = foto
		lvl := nivel
		item.Nivel = &lvl
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterando búsqueda de usuarios: %w", err)
	}

	return items, nil
}
