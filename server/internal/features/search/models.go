package search

import (
	"context"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
)

type DocumentScope interface {
	SearchScope(context.Context, accounts.Principal, string) ([]documents.Node, *documents.ServiceError)
}

type Filter struct {
	Query      string
	Kinds      []string
	CardTypeID string
	Limit      int
	Cursor     string
}

type Breadcrumb struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type Result struct {
	Kind         string       `json:"kind"`
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Snippet      string       `json:"snippet"`
	Score        float64      `json:"score"`
	UpdatedAt    time.Time    `json:"updatedAt"`
	Breadcrumb   []Breadcrumb `json:"breadcrumb,omitempty"`
	MatchedIn    string       `json:"matchedIn"`
	CardTypeID   string       `json:"cardTypeId,omitempty"`
	CardTypeName string       `json:"cardTypeName,omitempty"`
	parentID     string
}

type Page struct {
	WorldID         string   `json:"worldId"`
	Query           string   `json:"query"`
	Items           []Result `json:"items"`
	NextCursor      *string  `json:"nextCursor"`
	HasMore         bool     `json:"hasMore"`
	IndexingPending bool     `json:"indexingPending"`
}

type Error struct {
	Status            int                 `json:"-"`
	Code              string              `json:"code"`
	Message           string              `json:"message"`
	FieldErrors       map[string][]string `json:"fieldErrors,omitempty"`
	RetryAfterSeconds int                 `json:"retryAfterSeconds,omitempty"`
}

func problem(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}
func invalid(field, message string) *Error {
	e := problem(422, "validation_error", message)
	e.FieldErrors = map[string][]string{field: {message}}
	return e
}
func unavailable() *Error {
	e := problem(503, "service_unavailable", "Search is temporarily unavailable. Try again shortly.")
	e.RetryAfterSeconds = 5
	return e
}
