package canvases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"
)

type Repository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *Repository { return &Repository{db: db} }

type canvasRepository interface {
	list(context.Context, string, bool, string, time.Time, string, bool, int) ([]Canvas, error)
	get(context.Context, string, string, bool) (Canvas, error)
	getAny(context.Context, string, string) (Canvas, bool, error)
	getScene(context.Context, string, string) (Scene, error)
	create(context.Context, Canvas, Scene, string, string, string, string) (Canvas, error)
	updateMetadata(context.Context, string, string, int, string, *string, string, string, time.Time) (Canvas, error)
	lifecycle(context.Context, string, string, int, string, string, string, bool, time.Time) (Canvas, error)
	replaceScene(context.Context, string, string, int, Scene, string, string, time.Time, func(*sql.Tx) *APIError) (Scene, error)
}

var (
	errVersionConflict     = errors.New("canvas version conflict")
	errIdempotencyConflict = errors.New("canvas idempotency conflict")
)

type rowScanner interface{ Scan(...any) error }

const canvasColumns = `id,world_id,name,description,created_by,updated_by,created_at,updated_at,metadata_version,scene_version`

func scanCanvas(row rowScanner) (Canvas, error) {
	var canvas Canvas
	err := row.Scan(&canvas.ID, &canvas.WorldID, &canvas.Name, &canvas.Description, &canvas.CreatedBy,
		&canvas.UpdatedBy, &canvas.CreatedAt, &canvas.UpdatedAt, &canvas.MetadataVersion, &canvas.SceneVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return Canvas{}, sql.ErrNoRows
	}
	return canvas, err
}

func (r *Repository) list(ctx context.Context, worldID string, archived bool, query string, cursorTime time.Time, cursorID string, hasCursor bool, limit int) ([]Canvas, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+canvasColumns+`
		FROM canvases
		WHERE world_id=$1
		  AND (($2::boolean AND deleted_at IS NOT NULL) OR (NOT $2::boolean AND deleted_at IS NULL))
		  AND ($3='' OR strpos(lower(name),lower($3)) > 0)
		  AND ($4::boolean = false OR updated_at < $5 OR (updated_at = $5 AND id > NULLIF($6, '')::uuid))
		ORDER BY updated_at DESC,id ASC LIMIT $7`,
		worldID, archived, query, hasCursor, cursorTime, cursorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Canvas, 0)
	for rows.Next() {
		canvas, err := scanCanvas(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, canvas)
	}
	return result, rows.Err()
}

func (r *Repository) get(ctx context.Context, worldID, canvasID string, archived bool) (Canvas, error) {
	state := "deleted_at IS NULL"
	if archived {
		state = "deleted_at IS NOT NULL"
	}
	return scanCanvas(r.db.QueryRowContext(ctx, `SELECT `+canvasColumns+` FROM canvases
		WHERE world_id=$1 AND id=$2 AND `+state, worldID, canvasID))
}

func (r *Repository) getAny(ctx context.Context, worldID, canvasID string) (Canvas, bool, error) {
	var canvas Canvas
	var archived bool
	err := r.db.QueryRowContext(ctx, `SELECT `+canvasColumns+`,deleted_at IS NOT NULL FROM canvases
		WHERE world_id=$1 AND id=$2`, worldID, canvasID).Scan(
		&canvas.ID, &canvas.WorldID, &canvas.Name, &canvas.Description, &canvas.CreatedBy,
		&canvas.UpdatedBy, &canvas.CreatedAt, &canvas.UpdatedAt, &canvas.MetadataVersion, &canvas.SceneVersion, &archived)
	if errors.Is(err, sql.ErrNoRows) {
		return Canvas{}, false, sql.ErrNoRows
	}
	return canvas, archived, err
}

func (r *Repository) getScene(ctx context.Context, worldID, canvasID string) (Scene, error) {
	var raw []byte
	if err := r.db.QueryRowContext(ctx, `SELECT s.scene_json FROM canvas_scenes s
		JOIN canvases c ON c.world_id=s.world_id AND c.id=s.canvas_id
		WHERE c.world_id=$1 AND c.id=$2 AND c.deleted_at IS NULL`, worldID, canvasID).Scan(&raw); err != nil {
		return Scene{}, err
	}
	var scene Scene
	if err := json.Unmarshal(raw, &scene); err != nil {
		return Scene{}, err
	}
	return scene, nil
}

func (r *Repository) create(ctx context.Context, canvas Canvas, scene Scene, actorID, idempotencyKey, request, correlation string) (Canvas, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Canvas{}, err
	}
	defer tx.Rollback()

	if idempotencyKey != "" {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
			canvas.WorldID+":"+actorID+":"+idempotencyKey); err != nil {
			return Canvas{}, err
		}
		var same bool
		var existingID string
		err := tx.QueryRowContext(ctx, `SELECT request=$4::jsonb,canvas_id FROM canvas_creation_keys
			WHERE world_id=$1 AND actor_id=$2 AND key=$3 FOR UPDATE`,
			canvas.WorldID, actorID, idempotencyKey, request).Scan(&same, &existingID)
		if err == nil {
			if !same {
				return Canvas{}, errIdempotencyConflict
			}
			existing, err := scanCanvas(tx.QueryRowContext(ctx, `SELECT `+canvasColumns+` FROM canvases WHERE world_id=$1 AND id=$2`,
				canvas.WorldID, existingID))
			if err != nil {
				return Canvas{}, err
			}
			if err := tx.Commit(); err != nil {
				return Canvas{}, err
			}
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Canvas{}, err
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO canvases (`+canvasColumns+`,deleted_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULL)`,
		canvas.ID, canvas.WorldID, canvas.Name, canvas.Description, canvas.CreatedBy, canvas.UpdatedBy,
		canvas.CreatedAt, canvas.UpdatedAt, canvas.MetadataVersion, canvas.SceneVersion)
	if err != nil {
		return Canvas{}, err
	}
	sceneJSON, err := json.Marshal(scene)
	if err != nil {
		return Canvas{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO canvas_scenes(world_id,canvas_id,schema_version,scene_json,updated_at)
		VALUES($1,$2,$3,$4::jsonb,$5)`, canvas.WorldID, canvas.ID, scene.SchemaVersion, string(sceneJSON), canvas.UpdatedAt); err != nil {
		return Canvas{}, err
	}
	if err := insertAudit(ctx, tx, canvas.WorldID, canvas.ID, actorID, "canvas.created", []string{"name", "description"}, correlation, canvas.CreatedAt); err != nil {
		return Canvas{}, err
	}
	if idempotencyKey != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO canvas_creation_keys(world_id,actor_id,key,request,canvas_id,created_at)
			VALUES($1,$2,$3,$4::jsonb,$5,$6)`, canvas.WorldID, actorID, idempotencyKey, request, canvas.ID, canvas.CreatedAt); err != nil {
			return Canvas{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Canvas{}, err
	}
	return canvas, nil
}

func (r *Repository) updateMetadata(ctx context.Context, worldID, canvasID string, expected int, name string, description *string, actorID, correlation string, now time.Time) (Canvas, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Canvas{}, err
	}
	defer tx.Rollback()
	current, err := scanCanvas(tx.QueryRowContext(ctx, `SELECT `+canvasColumns+` FROM canvases
		WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, worldID, canvasID))
	if err != nil {
		return Canvas{}, err
	}
	if current.MetadataVersion != expected {
		return Canvas{}, errVersionConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE canvases SET name=$3,description=$4,updated_by=$5,updated_at=$6,metadata_version=$7
		WHERE world_id=$1 AND id=$2`, worldID, canvasID, name, description, actorID, now, expected+1)
	if err != nil {
		return Canvas{}, err
	}
	if err := insertAudit(ctx, tx, worldID, canvasID, actorID, "canvas.updated", []string{"name", "description"}, correlation, now); err != nil {
		return Canvas{}, err
	}
	if err := tx.Commit(); err != nil {
		return Canvas{}, err
	}
	current.Name, current.Description = name, description
	current.UpdatedBy, current.UpdatedAt = actorID, now
	current.MetadataVersion++
	return current, nil
}

func (r *Repository) lifecycle(ctx context.Context, worldID, canvasID string, expected int, actorID, correlation, action string, archive bool, now time.Time) (Canvas, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Canvas{}, err
	}
	defer tx.Rollback()
	current, err := scanCanvas(tx.QueryRowContext(ctx, `SELECT `+canvasColumns+` FROM canvases
		WHERE world_id=$1 AND id=$2 AND deleted_at IS `+map[bool]string{true: "NULL", false: "NOT NULL"}[archive]+` FOR UPDATE`,
		worldID, canvasID))
	if err != nil {
		return Canvas{}, err
	}
	if current.MetadataVersion != expected {
		return Canvas{}, errVersionConflict
	}
	if archive {
		_, err = tx.ExecContext(ctx, `UPDATE canvases SET deleted_at=$3,updated_at=$3,updated_by=$4,metadata_version=$5
			WHERE world_id=$1 AND id=$2`, worldID, canvasID, now, actorID, expected+1)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE canvases SET deleted_at=NULL,updated_at=$3,updated_by=$4,metadata_version=$5
			WHERE world_id=$1 AND id=$2`, worldID, canvasID, now, actorID, expected+1)
	}
	if err != nil {
		return Canvas{}, err
	}
	if err := insertAudit(ctx, tx, worldID, canvasID, actorID, action, []string{"deletedAt"}, correlation, now); err != nil {
		return Canvas{}, err
	}
	if err := tx.Commit(); err != nil {
		return Canvas{}, err
	}
	current.UpdatedAt, current.UpdatedBy = now, actorID
	current.MetadataVersion++
	return current, nil
}

func (r *Repository) replaceScene(ctx context.Context, worldID, canvasID string, expected int, scene Scene, actorID, correlation string, now time.Time, validateReferences func(*sql.Tx) *APIError) (Scene, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Scene{}, err
	}
	defer tx.Rollback()
	var current int
	err = tx.QueryRowContext(ctx, `SELECT scene_version FROM canvases
		WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, worldID, canvasID).Scan(&current)
	if err != nil {
		return Scene{}, err
	}
	if current != expected {
		return Scene{}, errVersionConflict
	}
	if validateReferences != nil {
		if api := validateReferences(tx); api != nil {
			return Scene{}, api
		}
	}
	scene.SceneVersion = expected + 1
	raw, err := json.Marshal(scene)
	if err != nil {
		return Scene{}, err
	}
	if len(raw) > maxSceneBytes {
		return Scene{}, invalid("scene", "The serialized scene must not exceed 10 MiB.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE canvas_scenes SET schema_version=$3,scene_json=$4::jsonb,updated_at=$5
		WHERE world_id=$1 AND canvas_id=$2`, worldID, canvasID, scene.SchemaVersion, string(raw), now); err != nil {
		return Scene{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE canvases SET scene_version=$3,updated_at=$4,updated_by=$5
		WHERE world_id=$1 AND id=$2`, worldID, canvasID, scene.SceneVersion, now, actorID); err != nil {
		return Scene{}, err
	}
	if err := insertAudit(ctx, tx, worldID, canvasID, actorID, "canvas.scene_updated", []string{"scene"}, correlation, now); err != nil {
		return Scene{}, err
	}
	if err := tx.Commit(); err != nil {
		return Scene{}, err
	}
	return scene, nil
}

func insertAudit(ctx context.Context, tx *sql.Tx, worldID, canvasID, actorID, action string, fields []string, correlation string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events(id,actor_id,world_id,resource_type,resource_id,action,changed_fields,correlation_id,occurred_at)
		VALUES($1,$2,$3,'canvas',$4,$5,$6,NULLIF($7,''),$8)`,
		newUUID(), actorID, worldID, canvasID, action, pq.Array(fields), correlation, now.UTC())
	return err
}

func mapRepositoryError(err error) *APIError {
	if err == nil {
		return nil
	}
	var api *APIError
	if errors.As(err, &api) {
		return api
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return missing()
	case errors.Is(err, errVersionConflict):
		return problem(412, "precondition_failed", "This Canvas has changed. Reload before retrying; retain your draft.")
	case errors.Is(err, errIdempotencyConflict):
		return conflict("idempotency_conflict", "This Idempotency-Key was used for a different Canvas request.")
	}
	var pgErr *pq.Error
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			if strings.Contains(pgErr.Constraint, "canvases_active_name_unique") {
				return conflict("duplicate_name", "An active Canvas with this name already exists in this World.")
			}
			return conflict("conflict", "The Canvas conflicts with an existing resource.")
		case "23503":
			return invalid("references", "A referenced resource is unavailable or belongs to another World.")
		}
	}
	return unavailable()
}
