package search

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
	"rossete/internal/features/worlds"
	"rossete/migrations"
)

// This test runs all migrations in an isolated temporary schema. The supplied
// database is never migrated or populated in its normal search path.
func TestPostgresSearchLifecycle(t *testing.T) {
	dsn := os.Getenv("ROSSETE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set ROSSETE_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("open test database")
	}
	defer admin.Close()
	schema := fmt.Sprintf("ros051_test_%d", time.Now().UnixNano())
	if _, err = admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal("create isolated test schema:", err)
	}
	defer func() {
		if _, err := admin.ExecContext(context.Background(), `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error("drop test schema:", err)
		}
	}()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("test database URL invalid")
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	db, err := sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatal("open isolated connection")
	}
	defer db.Close()
	if err = migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const actorID = "30000000-0000-4000-8000-000000000001"
	const otherWorld = "30000000-0000-4000-8000-000000000002"
	const docID = "30000000-0000-4000-8000-000000000003"
	const hiddenID = "30000000-0000-4000-8000-000000000004"
	const cardID = "30000000-0000-4000-8000-000000000005"
	const hiddenCard = "30000000-0000-4000-8000-000000000006"
	const typeID = "30000000-0000-4000-8000-000000000007"
	const blockID = "30000000-0000-4000-8000-000000000008"
	exec(`INSERT INTO accounts(id,email,display_name,status,platform_role,created_at,updated_at) VALUES($1,'search@test.local','Search','active','user',now(),now())`, actorID)
	for _, world := range []string{testWorld, otherWorld} {
		exec(`INSERT INTO worlds(id,owner_account_id,name,status,created_at,updated_at) VALUES($1,$2,'World','active',now(),now())`, world, actorID)
	}
	for _, id := range []string{docID, hiddenID} {
		exec(`INSERT INTO document_nodes(id,world_id,kind,name,position,status,created_by,updated_by,created_at,updated_at,version) VALUES($1,$2,'document',$3,0,'active',$4,$4,now(),now(),1)`, id, testWorld, "River "+id, actorID)
	}
	exec(`INSERT INTO card_types(id,world_id,name,property_definitions,status,created_at,updated_at,version) VALUES($1,$2,'Person','[{"key":"bio","label":"Biography","kind":"text"}]','active',now(),now(),20)`, typeID, testWorld)
	for _, item := range []struct{ id, parent, title string }{{cardID, docID, "River"}, {hiddenCard, hiddenID, "Hidden River"}} {
		exec(`INSERT INTO cards(id,world_id,parent_document_id,name,type_id,type_scope_key,aliases,properties,content_blocks,status,created_by,updated_by,created_at,updated_at,version) VALUES($1,$2,$3,$4,$5,$2::uuid::text,'["Stream"]','{"bio":"river biography","secret":"forbiddenword"}','[{"id":"x","type":"text","data":{"text":"sailing ships"}}]','active',$6,$6,now(),now(),1)`, item.id, testWorld, item.parent, item.title, typeID, actorID)
	}
	exec(`INSERT INTO document_content_state(document_id,world_id,version,created_at,updated_at) VALUES($1,$2,1,now(),now())`, docID, testWorld)
	exec(`INSERT INTO document_content_blocks(id,document_id,world_id,type,schema_version,position,data,created_by,updated_by,created_at,updated_at) VALUES($1,$2,$3,'text',1,0,'{"content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Ocean navigation"}]}]}}',$4,$4,now(),now())`, blockID, docID, testWorld, actorID)
	repo := NewPostgresRepository(db)
	drain := func() {
		t.Helper()
		for i := 0; i < 50; i++ {
			processed, err := repo.ProcessOne(ctx)
			if err != nil {
				t.Fatal("index source:", err)
			}
			if !processed {
				return
			}
		}
		t.Fatal("queue did not drain")
	}
	drain()
	docService := documents.NewService(documents.NewPostgresRepository(db), worlds.NewPostgresRepository(db), denySearchNode{hiddenID}, nil)
	service := NewService(repo, docService, testSecret)
	actor := accounts.Principal{AccountID: actorID, Status: accounts.StatusActive}
	search := func(query string, limit int) Page {
		t.Helper()
		page, e := service.Search(ctx, actor, testWorld, Filter{Query: query, Limit: limit})
		if e != nil {
			t.Fatal("search:", e)
		}
		return page
	}
	page := search("river", 20)
	if len(page.Items) != 2 || page.Items[0].ID != cardID || page.Items[0].Snippet != "River" {
		t.Fatalf("unfiltered authorized relevance: %+v", page)
	}
	if len(page.Items[0].Breadcrumb) != 1 || page.Items[0].Breadcrumb[0].ID != docID {
		t.Fatal("missing canonical breadcrumb")
	}
	filtered, filterErr := service.Search(ctx, actor, testWorld, Filter{Query: "river", CardTypeID: typeID})
	if filterErr != nil || len(filtered.Items) != 1 || filtered.Items[0].ID != cardID {
		t.Fatal("Card type filter", filtered, filterErr)
	}
	if _, e := service.Search(ctx, actor, testWorld, Filter{Query: "river' OR 1=1 --"}); e != nil {
		t.Fatal("safe web-search parsing", e)
	}
	if len(search("forbiddenword", 20).Items) != 0 {
		t.Fatal("unmapped property indexed")
	}
	if page := search("\"Ocean navigation\"", 20); len(page.Items) != 1 || page.Items[0].ID != docID {
		t.Fatal("phrase/content search", page)
	}
	page = search("Stream", 20)
	if len(page.Items) != 1 || page.Items[0].MatchedIn != "alias" || page.Items[0].Snippet != "Stream" {
		t.Fatal("alias search", page)
	}
	page = search("river", 1)
	if !page.HasMore || page.NextCursor == nil {
		t.Fatal("missing continuation", page)
	}
	next, e := service.Search(ctx, actor, testWorld, Filter{Query: "river", Limit: 1, Cursor: *page.NextCursor})
	if e != nil || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID {
		t.Fatal("pagination", next, e)
	}
	foreign, e := service.Search(ctx, actor, otherWorld, Filter{Query: "river"})
	if e != nil || len(foreign.Items) != 0 {
		t.Fatal("world isolation", foreign, e)
	}
	t.Run("fragments and close spelling", func(t *testing.T) {
		const fuzzyID = "40000000-0000-4000-8000-000000000001"
		const unicodeID = "40000000-0000-4000-8000-000000000002"
		const literalID = "40000000-0000-4000-8000-000000000003"
		const crystalID = "40000000-0000-4000-8000-000000000004"
		insert := func(id, title, aliases, body string) {
			t.Helper()
			exec(`INSERT INTO cards(id,world_id,name,aliases,content_blocks,status,created_by,updated_by,created_at,updated_at,version) VALUES($1,$2,$3,$4::jsonb,jsonb_build_array(jsonb_build_object('id','text','type','text','data',jsonb_build_object('text',$5::text))),'active',$6,$6,now(),now(),1)`, id, testWorld, title, aliases, body, actorID)
		}
		insert(fuzzyID, "Aster Observatory", `["Evening Lens"]`, strings.Repeat("Distant background records fill the shelves. ", 200)+"Luminescent archives illuminate forgotten histories.")
		insert(unicodeID, "مدينة القمر", `[]`, "Night city")
		insert(literalID, "Rate 100%_ready", `[]`, "A literal punctuation example")
		insert(crystalID, "Crystal Haven", `[]`, "The garden beyond")
		drain()
		for _, tc := range []struct {
			q, id string
			count int
		}{
			{"riv", cardID, 2}, {"RIVVER", cardID, 2}, {"rivr", cardID, 2}, {"rver", cardID, 2},
			{"rovr", "", 0}, {"rise", "", 0}, {"rider", "", 0},
			{"str", cardID, 1}, {"strream", cardID, 1}, {"shps", cardID, 1},
			{"navig", docID, 1}, {"navigaton", docID, 1}, {"luminiscent", fuzzyID, 1}, {"minesc", fuzzyID, 1},
			{"cryst gard", crystalID, 1}, {"cryst zzzzz", "", 0}, {"cr", crystalID, 1}, {"cyr", "", 0},
			{"دين", unicodeID, 1}, {"مدينة", unicodeID, 1},
			{"%", literalID, 1}, {"_", literalID, 1}, {"100%_", literalID, 1}, {"%River", "", 0}, {"_River", "", 0},
			{`"riv"`, "", 0}, {`"rivver"`, "", 0}, {`"Crystal Haven"`, crystalID, 1},
			{"cryst OR nowhere", "", 0}, {"cryst -nowhere", "", 0}, {"cryst (-nowhere)", "", 0},
			{"Crystal -garden", "", 0}, {"river OR nowhere", cardID, 2},
		} {
			t.Run(tc.q, func(t *testing.T) {
				page := search(tc.q, 20)
				if len(page.Items) != tc.count {
					t.Fatalf("query %q returned %+v", tc.q, page.Items)
				}
				if tc.count > 0 && page.Items[0].ID != tc.id {
					t.Fatalf("unexpected first result %+v", page.Items)
				}
				if tc.id == fuzzyID && !strings.Contains(page.Items[0].Snippet, "Luminescent") {
					t.Fatal("late partial/fuzzy excerpt missed relevant text", page.Items[0].Snippet)
				}
				for _, item := range page.Items {
					if item.ID == hiddenID || item.ID == hiddenCard {
						t.Fatal("hidden fuzzy match leaked")
					}
				}
			})
		}
		// Relevance favors the complete title over another title's fragment.
		insert("40000000-0000-4000-8000-000000000005", "Crystal", `[]`, "")
		drain()
		exact := search("Crystal", 20)
		if len(exact.Items) != 2 || exact.Items[0].Title != "Crystal" || exact.Items[0].Score <= exact.Items[1].Score {
			t.Fatal("exact title must rank first", exact)
		}
		first := search("riv", 1)
		if first.NextCursor == nil {
			t.Fatal("partial query missing continuation")
		}
		second, err := service.Search(ctx, actor, testWorld, Filter{Query: "riv", Limit: 1, Cursor: *first.NextCursor})
		if err != nil || len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID || second.HasMore {
			t.Fatal("partial query pagination", second, err)
		}
	})
	exec(`INSERT INTO document_content_blocks(id,document_id,world_id,type,schema_version,position,data,created_by,updated_by,created_at,updated_at) VALUES($1,$2,$3,'future.opaque',1,1,'{"text":"providersecret"}',$4,$4,now(),now())`, testID, docID, testWorld, actorID)
	exec(`UPDATE document_content_blocks SET data='{"content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Ocean revised"}]}]}}' WHERE id=$1`, blockID)
	exec(`UPDATE document_content_state SET version=version+1,updated_at=now() WHERE document_id=$1`, docID)
	drain()
	if len(search("providersecret", 20).Items) != 0 || len(search("navigation", 20).Items) != 0 || len(search("revised", 20).Items) != 1 {
		t.Fatal("provider allow-list or content edit indexing failed")
	}
	// Permission changes through moves affect both documents and their Cards
	// immediately, before the projection consumer observes the move event.
	exec(`UPDATE document_nodes SET parent_id=$2,version=version+1 WHERE id=$1`, docID, hiddenID)
	if len(search("Ocean", 20).Items) != 0 || len(search("Stream", 20).Items) != 0 {
		t.Fatal("restricted ancestor move leaked results")
	}
	exec(`UPDATE document_nodes SET parent_id=NULL,version=version+1 WHERE id=$1`, docID)
	drain()
	// A high-version type becoming absent must still refresh the projection.
	exec(`UPDATE cards SET name='Mountain',type_id=NULL,type_scope_key=NULL,properties='{}',content_blocks='[]',aliases='[]',version=version+1 WHERE id=$1`, cardID)
	drain()
	if page := search("Mountain", 20); len(page.Items) != 1 || page.Items[0].ID != cardID {
		t.Fatal("untype refresh", page)
	}
	exec(`DELETE FROM search_documents WHERE resource_id=$1`, cardID)
	if err := repo.Reconcile(ctx); err != nil {
		t.Fatal("reconcile:", err)
	}
	drain()
	if len(search("Mountain", 20).Items) != 1 {
		t.Fatal("reconciliation failed")
	}
	exec(`UPDATE cards SET name='<Mountain>',version=version+1 WHERE id=$1`, cardID)
	drain()
	if page := search("<Mountain>", 20); len(page.Items) != 1 || page.Items[0].Title != "<Mountain>" {
		t.Fatal("canonical punctuation was lost", page)
	}
	exec(`UPDATE cards SET name='Mountain',version=version+1 WHERE id=$1`, cardID)
	drain()
	// A broken projection write retries without undoing the canonical save.
	exec(`ALTER TABLE search_documents ADD CONSTRAINT search_test_retry CHECK (title<>'RetryOnce')`)
	exec(`UPDATE cards SET name='RetryOnce',version=version+1 WHERE id=$1`, cardID)
	if processed, err := repo.ProcessOne(ctx); !processed || err == nil {
		t.Fatal("expected projection retry", processed, err)
	}
	var attempts int
	if err := db.QueryRowContext(ctx, `SELECT attempts FROM search_index_outbox WHERE resource_id=$1`, cardID).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatal("retry state not persisted", attempts, err)
	}
	var savedName string
	if err := db.QueryRowContext(ctx, `SELECT name FROM cards WHERE id=$1`, cardID).Scan(&savedName); err != nil || savedName != "RetryOnce" {
		t.Fatal("source save lost after index failure", savedName, err)
	}
	exec(`ALTER TABLE search_documents DROP CONSTRAINT search_test_retry`)
	exec(`UPDATE cards SET name='Mountain',version=version+1 WHERE id=$1`, cardID)
	drain()
	// Archive is suppressed from canonical state even before the queue drains.
	exec(`UPDATE document_nodes SET status='archived',archived_at=now(),archive_operation_id=$2,version=version+1 WHERE id=$1`, docID, testID)
	if page := search("Mountain", 20); len(page.Items) != 0 {
		t.Fatal("archived parent leaked", page)
	}
	if page := search("Ocean", 20); len(page.Items) != 0 {
		t.Fatal("archived document leaked", page)
	}
	exec(`UPDATE document_nodes SET status='active',archived_at=NULL,archive_operation_id=NULL,version=version+1 WHERE id=$1`, docID)
	drain()
	if len(search("Mountain", 20).Items) != 1 {
		t.Fatal("restore not searchable")
	}
	exec(`UPDATE cards SET status='deleted',deleted_at=now(),version=version+1 WHERE id=$1`, cardID)
	if len(search("Mountain", 20).Items) != 0 {
		t.Fatal("deleted Card leaked")
	}
	drain()
	// Uncommitted changes are not observable by the independent consumer.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE document_nodes SET name='Uncommitted',version=version+1 WHERE id=$1`, docID); err != nil {
		t.Fatal(err)
	}
	processed, err := repo.ProcessOne(ctx)
	if err != nil || processed {
		t.Fatal("uncommitted event observable", processed, err)
	}
	tx.Rollback()
	if len(search("Uncommitted", 20).Items) != 0 {
		t.Fatal("uncommitted content searchable")
	}
}

type denySearchNode struct{ id string }

func (d denySearchNode) Permissions(_ context.Context, _ accounts.Principal, n documents.Node) (documents.Permission, error) {
	allow := n.ID != d.id
	return documents.Permission{Read: allow, Write: allow, Archive: allow}, nil
}
