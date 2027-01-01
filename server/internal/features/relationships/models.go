package relationships

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"strings"
	"time"
)

type CardSummary struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	TypeID *string `json:"typeId"`
}
type Relationship struct {
	ID           string      `json:"id"`
	WorldID      string      `json:"worldId"`
	SourceCardID string      `json:"sourceCardId"`
	TargetCardID string      `json:"targetCardId"`
	Type         string      `json:"type"`
	Direction    string      `json:"direction"`
	Description  *string     `json:"description"`
	SourceCard   CardSummary `json:"sourceCard"`
	TargetCard   CardSummary `json:"targetCard"`
	CreatedBy    string      `json:"createdBy"`
	UpdatedBy    string      `json:"updatedBy"`
	CreatedAt    time.Time   `json:"createdAt"`
	UpdatedAt    time.Time   `json:"updatedAt"`
	DeletedAt    *time.Time  `json:"deletedAt"`
	Version      int         `json:"version"`
	Orientation  string      `json:"orientation,omitempty"`
}
type Page struct {
	Items      []Relationship `json:"items"`
	NextCursor *string        `json:"nextCursor"`
}
type ListRequest struct {
	Cursor    string
	Limit     int
	Direction string
	Type      string
}
type Input struct {
	TargetCardID string  `json:"targetCardId"`
	Type         string  `json:"type"`
	Direction    string  `json:"direction"`
	Description  *string `json:"description"`
}
type CardAccess interface {
	AuthorizeRelationshipCard(context.Context, accounts.Principal, string, string, bool) (cards.Card, *cards.ServiceError)
}
type APIError struct {
	Status      int                `json:"-"`
	Code        string             `json:"code"`
	Message     string             `json:"message"`
	FieldErrors []cards.FieldError `json:"fieldErrors,omitempty"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }
func problem(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}
func unavailable() *APIError {
	return problem(503, "service_unavailable", "Relationships are temporarily unavailable. Try again shortly.")
}
func missing() *APIError {
	return problem(404, "relationship_not_found", "Relationship or Card was not found.")
}
func cardError(e *cards.ServiceError) *APIError {
	if e == nil {
		return nil
	}
	return &APIError{Status: e.Status, Code: e.Code, Message: e.Message, FieldErrors: e.FieldErrors}
}
func uuid() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	h := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[:8], h[8:12], h[12:16], h[16:20], h[20:])
}
func validID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}
func etag(v int) string { return fmt.Sprintf("\"%d\"", v) }
