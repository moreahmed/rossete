package relationships

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"rossete/migrations"
	"sync"
	"testing"
	"time"
)

// Uses a disposable schema, never the database's normal search path.
func TestPostgresRelationships(t *testing.T) {
	dsn := os.Getenv("ROSSETE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set ROSSETE_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	admin, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	schema := fmt.Sprintf("ros015_test_%d", time.Now().UnixNano())
	if _, e = admin.ExecContext(ctx, `CREATE SCHEMA `+schema); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if _, e := admin.ExecContext(context.Background(), `DROP SCHEMA `+schema+` CASCADE`); e != nil {
			t.Error(e)
		}
	}()
	parsed, e := url.Parse(dsn)
	if e != nil {
		t.Fatal(e)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	db, e := sql.Open("postgres", parsed.String())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = migrations.Apply(ctx, db); e != nil {
		t.Fatal(e)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := db.ExecContext(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO accounts(id,email,display_name,status,platform_role,created_at,updated_at) VALUES($1,'relationship@test.local','Relationships','active','user',now(),now())`, actor.AccountID)
	exec(`INSERT INTO worlds(id,owner_account_id,name,status,created_at,updated_at) VALUES($1,$2,'World','active',now(),now())`, world, actor.AccountID)
	const otherWorld = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	const foreignCard = "99999999-9999-4999-8999-999999999999"
	exec(`INSERT INTO worlds(id,owner_account_id,name,status,created_at,updated_at) VALUES($1,$2,'Other World','active',now(),now())`, otherWorld, actor.AccountID)
	exec(`INSERT INTO cards(id,world_id,name,status,created_by,updated_by,created_at,updated_at) VALUES($1,$2,'Foreign Card','active',$3,$3,now(),now())`, foreignCard, otherWorld, actor.AccountID)
	for _, id := range []string{source, target, third} {
		exec(`INSERT INTO cards(id,world_id,name,status,created_by,updated_by,created_at,updated_at) VALUES($1,$2,'Card','active',$3,$3,now(),now())`, id, world, actor.AccountID)
	}
	repo := NewPostgresRepository(db)
	_, _, access := setup()
	s := NewService(repo, access)
	in := Input{TargetCardID: target, Type: " Ally ", Direction: "undirected"}
	v, e := s.Create(ctx, actor, world, source, key, in)
	if e != nil {
		t.Fatal(e)
	}
	replay, e := s.Create(ctx, actor, world, source, key, in)
	if e != nil || replay.ID != v.ID {
		t.Fatal(replay, e)
	}
	if _, e := s.Create(ctx, actor, world, target, "", Input{TargetCardID: source, Type: "ally", Direction: "undirected"}); e == nil || e.Status != 409 {
		t.Fatal("undirected unique index", e)
	}
	p, e := s.List(ctx, actor, world, target, ListRequest{})
	if e != nil || len(p.Items) != 1 || p.Items[0].Orientation != "undirected" {
		t.Fatal(p, e)
	}
	// A real Card tombstone hides but never erases the canonical edge.
	exec(`UPDATE cards SET status='deleted',deleted_at=now(),version=version+1 WHERE id=$1`, target)
	access.deleted[target] = true
	p, e = s.List(ctx, actor, world, source, ListRequest{})
	if e != nil || len(p.Items) != 0 {
		t.Fatal(p, e)
	}
	exec(`UPDATE cards SET status='active',deleted_at=NULL,version=1 WHERE id=$1`, target)
	delete(access.deleted, target)
	p, e = s.List(ctx, actor, world, source, ListRequest{})
	if e != nil || len(p.Items) != 1 {
		t.Fatal(p, e)
	}
	// Force audit failure and prove the relationship mutation rolls back with it.
	exec(`ALTER TABLE audit_events ADD CONSTRAINT reject_relationship_update CHECK(action <> 'card_relationship.updated')`)
	if _, e := s.Mutate(ctx, actor, world, v.ID, `"1"`, map[string]json.RawMessage{"type": json.RawMessage(`"rival"`)}, false); e == nil {
		t.Fatal("expected audit failure")
	}
	stored, e2 := repo.Get(ctx, world, v.ID)
	if e2 != nil || stored.Version != 1 || stored.Type != "Ally" {
		t.Fatal(stored, e2)
	}
	exec(`ALTER TABLE audit_events DROP CONSTRAINT reject_relationship_update`)
	if _, e := s.Mutate(ctx, actor, world, v.ID, `"1"`, nil, true); e != nil {
		t.Fatal(e)
	}
	var audits int
	if e := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE resource_type='card_relationship'`).Scan(&audits); e != nil || audits != 2 {
		t.Fatal(audits, e)
	}
	// Foreign keys and no-self-link constraints also protect writes outside API.
	if _, e := db.ExecContext(ctx, `UPDATE card_relationships SET target_card_id=source_card_id WHERE id=$1`, v.ID); e == nil {
		t.Fatal("self link accepted")
	}
	if _, e := db.ExecContext(ctx, `UPDATE card_relationships SET target_card_id=$2 WHERE id=$1`, v.ID, foreignCard); e == nil {
		t.Fatal("cross-world accepted")
	}
	// Concurrent same-key retries must converge on one response and one audit.
	var wg sync.WaitGroup
	results := make(chan Relationship, 2)
	failures := make(chan *APIError, 2)
	start := make(chan struct{})
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, e := s.Create(ctx, actor, world, source, third, Input{TargetCardID: third, Type: "concurrent", Direction: "directed"})
			if e != nil {
				failures <- e
				return
			}
			results <- r
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(failures)
	for e := range failures {
		t.Error(e)
	}
	var concurrentID string
	count := 0
	for r := range results {
		count++
		if concurrentID != "" && concurrentID != r.ID {
			t.Error("concurrent requests created different relationships")
		}
		concurrentID = r.ID
	}
	if count != 2 {
		t.Fatalf("expected two successful responses, got %d", count)
	}
	if e := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE resource_id=$1`, concurrentID).Scan(&audits); e != nil || audits != 1 {
		t.Fatal(audits, e)
	}
}
