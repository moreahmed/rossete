package relationtrees

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/lib/pq"
	"net/url"
	"os"
	"rossete/internal/features/accounts"
	"rossete/internal/features/worlds"
	"rossete/migrations"
	"testing"
	"time"
)

func TestPostgresDeletedParentAndSearch(t *testing.T) {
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
	schema := fmt.Sprintf("ros022_test_%d", time.Now().UnixNano())
	if _, e = admin.ExecContext(ctx, "CREATE SCHEMA "+schema); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if _, e := admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); e != nil {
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
	const actor = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const world = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	const tree = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	const variant = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, e := db.ExecContext(ctx, statement, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("INSERT INTO accounts(id,email,display_name,status,platform_role,created_at,updated_at) VALUES($1,'relation-tree@test.local','Test','active','user',now(),now())", actor)
	exec("INSERT INTO worlds(id,owner_account_id,name,status,created_at,updated_at) VALUES($1,$2,'Test World','active',now(),now())", world, actor)
	exec("INSERT INTO relation_trees(id,world_id,name,created_by,updated_by) VALUES($1,$2,'First',$3,$3)", tree, world, actor)
	exec("INSERT INTO relation_tree_variants(id,tree_id,world_id,name,position,created_by,updated_by) VALUES($1,$2,$3,'Main',0,$4,$4)", variant, tree, world, actor)
	exec("INSERT INTO relation_tree_graphs(variant_id) VALUES($1)", variant)
	for _, item := range []struct{ id, name string }{{"eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", "First Again"}, {"ffffffff-ffff-4fff-8fff-ffffffffffff", "Other"}} {
		exec("INSERT INTO relation_trees(id,world_id,name,created_by,updated_by) VALUES($1,$2,$3,$4,$4)", item.id, world, item.name, actor)
	}
	service := NewService(NewPostgresRepository(db), worlds.NewPostgresRepository(db), nil, nil, nil)
	principal := accounts.Principal{AccountID: actor, Status: accounts.StatusActive}
	first, api := service.List(ctx, principal, world, "", "first", 1)
	if api != nil {
		t.Fatal(api)
	}
	var page struct {
		Items      []Tree  `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	raw, _ := json.Marshal(first)
	if e = json.Unmarshal(raw, &page); e != nil {
		t.Fatal(e)
	}
	if len(page.Items) != 1 || page.NextCursor == nil || page.Items[0].Name != "First" {
		t.Fatalf("bad first search page: %s", raw)
	}
	firstCursor := *page.NextCursor
	second, api := service.List(ctx, principal, world, firstCursor, "first", 1)
	if api != nil {
		t.Fatal(api)
	}
	raw, _ = json.Marshal(second)
	if e = json.Unmarshal(raw, &page); e != nil {
		t.Fatal(e)
	}
	if len(page.Items) != 1 || page.Items[0].Name != "First Again" {
		t.Fatalf("bad second search page: %s", raw)
	}
	if _, api = service.List(ctx, principal, world, firstCursor, "other", 1); api == nil || api.Status != 400 {
		t.Fatalf("search cursor must be bound to query: %+v", api)
	}
	exec("UPDATE relation_trees SET deleted_at=now() WHERE id=$1", tree)
	if _, e = getVariant(ctx, db, world, tree, variant, false); !errors.Is(e, sql.ErrNoRows) {
		t.Fatalf("deleted parent exposed variant: %v", e)
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if e = lockActiveTree(ctx, tx, world, tree); !errors.Is(e, sql.ErrNoRows) {
		t.Fatalf("deleted parent allowed mutation lock: %v", e)
	}
}
