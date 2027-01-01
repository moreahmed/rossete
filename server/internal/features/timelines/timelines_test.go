package timelines

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"rossete/internal/features/accounts"
	"rossete/internal/features/worlds"
	"rossete/migrations"
	"strings"
	"testing"
)

func ptr(v int) *int { return &v }
func TestCalendarPrecisionAndCycles(t *testing.T) {
	timeline := Timeline{ID: uuid(), Name: "History", TimeMode: "linear", Calendar: builtins()[0].Calendar}
	if err := validateTimeline(&timeline); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		year  int
		valid bool
	}{{1900, false}, {2000, true}, {2024, true}, {2025, false}, {0, true}, {-400, true}} {
		d := Date{Year: tc.year, Month: ptr(2), Day: ptr(29), Precision: "day"}
		_, _, err := bounds(timeline, &d, "date")
		if (err == nil) != tc.valid {
			t.Fatalf("year %d: %v", tc.year, err)
		}
	}
	d := Date{Year: 100, Precision: "year", Month: ptr(1)}
	if _, _, err := bounds(timeline, &d, "date"); err == nil {
		t.Fatal("extra precision accepted")
	}
	for _, raw := range []string{`{"precision":"year"}`, `{"year":0}`, `{"year":1,"precision":"year","unknown":1}`} {
		var d Date
		if json.Unmarshal([]byte(raw), &d) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	timeline.TimeMode = "cyclical"
	timeline.Eras = []Era{{Name: "First", StartYear: 1, EndYear: 100, Position: 0}, {Name: "Second", StartYear: 1, EndYear: 100, Position: 1}}
	if err := validateTimeline(&timeline); err != nil {
		t.Fatal(err)
	}
	first := Date{Year: 100, Precision: "year", EraID: &timeline.Eras[0].ID}
	second := Date{Year: 1, Precision: "year", EraID: &timeline.Eras[1].ID}
	a, _, _ := bounds(timeline, &first, "date")
	b, _, _ := bounds(timeline, &second, "date")
	if !less(a, b) {
		t.Fatal("cycles merged")
	}
	entry := Entry{Kind: "age", StartDate: &first, EndDate: &second}
	if _, _, err := entryBounds(timeline, entry); err != nil {
		t.Fatal(err)
	}
	timeline.Calendar = Calendar{Kind: "custom", Name: "Fantasy", Months: []Month{{"One", 40}}, HoursPerDay: 30}
	d = Date{Year: 1, Month: ptr(1), Day: ptr(40), Hour: ptr(29), Precision: "hour", EraID: &timeline.Eras[0].ID}
	if _, _, err := bounds(timeline, &d, "date"); err != nil {
		t.Fatal(err)
	}
}
func TestPostgresTimelineLifecycle(t *testing.T) {
	dsn := os.Getenv("ROSSETE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ROSSETE_TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "timeline_test_" + strings.ReplaceAll(uuid(), "-", "")
	if _, err = admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`)
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	values := u.Query()
	values.Set("search_path", schema)
	u.RawQuery = values.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	actor, world := uuid(), uuid()
	if _, err = db.ExecContext(ctx, `INSERT INTO accounts(id,email,display_name,status,platform_role,created_at,updated_at) VALUES($1,$2,'Owner','active','user',now(),now())`, actor, actor+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO worlds(id,owner_account_id,name,status,created_at,updated_at) VALUES($1,$2,'World','active',now(),now())`, world, actor); err != nil {
		t.Fatal(err)
	}
	service := NewService(NewPostgresRepository(db), worlds.NewPostgresRepository(db), nil, nil, nil)
	a := accounts.Principal{AccountID: actor, Status: accounts.StatusActive}
	object := func(v any) map[string]json.RawMessage {
		b, _ := json.Marshal(v)
		var o map[string]json.RawMessage
		json.Unmarshal(b, &o)
		return o
	}
	create := mutation{World: world, Method: "POST", Resource: "timeline", Key: uuid(), Object: object(map[string]any{"name": "History", "timeMode": "linear", "calendar": builtins()[0].Calendar})}
	res, api := service.mutate(ctx, a, create)
	if api != nil {
		t.Fatal(api)
	}
	timeline := res.Value.(Timeline)
	again, api := service.mutate(ctx, a, create)
	if api != nil || again.Value.(Timeline).ID != timeline.ID {
		t.Fatalf("replay: %v", api)
	}
	event := mutation{World: world, Timeline: timeline.ID, Method: "POST", Resource: "entry", Match: etag(1), Key: uuid(), Object: object(map[string]any{"name": "Event", "kind": "event", "date": Date{Year: 2000, Month: ptr(2), Day: ptr(29), Precision: "day"}})}
	res, api = service.mutate(ctx, a, event)
	if api != nil {
		t.Fatal(api)
	}
	entry := res.Value.(Entry)
	if res.Version != 2 {
		t.Fatal("aggregate version not advanced")
	}
	if _, api = service.mutate(ctx, a, mutation{World: world, Timeline: timeline.ID, Entry: entry.ID, Method: "PATCH", Resource: "entry", Match: etag(1), Object: object(map[string]any{"name": "Stale"})}); api == nil || api.Status != 412 {
		t.Fatalf("stale: %v", api)
	}
	page, api := service.listEntries(ctx, a, world, timeline.ID, "", listOptions{Limit: 25})
	if api != nil || len(page.Items) != 1 {
		t.Fatalf("list: %v", api)
	}
	cal := builtins()[1].Calendar
	cal.Months[1].Days = 28
	cal.Kind = "custom"
	if _, api = service.mutate(ctx, a, mutation{World: world, Timeline: timeline.ID, Method: "PATCH", Resource: "timeline", Match: etag(2), Object: object(map[string]any{"calendar": cal})}); api == nil || api.Status != 409 {
		t.Fatalf("incompatible calendar: %v", api)
	}
	if _, api = service.mutate(ctx, a, mutation{World: world, Timeline: timeline.ID, Entry: entry.ID, Method: "DELETE", Resource: "entry", Match: etag(2)}); api != nil {
		t.Fatal(api)
	}
	if _, api = service.get(ctx, a, world, timeline.ID, entry.ID, ""); api == nil || api.Status != 404 {
		t.Fatalf("deleted entry visible: %v", api)
	}
	var count int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE action LIKE 'timeline%'`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("audit count %d: %v", count, err)
	}
}
