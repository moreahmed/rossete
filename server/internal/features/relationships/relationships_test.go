package relationships

import (
	"context"
	"encoding/json"
	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"sort"
	"strings"
	"testing"
	"time"
)

const world = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
const source = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
const target = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
const third = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
const key = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"

var actor = accounts.Principal{AccountID: "11111111-1111-4111-8111-111111111111", Status: accounts.StatusActive}

type testAccess struct {
	hidden, readonly map[string]bool
	down             bool
	deleted          map[string]bool
}

func (a *testAccess) AuthorizeRelationshipCard(_ context.Context, _ accounts.Principal, w, id string, write bool) (cards.Card, *cards.ServiceError) {
	if a.down {
		return cards.Card{}, &cards.ServiceError{Status: 503, Code: "service_unavailable"}
	}
	if w != world || a.hidden[id] || a.deleted[id] {
		return cards.Card{}, &cards.ServiceError{Status: 404, Code: "card_not_found"}
	}
	if write && a.readonly[id] {
		return cards.Card{}, &cards.ServiceError{Status: 403, Code: "forbidden"}
	}
	return cards.Card{ID: id, WorldID: w, Name: id, Version: 1}, nil
}

type testRepo struct {
	rows      map[string]Relationship
	requests  map[string]string
	responses map[string]Relationship
	audits    int
	fail      bool
}

func newTestRepo() *testRepo {
	return &testRepo{rows: map[string]Relationship{}, requests: map[string]string{}, responses: map[string]Relationship{}}
}
func (r *testRepo) Get(_ context.Context, w, id string) (Relationship, error) {
	v, ok := r.rows[id]
	if !ok || v.WorldID != w {
		return Relationship{}, errNotFound
	}
	return v, nil
}
func (r *testRepo) List(_ context.Context, w, c string, in ListRequest, after *cursor) ([]Relationship, error) {
	out := []Relationship{}
	for _, v := range r.rows {
		if v.WorldID != w || v.DeletedAt != nil || (v.SourceCardID != c && v.TargetCardID != c) || (in.Type != "" && v.Type != in.Type) || (in.Direction != "" && v.Direction != in.Direction) {
			continue
		}
		if after != nil && (!v.UpdatedAt.Before(after.UpdatedAt) && (v.UpdatedAt != after.UpdatedAt || v.ID <= after.ID)) {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	if len(out) > in.Limit {
		out = out[:in.Limit]
	}
	return out, nil
}
func (r *testRepo) Transact(_ context.Context, fn func(transaction) error) error {
	copy := *r
	copy.rows = map[string]Relationship{}
	for k, v := range r.rows {
		copy.rows[k] = v
	}
	copy.requests = map[string]string{}
	for k, v := range r.requests {
		copy.requests[k] = v
	}
	copy.responses = map[string]Relationship{}
	for k, v := range r.responses {
		copy.responses[k] = v
	}
	if e := fn(&copy); e != nil {
		return e
	}
	if r.fail {
		return unavailable()
	}
	*r = copy
	return nil
}
func (r *testRepo) LockCard(context.Context, string, string) (int, error) { return 1, nil }
func (r *testRepo) Replay(_ context.Context, _, _, key string, b []byte) (*Relationship, error) {
	if key == "" {
		return nil, nil
	}
	if v, ok := r.requests[key]; ok {
		if v != string(b) {
			return nil, problem(409, "idempotency_conflict", "conflict")
		}
		v := r.responses[key]
		return &v, nil
	}
	return nil, nil
}
func (r *testRepo) Remember(_ context.Context, _, _, key string, b []byte, v Relationship) error {
	if key != "" {
		r.requests[key] = string(b)
		r.responses[key] = v
	}
	return nil
}
func (r *testRepo) Save(_ context.Context, v Relationship, _ bool, _, _ string) error {
	for _, other := range r.rows {
		same := other.SourceCardID == v.SourceCardID && other.TargetCardID == v.TargetCardID
		if v.Direction == "undirected" {
			same = same || other.SourceCardID == v.TargetCardID && other.TargetCardID == v.SourceCardID
		}
		if other.ID != v.ID && other.DeletedAt == nil && same && other.Direction == v.Direction && strings.EqualFold(strings.TrimSpace(other.Type), strings.TrimSpace(v.Type)) {
			return problem(409, "duplicate_relationship", "duplicate")
		}
	}
	r.rows[v.ID] = v
	r.audits++
	return nil
}
func setup() (*Service, *testRepo, *testAccess) {
	r := newTestRepo()
	a := &testAccess{hidden: map[string]bool{}, readonly: map[string]bool{}, deleted: map[string]bool{}}
	return NewService(r, a), r, a
}
func mustCreate(t *testing.T, s *Service, from, to, label, direction string) Relationship {
	t.Helper()
	v, e := s.Create(context.Background(), actor, world, from, "", Input{TargetCardID: to, Type: label, Direction: direction})
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func TestRelationshipLifecycleAndPreconditions(t *testing.T) {
	s, r, _ := setup()
	ctx := context.Background()
	v := mustCreate(t, s, source, target, " parent of ", "directed")
	if v.Type != "parent of" || r.audits != 1 {
		t.Fatal(v)
	}
	for _, tc := range []struct{ card, orientation string }{{source, "outgoing"}, {target, "incoming"}} {
		p, e := s.List(ctx, actor, world, tc.card, ListRequest{})
		if e != nil || len(p.Items) != 1 || p.Items[0].Orientation != tc.orientation {
			t.Fatalf("%+v %v", p, e)
		}
	}
	patch := map[string]json.RawMessage{"targetCardId": json.RawMessage(`"` + third + `"`), "description": json.RawMessage(`null`)}
	if _, e := s.Mutate(ctx, actor, world, v.ID, "", patch, false); e == nil || e.Status != 428 {
		t.Fatal(e)
	}
	if _, e := s.Mutate(ctx, actor, world, v.ID, `"9"`, patch, false); e == nil || e.Status != 412 {
		t.Fatal(e)
	}
	v, e := s.Mutate(ctx, actor, world, v.ID, `"1"`, patch, false)
	if e != nil || v.TargetCardID != third || v.Version != 2 {
		t.Fatalf("%+v %v", v, e)
	}
	p, _ := s.List(ctx, actor, world, target, ListRequest{})
	if len(p.Items) != 0 {
		t.Fatal(p)
	}
	v, e = s.Mutate(ctx, actor, world, v.ID, `"2"`, nil, true)
	if e != nil || v.Version != 3 || r.audits != 3 {
		t.Fatal(v, e)
	}
	for _, tc := range []struct {
		match  string
		status int
	}{{"", 428}, {`"1"`, 412}, {`"2"`, 0}, {`"3"`, 0}} {
		_, e := s.Mutate(ctx, actor, world, v.ID, tc.match, nil, true)
		if tc.status == 0 && e != nil || tc.status != 0 && (e == nil || e.Status != tc.status) {
			t.Fatal(tc, e)
		}
	}
	if r.audits != 3 {
		t.Fatal("repeat delete audited twice")
	}
}
func TestIdempotencyDuplicatesAndValidation(t *testing.T) {
	s, r, _ := setup()
	ctx := context.Background()
	in := Input{TargetCardID: target, Type: "ally", Direction: "undirected"}
	v, e := s.Create(ctx, actor, world, strings.ToUpper(source), key, in)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.Create(ctx, actor, world, source, key, in)
	if e != nil || again.ID != v.ID || r.audits != 1 {
		t.Fatal(again, e)
	}
	in.Type = "rival"
	if _, e := s.Create(ctx, actor, world, source, key, in); e == nil || e.Status != 409 {
		t.Fatal(e)
	}
	if _, e := s.Create(ctx, actor, world, target, "", Input{TargetCardID: source, Type: " ALLY ", Direction: "undirected"}); e == nil || e.Status != 409 {
		t.Fatal(e)
	}
	if _, e := s.Create(ctx, actor, world, source, "", Input{TargetCardID: strings.ToUpper(source), Type: "self"}); e == nil || e.Status != 422 {
		t.Fatal(e)
	}
	mustCreate(t, s, source, target, "ally", "directed")
	mustCreate(t, s, target, source, "ally", "directed")
}
func TestEndpointAuthorizationLifecycleAndRollback(t *testing.T) {
	s, r, a := setup()
	ctx := context.Background()
	v := mustCreate(t, s, source, target, "knows", "directed")
	a.hidden[target] = true
	p, e := s.List(ctx, actor, world, source, ListRequest{})
	if e != nil || len(p.Items) != 0 {
		t.Fatal(p, e)
	}
	if _, e := s.Get(ctx, actor, world, v.ID); e == nil || e.Status != 404 {
		t.Fatal(e)
	}
	delete(a.hidden, target)
	a.readonly[target] = true
	if _, e := s.Mutate(ctx, actor, world, v.ID, `"1"`, nil, true); e == nil || e.Status != 403 {
		t.Fatal(e)
	}
	delete(a.readonly, target)
	a.deleted[target] = true
	p, e = s.List(ctx, actor, world, source, ListRequest{})
	if e != nil || len(p.Items) != 0 {
		t.Fatal(p, e)
	}
	delete(a.deleted, target)
	p, e = s.List(ctx, actor, world, source, ListRequest{})
	if e != nil || len(p.Items) != 1 {
		t.Fatal(p, e)
	}
	a.down = true
	if _, e := s.List(ctx, actor, world, source, ListRequest{}); e == nil || e.Status != 503 {
		t.Fatal(e)
	}
	a.down = false
	r.fail = true
	if _, e := s.Mutate(ctx, actor, world, v.ID, `"1"`, nil, true); e == nil || e.Status != 503 {
		t.Fatal(e)
	}
	if r.rows[v.ID].DeletedAt != nil || r.audits != 1 {
		t.Fatal("transaction did not roll back")
	}
}
func TestCursorPaginationFilteringAndScope(t *testing.T) {
	s, _, a := setup()
	ctx := context.Background()
	for i, id := range []string{target, third, key} {
		mustCreate(t, s, source, id, "knows", "directed")
		time.Sleep(time.Microsecond)
		_ = i
	}
	a.hidden[third] = true
	p, e := s.List(ctx, actor, world, source, ListRequest{Limit: 1})
	if e != nil || len(p.Items) != 1 || p.NextCursor == nil {
		t.Fatal(p, e)
	}
	next, e := s.List(ctx, actor, world, source, ListRequest{Limit: 1, Cursor: *p.NextCursor})
	if e != nil || len(next.Items) != 1 || next.NextCursor != nil || next.Items[0].ID == p.Items[0].ID {
		t.Fatal(next, e)
	}
	if _, e := s.List(ctx, actor, world, target, ListRequest{Cursor: *p.NextCursor}); e == nil || e.Status != 400 {
		t.Fatal(e)
	}
	if _, e := s.List(ctx, actor, world, source, ListRequest{Cursor: *p.NextCursor, Type: "other"}); e == nil || e.Status != 400 {
		t.Fatal(e)
	}
}
