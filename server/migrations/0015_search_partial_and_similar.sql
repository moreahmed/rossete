-- pg_trgm is a trusted PostgreSQL extension. Keep a new installation in the
-- shared public schema so disposable application schemas never own/drop it.
-- Existing installations remain in their original schema.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

DO $$
DECLARE extension_schema TEXT;
BEGIN
    SELECT n.nspname INTO extension_schema
    FROM pg_extension e JOIN pg_namespace n ON n.oid=e.extnamespace
    WHERE e.extname='pg_trgm';
    EXECUTE format($function$
        CREATE FUNCTION search_word_similarity(term TEXT, source TEXT)
        RETURNS REAL LANGUAGE SQL IMMUTABLE STRICT PARALLEL SAFE
        AS %L
    $function$,format('SELECT %I.strict_word_similarity($1,$2)',extension_schema));
END;
$$;

-- Locate a literal fragment first, otherwise the closest whole word. This
-- runs on the already-authorized, paginated rows, never on hidden candidates.
CREATE FUNCTION search_excerpt(source TEXT, terms TEXT[]) RETURNS TEXT
LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
DECLARE
    term TEXT;
    word TEXT;
    anchor INTEGER := 0;
    candidate INTEGER;
    start_at INTEGER;
    excerpt TEXT;
BEGIN
    FOREACH term IN ARRAY terms LOOP
        candidate := strpos(lower(source),lower(term));
        IF candidate>0 AND (anchor=0 OR candidate<anchor) THEN anchor:=candidate; END IF;
    END LOOP;
    IF anchor=0 THEN
        SELECT words.value INTO word
        FROM regexp_split_to_table(source,'[^[:alnum:]]+') AS words(value)
        CROSS JOIN unnest(terms) AS query(term)
        WHERE words.value<>'' AND char_length(query.term)>=4
        ORDER BY search_word_similarity(lower(query.term),lower(words.value)) DESC,
                 strpos(lower(source),lower(words.value)),words.value
        LIMIT 1;
        anchor:=COALESCE(NULLIF(strpos(lower(source),lower(word)),0),1);
    END IF;
    start_at:=greatest(1,anchor-100);
    excerpt:=substring(source FROM start_at FOR 596);
    IF start_at>1 THEN excerpt:='… '||excerpt; END IF;
    IF start_at+596<=char_length(source) THEN excerpt:=excerpt||' …'; END IF;
    RETURN excerpt;
END;
$$;
