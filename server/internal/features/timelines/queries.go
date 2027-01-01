package timelines

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"rossete/internal/features/accounts"
	"sort"
	"strconv"
	"strings"
)

type listOptions struct {
	Limit                                int
	Cursor, Query, Kind, EraID, From, To string
}
type page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}
type listCursor struct {
	Scope string   `json:"s"`
	ID    string   `json:"i"`
	Key   *instant `json:"k,omitempty"`
	Order int      `json:"o,omitempty"`
}

func cursorID(raw, scope string) (string, *APIError) {
	if raw == "" {
		return "", nil
	}
	bad := problem(400, "invalid_cursor", "This cursor is invalid for the current filters.")
	if len(raw) > 2048 {
		return "", bad
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", bad
	}
	var c listCursor
	if json.Unmarshal(b, &c) != nil || c.Scope != scope || !validID(c.ID) {
		return "", bad
	}
	return c.ID, nil
}
func cursorFor(scope, id string) *string {
	b, _ := json.Marshal(listCursor{Scope: scope, ID: id})
	v := base64.RawURLEncoding.EncodeToString(b)
	return &v
}
func scopeFor(w, id, doc string, in listOptions) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{w, id, doc, in.Query, in.Kind, in.EraID, in.From, in.To}, "|"))))
}
func (s *Service) listTimelines(ctx context.Context, a accounts.Principal, w string, in listOptions) (page[Timeline], *APIError) {
	out := page[Timeline]{Items: []Timeline{}}
	if err := s.authorize(ctx, a, w, false); err != nil {
		return out, err
	}
	tx, dbErr := s.repo.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if dbErr != nil {
		return out, repositoryError(dbErr)
	}
	defer tx.Rollback()
	scope := scopeFor(w, "", "", in)
	after, err := cursorID(in.Cursor, scope)
	if err != nil {
		return out, err
	}
	rows, e := tx.QueryContext(ctx, `SELECT id FROM timelines WHERE world_id=$1 AND deleted_at IS NULL AND ($2='' OR id::text>$2) AND position(lower($3) in lower(name))>0 ORDER BY id LIMIT $4`, w, after, in.Query, in.Limit+1)
	if e != nil {
		return out, repositoryError(e)
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return out, repositoryError(e)
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, repositoryError(e)
	}
	if len(ids) > in.Limit {
		ids = ids[:in.Limit]
		out.NextCursor = cursorFor(scope, ids[len(ids)-1])
	}
	for _, id := range ids {
		t, e := getTimeline(ctx, tx, w, id, false)
		if e != nil {
			return out, repositoryError(e)
		}
		out.Items = append(out.Items, t)
	}
	return out, nil
}
func (s *Service) get(ctx context.Context, a accounts.Principal, w, id, entry, doc string) (result, *APIError) {
	tx, err := s.repo.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return result{}, repositoryError(err)
	}
	defer tx.Rollback()
	return s.getSnapshot(ctx, tx, a, w, id, entry, doc)
}
func (s *Service) getSnapshot(ctx context.Context, q queryer, a accounts.Principal, w, id, entry, doc string) (result, *APIError) {
	if err := s.authorize(ctx, a, w, false); err != nil {
		return result{}, err
	}
	for _, v := range []string{id, entry, doc} {
		if v != "" && !validID(v) {
			return result{}, problem(400, "invalid_id", "Resource IDs must be UUIDs.")
		}
	}
	if !validID(id) {
		return result{}, missing()
	}
	if err := s.embedded(ctx, q, a, w, id, doc, false); err != nil {
		return result{}, err
	}
	t, e := getTimeline(ctx, q, w, id, false)
	if e != nil {
		return result{}, repositoryError(e)
	}
	if entry == "" {
		return result{t, t.Version, 200}, nil
	}
	all, e := entries(ctx, q, w, id)
	if e != nil {
		return result{}, repositoryError(e)
	}
	for _, v := range all {
		if v.ID == entry {
			v, err := s.project(ctx, a, w, v)
			if err != nil {
				return result{}, err
			}
			return result{v, t.Version, 200}, nil
		}
	}
	return result{}, missing()
}
func (s *Service) listEntries(ctx context.Context, a accounts.Principal, w, id, doc string, in listOptions) (page[Entry], *APIError) {
	out := page[Entry]{Items: []Entry{}}
	tx, dbErr := s.repo.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if dbErr != nil {
		return out, repositoryError(dbErr)
	}
	defer tx.Rollback()
	res, err := s.getSnapshot(ctx, tx, a, w, id, "", doc)
	if err != nil {
		return out, err
	}
	t := res.Value.(Timeline)
	if in.Kind != "" && in.Kind != "age" && in.Kind != "event" {
		return out, problem(400, "invalid_kind", "Choose age or event.")
	}
	if in.EraID != "" {
		found := false
		for _, e := range t.Eras {
			if e.ID == in.EraID {
				found = true
			}
		}
		if !found {
			return out, problem(400, "invalid_era", "Select an Era in this timeline.")
		}
	}
	var from, to *instant
	for _, f := range []struct {
		raw, name string
		dst       **instant
		upper     bool
	}{{in.From, "from", &from, false}, {in.To, "to", &to, true}} {
		if f.raw == "" {
			continue
		}
		if len(f.raw) > 512 {
			return out, problem(400, "invalid_date_filter", "Date filter is too long.")
		}
		var d Date
		if json.Unmarshal([]byte(f.raw), &d) != nil {
			return out, problem(400, "invalid_date_filter", "Date filters must be structured TimelineDate JSON.")
		}
		lo, hi, e := bounds(t, &d, f.name)
		if e != nil {
			e.Status = 400
			return out, e
		}
		if f.upper {
			lo = hi
		}
		*f.dst = &lo
	}
	if from != nil && to != nil && less(*to, *from) {
		return out, problem(400, "invalid_range", "The to filter cannot precede from.")
	}
	scope := scopeFor(w, id, doc, in)
	after, e := cursorID(in.Cursor, scope)
	if e != nil {
		return out, e
	}
	all, dbErr := entries(ctx, tx, w, id)
	if dbErr != nil {
		return out, repositoryError(dbErr)
	}
	sort.Slice(all, func(i, j int) bool {
		x, _, _ := entryBounds(t, all[i])
		y, _, _ := entryBounds(t, all[j])
		if x != y {
			return less(x, y)
		}
		if all[i].DisplayOrder != all[j].DisplayOrder {
			return all[i].DisplayOrder < all[j].DisplayOrder
		}
		return all[i].ID < all[j].ID
	})
	var anchor listCursor
	if after != "" {
		raw, _ := base64.RawURLEncoding.DecodeString(in.Cursor)
		if json.Unmarshal(raw, &anchor) != nil || anchor.Key == nil || anchor.Order < 0 {
			return out, problem(400, "invalid_cursor", "The entry cursor is invalid.")
		}
	}
	for _, entry := range all {
		if after != "" {
			key, _, err := entryBounds(t, entry)
			if err != nil {
				return out, unavailable()
			}
			if less(key, *anchor.Key) || (key == *anchor.Key && (entry.DisplayOrder < anchor.Order || (entry.DisplayOrder == anchor.Order && entry.ID <= anchor.ID))) {
				continue
			}
		}
		if in.Kind != "" && entry.Kind != in.Kind {
			continue
		}
		lo, hi, e := entryBounds(t, entry)
		if e != nil {
			return out, unavailable()
		}
		if in.EraID != "" {
			var pos int
			for _, era := range t.Eras {
				if era.ID == in.EraID {
					pos = era.Position
				}
			}
			if pos < lo[0] || pos > hi[0] {
				continue
			}
		}
		if from != nil && less(hi, *from) || to != nil && less(*to, lo) {
			continue
		}
		if len(out.Items) == in.Limit {
			last := out.Items[len(out.Items)-1]
			key, _, _ := entryBounds(t, last)
			raw, _ := json.Marshal(listCursor{Scope: scope, ID: last.ID, Key: &key, Order: last.DisplayOrder})
			encoded := base64.RawURLEncoding.EncodeToString(raw)
			out.NextCursor = &encoded
			break
		}
		projected, e := s.project(ctx, a, w, entry)
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, projected)
	}
	return out, nil
}
func parseLimit(raw string) (int, *APIError) {
	if raw == "" {
		return 25, nil
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > 100 {
		return 0, problem(400, "invalid_limit", "Limit must be 1-100.")
	}
	return n, nil
}
