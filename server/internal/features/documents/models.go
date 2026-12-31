package documents

import (
	"fmt"
	"net/http"
	"time"
)

const (
	KindDocument = "document"
	KindFolder   = "folder"

	StatusActive   = "active"
	StatusArchived = "archived"
	MaxDepth       = 20
	DefaultLimit   = 25
	MaxLimit       = 100
)

// Node is the canonical metadata for either a document or an organizational folder.
type Node struct {
	ID                 string     `json:"id"`
	WorldID            string     `json:"worldId"`
	Kind               string     `json:"kind"`
	Name               string     `json:"name"`
	ParentID           *string    `json:"parentId"`
	Position           int        `json:"position"`
	Status             string     `json:"status"`
	ArchiveOperationID *string    `json:"archiveOperationId"`
	CreatedBy          string     `json:"createdBy"`
	UpdatedBy          string     `json:"updatedBy"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	ArchivedAt         *time.Time `json:"archivedAt"`
	Version            int        `json:"version"`
}

type TreeNode struct {
	ID       string     `json:"id"`
	WorldID  string     `json:"worldId"`
	Kind     string     `json:"kind"`
	Name     string     `json:"name"`
	ParentID *string    `json:"parentId"`
	Position int        `json:"position"`
	Status   string     `json:"status"`
	Children []TreeNode `json:"children"`
}

type Tree struct {
	Roots     []TreeNode `json:"roots"`
	Truncated bool       `json:"truncated"`
}

type Page struct {
	Items      []Node  `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

type ListFilter struct {
	Query           string
	Kind            string
	ParentID        *string
	FilterParent    bool
	IncludeArchived bool
	Cursor          string
	Limit           int
}

type CreateRequest struct {
	Name     string
	Kind     string
	ParentID *string
	Position *int
}

type UpdateRequest struct {
	Name     *string
	Position *int
}

type MoveRequest struct {
	ParentID *string
	Position *int
}

type Capabilities struct {
	CanCreate       bool
	CanViewArchived bool
	CanCreateChild  bool
	CanUpdate       bool
	CanArchive      bool
	CanRestore      bool
}

type NodeResult struct {
	Node         Node
	Capabilities Capabilities
}

// ContentDocument is the canonical document authorization result used by the
// content-block feature. Active is false when the document or one of its
// ancestors is archived, making the block collection read-only.
type ContentDocument struct {
	ID      string
	WorldID string
	Status  string
	Active  bool
	Read    bool
	Write   bool
}

type ServiceError struct {
	Status            int                 `json:"-"`
	Code              string              `json:"code"`
	Message           string              `json:"message"`
	FieldErrors       map[string][]string `json:"fieldErrors,omitempty"`
	RetryAfterSeconds *int                `json:"retryAfterSeconds,omitempty"`
	CurrentVersion    int                 `json:"-"`
	cause             error
}

func (e *ServiceError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func problem(status int, code, message string) *ServiceError {
	return &ServiceError{Status: status, Code: code, Message: message}
}

func fieldError(status int, code, field, message string) *ServiceError {
	result := problem(status, code, message)
	result.FieldErrors = map[string][]string{field: {message}}
	return result
}

func invalid(field, message string) *ServiceError {
	return fieldError(http.StatusUnprocessableEntity, "validation_error", field, message)
}

func unavailable(cause error) *ServiceError {
	retryAfter := 5
	result := problem(http.StatusServiceUnavailable, "service_unavailable",
		"The document service is temporarily unavailable. Try again shortly.")
	result.cause = cause
	result.RetryAfterSeconds = &retryAfter
	return result
}

func forbidden() *ServiceError {
	return problem(http.StatusForbidden, "forbidden", "You do not have permission to perform this document operation.")
}

func missingDocument() *ServiceError {
	return problem(http.StatusNotFound, "document_not_found", "The document or folder was not found.")
}

func missingWorld() *ServiceError {
	return problem(http.StatusNotFound, "world_not_found", "World was not found.")
}
