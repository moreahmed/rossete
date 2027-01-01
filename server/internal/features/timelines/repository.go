package timelines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"time"
)

type Repository struct{ db *sql.DB }

func NewPostgresRepository(db *sql.DB) *Repository { return &Repository{db} }

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
type scanner interface{ Scan(...any) error }

func repositoryError(err error) *APIError {
	var api *APIError
	if errors.As(err, &api) {
		return api
	}
	if errors.Is(err, sql.ErrNoRows) {
		return missing()
	}
	var pg *pq.Error
	if errors.As(err, &pg) {
		if pg.Code == "23505" {
			return problem(409, "duplicate_name", "An active resource with this name already exists.")
		}
		if pg.Code == "23503" {
			return invalid("references", "A referenced resource is unavailable or belongs to another World.")
		}
	}
	return unavailable()
}

const timelineColumns = `id,world_id,name,description,time_mode,calendar,created_at,updated_at,deleted_at,version`

func scanTimeline(row scanner) (Timeline, error) {
	var t Timeline
	var cal []byte
	err := row.Scan(&t.ID, &t.WorldID, &t.Name, &t.Description, &t.TimeMode, &cal, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt, &t.Version)
	if err == nil {
		err = json.Unmarshal(cal, &t.Calendar)
	}
	t.Eras = []Era{}
	return t, err
}
func getTimeline(ctx context.Context, q queryer, w, id string, lock bool) (Timeline, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	t, err := scanTimeline(q.QueryRowContext(ctx, `SELECT `+timelineColumns+` FROM timelines WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL`+suffix, w, id))
	if err != nil {
		return t, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id,timeline_id,name,start_year,end_year,suffix,position FROM timeline_eras WHERE world_id=$1 AND timeline_id=$2 ORDER BY position,id`, w, id)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Era
		if err = rows.Scan(&e.ID, &e.TimelineID, &e.Name, &e.StartYear, &e.EndYear, &e.Suffix, &e.Position); err != nil {
			return t, err
		}
		t.Eras = append(t.Eras, e)
	}
	return t, rows.Err()
}
func saveTimeline(ctx context.Context, q queryer, t Timeline, actor string, create bool) error {
	cal, _ := json.Marshal(t.Calendar)
	var err error
	if create {
		_, err = q.ExecContext(ctx, `INSERT INTO timelines (`+timelineColumns+`,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)`, t.ID, t.WorldID, t.Name, t.Description, t.TimeMode, string(cal), t.CreatedAt, t.UpdatedAt, t.DeletedAt, t.Version, actor)
	} else {
		_, err = q.ExecContext(ctx, `UPDATE timelines SET name=$3,description=$4,time_mode=$5,calendar=$6,updated_at=$7,deleted_at=$8,version=$9,updated_by=$10 WHERE world_id=$1 AND id=$2`, t.WorldID, t.ID, t.Name, t.Description, t.TimeMode, string(cal), t.UpdatedAt, t.DeletedAt, t.Version, actor)
	}
	if err != nil {
		return err
	}
	if _, err = q.ExecContext(ctx, `DELETE FROM timeline_eras WHERE world_id=$1 AND timeline_id=$2`, t.WorldID, t.ID); err != nil {
		return err
	}
	for _, e := range t.Eras {
		if _, err = q.ExecContext(ctx, `INSERT INTO timeline_eras(id,world_id,timeline_id,name,normalized_name,start_year,end_year,suffix,position) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, e.ID, t.WorldID, t.ID, e.Name, normalized(e.Name), e.StartYear, e.EndYear, e.Suffix, e.Position); err != nil {
			return err
		}
	}
	return nil
}

const entryColumns = `e.id,e.timeline_id,e.kind,e.name,e.description,e.image_media_id,e.color,e.icon,e.display_order,e.date,e.start_date,e.end_date,e.created_at,e.updated_at,e.deleted_at,e.version,COALESCE((SELECT jsonb_agg(c.card_id ORDER BY c.card_id) FROM timeline_entry_cards c WHERE c.entry_id=e.id),'[]'::jsonb)`

func scanEntry(row scanner) (Entry, error) {
	var e Entry
	var date, start, end, ids []byte
	err := row.Scan(&e.ID, &e.TimelineID, &e.Kind, &e.Name, &e.Description, &e.ImageMediaID, &e.Color, &e.Icon, &e.DisplayOrder, &date, &start, &end, &e.CreatedAt, &e.UpdatedAt, &e.DeletedAt, &e.Version, &ids)
	if err != nil {
		return e, err
	}
	for _, v := range []struct {
		b   []byte
		dst any
	}{{date, &e.Date}, {start, &e.StartDate}, {end, &e.EndDate}, {ids, &e.CardIDs}} {
		if len(v.b) > 0 {
			if err = json.Unmarshal(v.b, v.dst); err != nil {
				return e, err
			}
		}
	}
	return e, nil
}
func entries(ctx context.Context, q queryer, w, id string) ([]Entry, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+entryColumns+` FROM timeline_entries e WHERE e.world_id=$1 AND e.timeline_id=$2 AND e.deleted_at IS NULL ORDER BY e.sort_key,e.display_order,e.id`, w, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func jsonArg(v *Date) any {
	if v == nil {
		return nil
	}
	b, _ := json.Marshal(v)
	return string(b)
}
func saveEntry(ctx context.Context, q queryer, t Timeline, e Entry, actor string, create bool) error {
	lo, _, api := entryBounds(t, e)
	if api != nil {
		return api
	}
	key := []int64{}
	for _, v := range lo {
		key = append(key, int64(v))
	}
	var err error
	if create {
		_, err = q.ExecContext(ctx, `INSERT INTO timeline_entries(id,world_id,timeline_id,kind,name,description,image_media_id,color,icon,display_order,date,start_date,end_date,sort_key,created_by,updated_by,created_at,updated_at,deleted_at,version) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$15,$16,$17,$18,$19)`, e.ID, t.WorldID, t.ID, e.Kind, e.Name, e.Description, e.ImageMediaID, e.Color, e.Icon, e.DisplayOrder, jsonArg(e.Date), jsonArg(e.StartDate), jsonArg(e.EndDate), pq.Array(key), actor, e.CreatedAt, e.UpdatedAt, e.DeletedAt, e.Version)
	} else {
		_, err = q.ExecContext(ctx, `UPDATE timeline_entries SET name=$4,description=$5,image_media_id=$6,color=$7,icon=$8,display_order=$9,date=$10,start_date=$11,end_date=$12,sort_key=$13,updated_by=$14,updated_at=$15,deleted_at=$16,version=$17 WHERE world_id=$1 AND timeline_id=$2 AND id=$3`, t.WorldID, t.ID, e.ID, e.Name, e.Description, e.ImageMediaID, e.Color, e.Icon, e.DisplayOrder, jsonArg(e.Date), jsonArg(e.StartDate), jsonArg(e.EndDate), pq.Array(key), actor, e.UpdatedAt, e.DeletedAt, e.Version)
	}
	if err != nil {
		return err
	}
	if _, err = q.ExecContext(ctx, `DELETE FROM timeline_entry_cards WHERE entry_id=$1`, e.ID); err != nil {
		return err
	}
	for _, id := range e.CardIDs {
		if _, err = q.ExecContext(ctx, `INSERT INTO timeline_entry_cards(world_id,timeline_id,entry_id,card_id) VALUES($1,$2,$3,$4)`, t.WorldID, t.ID, e.ID, id); err != nil {
			return err
		}
	}
	return nil
}
func audit(ctx context.Context, q queryer, w, id, actor, action, correlation string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO audit_events(id,actor_id,world_id,resource_type,resource_id,action,changed_fields,correlation_id,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9)`, uuid(), actor, w, "timeline", id, action, pq.Array([]string{"timeline"}), correlation, time.Now().UTC())
	return err
}
func (r *Repository) transact(ctx context.Context, fn func(*sql.Tx) error) error {
	var err error
	for n := 0; n < 3; n++ {
		tx, e := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if e != nil {
			return e
		}
		err = fn(tx)
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		tx.Rollback()
		var pg *pq.Error
		if !errors.As(err, &pg) || (pg.Code != "40001" && pg.Code != "40P01") {
			return err
		}
	}
	return err
}
