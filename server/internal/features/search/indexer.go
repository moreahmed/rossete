package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"rossete/internal/features/cards"
	"rossete/internal/features/contentblocks"
	"rossete/internal/features/documents"
)

type projection struct {
	world, kind, id, title, aliases, body string
	dependency                            string
	version                               int64
	updated                               time.Time
}

var markup = regexp.MustCompile(`<[^>]*>`)

func plain(value string) string {
	return strings.Join(strings.Fields(html.UnescapeString(markup.ReplaceAllString(value, " "))), " ")
}

// Only the text provider's declared ProseMirror text nodes are searchable.
// Attributes, opaque providers, marks, media URLs and reference IDs are ignored.
func proseText(value any, depth int) string {
	if depth > 50 {
		return ""
	}
	node, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	kind, _ := node["type"].(string)
	if kind == "text" {
		text, _ := node["text"].(string)
		return plain(text)
	}
	if kind == "cardMention" {
		attrs, _ := node["attrs"].(map[string]any)
		label, _ := attrs["label"].(string)
		return plain(label)
	}
	switch kind {
	case "doc", "paragraph", "heading", "blockquote", "bulletList", "orderedList", "listItem", "codeBlock":
	default:
		return ""
	}
	children, _ := node["content"].([]any)
	parts := make([]string, 0, len(children))
	for _, child := range children {
		parts = append(parts, proseText(child, depth+1))
	}
	return strings.Join(parts, " ")
}

func cardText(card cards.Card, typ cards.CardType) string {
	parts := []string{}
	if typ.Status == cards.CardTypeStatusActive {
		parts = append(parts, typ.Name)
		for _, subtype := range typ.Subtypes {
			if card.SubtypeID != nil && subtype.ID == *card.SubtypeID && subtype.Status == cards.CardSubtypeStatusActive {
				parts = append(parts, subtype.Name)
			}
		}
		for _, def := range typ.PropertyDefinitions {
			if def.Kind == cards.PropertyKindText || def.Kind == cards.PropertyKindOption {
				if text, ok := card.Properties[def.Key].(string); ok {
					parts = append(parts, text)
				}
			}
		}
	}
	for _, block := range card.ContentBlocks {
		if block.Type == "text" {
			for _, key := range []string{"text", "content"} {
				if text, ok := block.Data[key].(string); ok {
					parts = append(parts, text)
				}
			}
		}
	}
	return plain(strings.Join(parts, " "))
}

func loadProjection(ctx context.Context, tx *sql.Tx, kind, id string) (projection, error) {
	var p projection
	if kind == "card" {
		var raw, typeRaw []byte
		err := tx.QueryRowContext(ctx, `SELECT row_to_json(c),COALESCE(row_to_json(t)::text,'null') FROM cards c LEFT JOIN card_types t ON t.id=c.type_id WHERE c.id=$1`, id).Scan(&raw, &typeRaw)
		if err != nil {
			return p, err
		}
		// SQL column names use underscores; decode canonical fields explicitly.
		var source struct {
			ID            string
			WorldID       string `json:"world_id"`
			Name          string
			Aliases       []string
			Properties    map[string]any
			ContentBlocks []cards.ContentBlock `json:"content_blocks"`
			Status        string
			Version       int
			Updated       time.Time `json:"updated_at"`
			SubtypeID     *string   `json:"subtype_id"`
		}
		if err := json.Unmarshal(raw, &source); err != nil {
			return p, err
		}
		if source.Status != "active" {
			return p, sql.ErrNoRows
		}
		var typ struct {
			ID          string
			Name        string
			Status      cards.CardTypeStatus
			Version     int
			Subtypes    []cards.CardSubtype
			Definitions []cards.CardPropertyDefinition `json:"property_definitions"`
		}
		if err := json.Unmarshal(typeRaw, &typ); err != nil {
			return p, err
		}
		card := cards.Card{Properties: source.Properties, ContentBlocks: source.ContentBlocks, SubtypeID: source.SubtypeID}
		ct := cards.CardType{Name: typ.Name, Status: typ.Status, Subtypes: typ.Subtypes, PropertyDefinitions: typ.Definitions}
		return projection{world: source.WorldID, kind: kind, id: id, title: source.Name, aliases: strings.Join(source.Aliases, " "), body: cardText(card, ct), version: int64(source.Version), dependency: typ.ID + ":" + strconv.Itoa(typ.Version), updated: source.Updated}, nil
	}
	var contentVersion int64
	err := tx.QueryRowContext(ctx, `SELECT n.world_id,n.kind,n.id,n.name,n.version+COALESCE(s.version,0),GREATEST(n.updated_at,COALESCE(s.updated_at,n.updated_at)) FROM document_nodes n LEFT JOIN document_content_state s ON s.document_id=n.id WHERE n.id=$1 AND n.status='active'`, id).Scan(&p.world, &p.kind, &p.id, &p.title, &contentVersion, &p.updated)
	if err != nil {
		return p, err
	}
	p.version = contentVersion
	rows, err := tx.QueryContext(ctx, `SELECT data FROM document_content_blocks WHERE document_id=$1 AND type=$2 AND schema_version=1 ORDER BY position,id`, id, contentblocks.BlockTypeText)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	parts := []string{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return p, err
		}
		var data map[string]any
		if err := json.Unmarshal(raw, &data); err != nil {
			return p, err
		}
		parts = append(parts, proseText(data["content"], 0))
	}
	p.body = plain(strings.Join(parts, " "))
	return p, rows.Err()
}

// ProcessOne holds the coalesced queue row while loading the current canonical
// version. Concurrent writers enqueue again after this transaction commits.
func (r *PostgresRepository) ProcessOne(ctx context.Context) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var kind, id, world string
	err = tx.QueryRowContext(ctx, `SELECT resource_kind,resource_id,world_id FROM search_index_outbox WHERE available_at<=now() ORDER BY queued_at,resource_kind,resource_id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&kind, &id, &world)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p, err := loadProjection(ctx, tx, kind, id)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `DELETE FROM search_documents WHERE world_id=$1 AND resource_id=$2`, world, id)
	} else if err == nil {
		// Queue-row serialization guarantees this is the current canonical
		// source. Dependency versions can decrease when a Card changes type.
		_, err = tx.ExecContext(ctx, `INSERT INTO search_documents(world_id,resource_kind,resource_id,title,aliases,body_text,search_vector,source_version,source_updated_at,dependency_version)
		VALUES($1,$2,$3,$4,$5,$6,setweight(to_tsvector('simple',$4),'A')||setweight(to_tsvector('simple',$5),'B')||setweight(to_tsvector('simple',$6),'C'),$7,$8,$9)
		ON CONFLICT(world_id,resource_kind,resource_id) DO UPDATE SET title=EXCLUDED.title,aliases=EXCLUDED.aliases,body_text=EXCLUDED.body_text,search_vector=EXCLUDED.search_vector,source_version=EXCLUDED.source_version,dependency_version=EXCLUDED.dependency_version,source_updated_at=EXCLUDED.source_updated_at,indexed_at=now()`, p.world, p.kind, p.id, p.title, p.aliases, p.body, p.version, p.updated, p.dependency)
	}
	if err != nil {
		// A statement failure aborts PostgreSQL transactions: persist the retry
		// only after rollback, leaving the canonical save entirely unaffected.
		tx.Rollback()
		_, retryErr := r.db.ExecContext(ctx, `UPDATE search_index_outbox SET attempts=attempts+1,available_at=now()+make_interval(secs=>LEAST(300,5*(attempts+1))) WHERE resource_kind=$1 AND resource_id=$2`, kind, id)
		if retryErr != nil {
			return true, retryErr
		}
		return true, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM search_index_outbox WHERE resource_kind=$1 AND resource_id=$2`, kind, id); err != nil {
		return true, err
	}
	return true, tx.Commit()
}

// Reconcile repairs a bounded batch of missing/stale canonical projections.
// Events are identifiers, so duplicate or out-of-order delivery loads the
// latest committed source rather than replaying stale content payloads.
func (r *PostgresRepository) Reconcile(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO search_index_outbox(resource_kind,resource_id,world_id) SELECT * FROM (
	SELECT 'card',c.id,c.world_id FROM cards c LEFT JOIN card_types t ON t.id=c.type_id
	LEFT JOIN search_documents p ON p.resource_kind='card' AND p.resource_id=c.id AND p.world_id=c.world_id
	WHERE ((c.status='active' AND (p.resource_id IS NULL OR p.source_version<>c.version OR p.dependency_version<>COALESCE(t.id::text,'')||':'||COALESCE(t.version,0)::text)) OR (c.status<>'active' AND p.resource_id IS NOT NULL))
	AND NOT EXISTS(SELECT 1 FROM search_index_outbox o WHERE o.resource_kind='card' AND o.resource_id=c.id)
	UNION ALL
	SELECT 'document',n.id,n.world_id FROM document_nodes n LEFT JOIN document_content_state s ON s.document_id=n.id
	LEFT JOIN search_documents p ON p.resource_kind=n.kind AND p.resource_id=n.id AND p.world_id=n.world_id
	WHERE ((n.status='active' AND (p.resource_id IS NULL OR p.source_version<>n.version+COALESCE(s.version,0))) OR (n.status<>'active' AND p.resource_id IS NOT NULL))
	AND NOT EXISTS(SELECT 1 FROM search_index_outbox o WHERE o.resource_kind='document' AND o.resource_id=n.id)
	LIMIT 1000) repairs
	ON CONFLICT(resource_kind,resource_id) DO NOTHING`)
	return err
}

func (r *PostgresRepository) RunIndexer(ctx context.Context, logger *log.Logger) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	reconcile := time.NewTicker(5 * time.Minute)
	defer reconcile.Stop()
	work := func() {
		for i := 0; i < 100; i++ {
			if ctx.Err() != nil {
				return
			}
			processed, err := r.ProcessOne(ctx)
			if err != nil {
				if logger != nil {
					logger.Printf("search indexing retry pending")
				}
				return
			}
			if !processed {
				return
			}
		}
	}
	work()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			work()
		case <-reconcile.C:
			if err := r.Reconcile(ctx); err != nil && logger != nil {
				logger.Printf("search reconciliation unavailable")
			}
			if logger != nil {
				var pending, retries int64
				var lag float64
				if err := r.db.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(attempts),0),COALESCE(EXTRACT(EPOCH FROM now()-min(queued_at)),0) FROM search_index_outbox`).Scan(&pending, &retries, &lag); err == nil {
					logger.Printf("search index pending=%d retry_count=%d oldest_lag_seconds=%.1f", pending, retries, lag)
				}
			}
		}
	}
}

var _ DocumentScope = (*documents.Service)(nil)
