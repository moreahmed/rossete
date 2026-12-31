package search

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
)

type Repository interface {
	Search(context.Context, string, Filter, []string, pageCursor) ([]Result, bool, error)
	ValidCardType(context.Context, string, string) (bool, error)
}

type Service struct {
	repo      Repository
	documents DocumentScope
	secret    []byte
}

func NewService(repo Repository, scope DocumentScope, secret string) *Service {
	return &Service{repo: repo, documents: scope, secret: []byte(secret)}
}

type pageCursor struct {
	Binding string  `json:"b"`
	Score   float64 `json:"s"`
	Kind    string  `json:"k"`
	ID      string  `json:"i"`
}

func validUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(raw) == 16
}

func normalize(f Filter) (Filter, *Error) {
	f.Query = strings.TrimSpace(f.Query)
	if f.Query == "" || !utf8.ValidString(f.Query) || utf8.RuneCountInString(f.Query) > 200 || strings.ContainsRune(f.Query, 0) {
		return f, invalid("q", "Enter a search query between 1 and 200 characters.")
	}
	if f.Limit == 0 {
		f.Limit = 20
	}
	if f.Limit < 1 || f.Limit > 50 {
		return f, invalid("limit", "Page size must be between 1 and 50.")
	}
	seen := map[string]bool{}
	for _, kind := range f.Kinds {
		if kind != "card" && kind != "document" && kind != "folder" || seen[kind] {
			return f, invalid("kind", "Choose unique card, document or folder kinds.")
		}
		seen[kind] = true
	}
	f.Kinds = slices.Clone(f.Kinds)
	slices.Sort(f.Kinds)
	f.CardTypeID = strings.ToLower(strings.TrimSpace(f.CardTypeID))
	if f.CardTypeID != "" {
		if !validUUID(f.CardTypeID) {
			return f, invalid("cardTypeId", "Choose a valid Card type.")
		}
		if len(f.Kinds) > 0 && (len(f.Kinds) != 1 || f.Kinds[0] != "card") {
			return f, invalid("cardTypeId", "Card type filters can only be combined with Cards.")
		}
		f.Kinds = []string{"card"}
	}
	return f, nil
}

func (s *Service) binding(actor accounts.Principal, world string, f Filter) string {
	raw, _ := json.Marshal([]any{"search-v2", actor.AccountID, world, f.Query, f.Kinds, f.CardTypeID, f.Limit})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (s *Service) encode(c pageCursor) string {
	raw, _ := json.Marshal(c)
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (s *Service) decode(value, binding string) (pageCursor, bool) {
	var c pageCursor
	if len(value) > 2048 {
		return c, false
	}
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return c, false
	}
	raw, e := base64.RawURLEncoding.DecodeString(parts[0])
	if e != nil {
		return c, false
	}
	sig, e := base64.RawURLEncoding.DecodeString(parts[1])
	if e != nil {
		return c, false
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) || json.Unmarshal(raw, &c) != nil || c.Binding != binding || !validUUID(c.ID) || !slices.Contains([]string{"card", "document", "folder"}, c.Kind) || math.IsNaN(c.Score) || math.IsInf(c.Score, 0) || c.Score < 0 {
		return pageCursor{}, false
	}
	return c, true
}

func (s *Service) Search(ctx context.Context, actor accounts.Principal, world string, filter Filter) (Page, *Error) {
	if actor.AccountID == "" || actor.Status != accounts.StatusActive {
		return Page{}, problem(401, "unauthorized", "Authentication required or account is inactive.")
	}
	world = strings.ToLower(strings.TrimSpace(world))
	if !validUUID(world) {
		return Page{}, problem(400, "invalid_world_id", "World ID must be a valid UUID.")
	}
	f, err := normalize(filter)
	if err != nil {
		return Page{}, err
	}
	if s.documents == nil || s.repo == nil || len(s.secret) < 32 {
		return Page{}, unavailable()
	}
	nodes, scopeErr := s.documents.SearchScope(ctx, actor, world)
	if scopeErr != nil {
		return Page{}, &Error{Status: scopeErr.Status, Code: scopeErr.Code, Message: scopeErr.Message, FieldErrors: scopeErr.FieldErrors}
	}
	binding := s.binding(actor, world, f)
	cursor := pageCursor{Binding: binding}
	if f.Cursor != "" {
		var ok bool
		cursor, ok = s.decode(f.Cursor, binding)
		if !ok {
			return Page{}, problem(400, "invalid_cursor", "The page cursor is invalid. Start a fresh search.")
		}
	}
	if f.CardTypeID != "" {
		ok, e := s.repo.ValidCardType(ctx, world, f.CardTypeID)
		if e != nil {
			return Page{}, unavailable()
		}
		if !ok {
			return Page{}, invalid("cardTypeId", "Choose an active Card type available in this World.")
		}
	}
	ids := make([]string, 0, len(nodes))
	byID := make(map[string]documents.Node, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
		byID[node.ID] = node
	}
	items, pending, e := s.repo.Search(ctx, world, f, ids, cursor)
	if e != nil {
		return Page{}, unavailable()
	}
	page := Page{WorldID: world, Query: f.Query, Items: items, IndexingPending: pending}
	if len(items) > f.Limit {
		page.HasMore = true
		page.Items = items[:f.Limit]
		last := page.Items[len(page.Items)-1]
		next := s.encode(pageCursor{Binding: binding, Score: last.Score, Kind: last.Kind, ID: last.ID})
		page.NextCursor = &next
	}
	for i := range page.Items {
		item := &page.Items[i]
		parent := item.parentID
		for depth := 0; parent != "" && depth < documents.MaxDepth; depth++ {
			node, ok := byID[parent]
			if !ok {
				break
			}
			item.Breadcrumb = append(item.Breadcrumb, Breadcrumb{ID: node.ID, Name: node.Name, Kind: node.Kind})
			if node.ParentID == nil {
				break
			}
			parent = *node.ParentID
		}
		slices.Reverse(item.Breadcrumb)
	}
	return page, nil
}
