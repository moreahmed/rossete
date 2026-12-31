package search

import (
	"context"
	"database/sql"

	"github.com/lib/pq"
)

type PostgresRepository struct{ db *sql.DB }

func NewPostgresRepository(db *sql.DB) *PostgresRepository { return &PostgresRepository{db: db} }

func (r *PostgresRepository) ValidCardType(ctx context.Context, world, id string) (bool, error) {
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM card_types WHERE id=$1 AND status='active' AND (world_id IS NULL OR world_id=$2))`, id, world).Scan(&ok)
	return ok, err
}

func (r *PostgresRepository) Search(ctx context.Context, world string, f Filter, ids []string, cursor pageCursor) ([]Result, bool, error) {
	terms := plainTerms(f.Query)
	// The authorization boundary is materialized before query matching and rank.
	// Canonical joins also suppress deleted/archived or newly moved targets even
	// while their projection update is waiting in the durable queue.
	rows, err := r.db.QueryContext(ctx, `WITH mode AS (
	 -- PostgreSQL also recognizes operators beside punctuation; its parser is
	 -- authoritative even when the client's whitespace tokenizer misses one.
	 SELECT $10 AND websearch_to_tsquery('simple',$2)::text !~ '[|!]' AS broad
	), authorized AS MATERIALIZED (
	 SELECT p.*,mode.broad,COALESCE(c.parent_document_id,n.parent_id)::text AS parent_id,
	 COALESCE(c.type_id::text,'') AS card_type_id, COALESCE(t.name,'') AS card_type_name
	 FROM search_documents p CROSS JOIN mode
	 LEFT JOIN cards c ON p.resource_kind='card' AND c.id=p.resource_id AND c.world_id=p.world_id
	 LEFT JOIN card_types t ON t.id=c.type_id AND t.status='active'
	 LEFT JOIN document_nodes n ON p.resource_kind IN ('document','folder') AND n.id=p.resource_id AND n.world_id=p.world_id
	 WHERE p.world_id=$1 AND
	 ((p.resource_kind='card' AND c.status='active' AND (c.parent_document_id IS NULL OR c.parent_document_id=ANY($3::uuid[])))
	 OR (p.resource_kind IN ('document','folder') AND n.status='active' AND n.id=ANY($3::uuid[])))
	 AND (COALESCE(cardinality($4::text[]),0)=0 OR p.resource_kind=ANY($4::text[]))
	 AND ($5='' OR c.type_id::text=$5)
	), evaluated AS (
	 SELECT a.*,m.*,
	 search_vector @@ websearch_to_tsquery('simple',$2) AS full_match,
	 to_tsvector('simple',title) @@ websearch_to_tsquery('simple',$2) AS title_full_match,
	 to_tsvector('simple',aliases) @@ websearch_to_tsquery('simple',$2) AS alias_full_match
	 FROM authorized a
	 CROSS JOIN LATERAL (
	   SELECT bool_and(greatest(tq,aq,bq)>0) AS terms_match,
	     bool_and(tq=3) AS title_literal, bool_and(aq=3) AS alias_literal,
	     bool_and(greatest(tq,aq,bq)=3) AS all_literal,
	     COALESCE(sum(tq),0) AS title_quality,COALESCE(sum(aq),0) AS alias_quality,
	     COALESCE(sum(bq),0) AS body_quality,
	     COALESCE(avg(greatest(tq,aq,bq)),0) AS quality
	   FROM (
	     SELECT
	       CASE WHEN strpos(lower(a.title),lower(term))>0 THEN 3.0
	         WHEN fuzzy AND search_word_similarity(lower(term),lower(a.title))>=threshold
	         THEN search_word_similarity(lower(term),lower(a.title)) ELSE 0.0 END AS tq,
	       CASE WHEN strpos(lower(a.aliases),lower(term))>0 THEN 3.0
	         WHEN fuzzy AND search_word_similarity(lower(term),lower(a.aliases))>=threshold
	         THEN search_word_similarity(lower(term),lower(a.aliases)) ELSE 0.0 END AS aq,
	       CASE WHEN strpos(lower(a.body_text),lower(term))>0 THEN 3.0
	         WHEN fuzzy AND search_word_similarity(lower(term),lower(a.body_text))>=threshold
	         THEN search_word_similarity(lower(term),lower(a.body_text)) ELSE 0.0 END AS bq
	     FROM (
	       SELECT term,char_length(term)>=4 AND term ~ '^[[:alnum:]]+$' AS fuzzy,
	         CASE WHEN char_length(term)=4 THEN 0.35 ELSE 0.4 END AS threshold
	       FROM unnest($11::text[]) AS terms(term)
	     ) query_terms
	   ) term_matches
	 ) m
	), ranked AS (
	 SELECT e.*,
	 (CASE WHEN lower(title)=lower($2) THEN 1000.0
	   WHEN (broad AND title_literal) OR (NOT broad AND title_full_match) THEN 800.0
	   WHEN (broad AND alias_literal) OR (NOT broad AND alias_full_match) THEN 650.0
	   WHEN full_match AND (NOT broad OR all_literal) THEN 500.0
	   WHEN broad AND all_literal THEN 400.0 ELSE 100.0 END
	   +LEAST(ts_rank_cd(search_vector,websearch_to_tsquery('simple',$2)),1)
	   +quality)::double precision AS score,
	 CASE WHEN broad THEN CASE
	   WHEN title_quality>0 AND title_quality>=alias_quality AND title_quality>=body_quality THEN 'title'
	   WHEN alias_quality>0 AND alias_quality>=body_quality THEN 'alias' ELSE 'content' END
	   WHEN title_full_match OR lower(title)=lower($2) THEN 'title'
	   WHEN alias_full_match THEN 'alias' ELSE 'content' END AS matched_in
	 FROM evaluated e WHERE CASE WHEN broad THEN terms_match ELSE full_match END
	), paged AS MATERIALIZED (
	 SELECT * FROM ranked WHERE ($6='' OR score<$7 OR (score=$7 AND (resource_kind,resource_id::text)>($8,$6)))
	 ORDER BY score DESC,resource_kind,resource_id LIMIT $9
	)
	SELECT resource_kind,resource_id,title,
	 CASE WHEN broad THEN search_excerpt(CASE matched_in WHEN 'title' THEN title WHEN 'alias' THEN aliases ELSE body_text END,$11::text[])
	 ELSE left(ts_headline('simple',CASE matched_in WHEN 'title' THEN title WHEN 'alias' THEN aliases ELSE body_text END,
	 websearch_to_tsquery('simple',$2),'StartSel="", StopSel="", MaxWords=45, MinWords=15, MaxFragments=1'),600) END,
	 score,source_updated_at,COALESCE(parent_id,''),card_type_id,card_type_name,matched_in
	 FROM paged ORDER BY score DESC,resource_kind,resource_id`, world, f.Query, pq.Array(ids), pq.Array(f.Kinds), f.CardTypeID, cursor.ID, cursor.Score, cursor.Kind, f.Limit+1, len(terms) > 0, pq.Array(terms))
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := make([]Result, 0, f.Limit+1)
	for rows.Next() {
		var item Result
		if err := rows.Scan(&item.Kind, &item.ID, &item.Title, &item.Snippet, &item.Score, &item.UpdatedAt, &item.parentID, &item.CardTypeID, &item.CardTypeName, &item.MatchedIn); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	var pending bool
	err = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM search_index_outbox o
	 LEFT JOIN cards c ON o.resource_kind='card' AND c.id=o.resource_id AND c.world_id=o.world_id
	 WHERE o.world_id=$1 AND ((o.resource_kind='document' AND o.resource_id=ANY($2::uuid[]))
	 OR (o.resource_kind='card' AND c.status='active' AND (c.parent_document_id IS NULL OR c.parent_document_id=ANY($2::uuid[])))))`, world, pq.Array(ids)).Scan(&pending)
	return items, pending, err
}
