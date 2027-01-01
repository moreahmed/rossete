package timelines

import (
	"context"
	"database/sql"
	"encoding/json"
	"rossete/internal/features/accounts"
	"strings"
)

func scanPreset(row scanner) (Preset, error) {
	var p Preset
	var cal []byte
	err := row.Scan(&p.ID, &p.WorldID, &p.Name, &cal, &p.Version)
	if err == nil {
		err = json.Unmarshal(cal, &p.Calendar)
	}
	return p, err
}
func (s *Service) listPresets(ctx context.Context, a accounts.Principal, w string) (any, *APIError) {
	if err := s.authorize(ctx, a, w, false); err != nil {
		return nil, err
	}
	out := builtins()
	rows, err := s.repo.db.QueryContext(ctx, `SELECT id,world_id,name,calendar,version FROM world_calendar_presets WHERE world_id=$1 AND deleted_at IS NULL ORDER BY normalized_name,id`, w)
	if err != nil {
		return nil, repositoryError(err)
	}
	defer rows.Close()
	for rows.Next() {
		p, e := scanPreset(rows)
		if e != nil {
			return nil, repositoryError(e)
		}
		out = append(out, p)
	}
	if err = rows.Err(); err != nil {
		return nil, repositoryError(err)
	}
	return map[string]any{"items": out}, nil
}
func (s *Service) preset(ctx context.Context, a accounts.Principal, w, id, method, match, correlation string, object map[string]json.RawMessage) (out result, api *APIError) {
	if api = s.authorize(ctx, a, w, true); api != nil {
		return
	}
	if id != "" && !validID(id) {
		return out, problem(400, "invalid_id", "Preset ID must be a UUID.")
	}
	for _, p := range builtins() {
		if p.ID == id {
			return out, problem(403, "immutable_preset", "Built-in calendar presets cannot be changed.")
		}
	}
	err := s.repo.transact(ctx, func(tx *sql.Tx) error {
		p := Preset{ID: uuid(), WorldID: &w, Version: 1}
		action := "calendar_preset.created"
		out.Status = 201
		if id != "" {
			var err error
			p, err = scanPreset(tx.QueryRowContext(ctx, `SELECT id,world_id,name,calendar,version FROM world_calendar_presets WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, w, id))
			if err != nil {
				return err
			}
			if method != "DELETE" {
				if e := precondition(match, p.Version); e != nil {
					return e
				}
			}
			p.Version++
			out.Status = 200
			action = "calendar_preset.updated"
		}
		if method == "DELETE" {
			if _, err := tx.ExecContext(ctx, `UPDATE world_calendar_presets SET deleted_at=now(),updated_by=$3,version=$4 WHERE world_id=$1 AND id=$2`, w, id, a.AccountID, p.Version); err != nil {
				return err
			}
			out.Status = 204
			action = "calendar_preset.deleted"
		} else {
			if e := patch(&p, object, "name", "calendar"); e != nil {
				return e
			}
			p.Name = strings.TrimSpace(p.Name)
			if !textValid(p.Name, 100) {
				return invalid("name", "Enter a name of 1-100 characters.")
			}
			if e := validateCalendar(p.Calendar); e != nil {
				return e
			}
			cal, _ := json.Marshal(p.Calendar)
			if id == "" {
				_, err := tx.ExecContext(ctx, `INSERT INTO world_calendar_presets(id,world_id,name,normalized_name,calendar,version,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7,$7)`, p.ID, w, p.Name, normalized(p.Name), string(cal), p.Version, a.AccountID)
				if err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE world_calendar_presets SET name=$3,normalized_name=$4,calendar=$5,version=$6,updated_by=$7 WHERE world_id=$1 AND id=$2`, w, p.ID, p.Name, normalized(p.Name), string(cal), p.Version, a.AccountID); err != nil {
					return err
				}
			}
		}
		out.Value = p
		out.Version = p.Version
		return audit(ctx, tx, w, p.ID, a.AccountID, action, correlation)
	})
	if err != nil {
		return result{}, repositoryError(err)
	}
	return out, nil
}
