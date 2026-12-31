package contentblocks

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

const (
	BlockTypeText  = "text"
	BlockTypeMedia = "media"

	SchemaVersionV1 = 1

	MaxBlockTypeLength = 160
	maxPosition        = math.MaxInt32
	defaultRetryAfter  = 5
)

// Block is the canonical content-block envelope. Data is kept as raw JSON so
// unknown provider payloads are returned unchanged without decoding or
// normalizing provider-owned fields.
type Block struct {
	ID            string          `json:"id"`
	DocumentID    string          `json:"documentId"`
	Type          string          `json:"type"`
	SchemaVersion int             `json:"schemaVersion"`
	Position      int             `json:"position"`
	Data          json.RawMessage `json:"data"`
	CreatedBy     string          `json:"createdBy"`
	UpdatedBy     string          `json:"updatedBy"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`

	// WorldID is internal persistence context and is never serialized.
	WorldID string `json:"-"`
}

// Collection is the ordered content-block collection of a document.
type Collection struct {
	DocumentID string  `json:"documentId"`
	Version    int     `json:"version"`
	Items      []Block `json:"items"`
}

type CreateRequest struct {
	Type          string
	SchemaVersion int
	Position      *int
	Data          json.RawMessage
}

type UpdateRequest struct {
	Data json.RawMessage
}

type MoveRequest struct {
	Position int
}

// ServiceError maps directly to the shared Rossete error envelope.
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

func fieldProblem(status int, code, field, message string) *ServiceError {
	result := problem(status, code, message)
	result.FieldErrors = map[string][]string{field: {message}}
	return result
}

func validationError(field, message string) *ServiceError {
	return fieldProblem(http.StatusUnprocessableEntity, "validation_error", field, message)
}

func validationErrors(fields map[string][]string) *ServiceError {
	result := problem(http.StatusUnprocessableEntity, "validation_error", "The content block is invalid.")
	result.FieldErrors = fields
	return result
}

func invalidField(status int, code, field, message string) *ServiceError {
	return fieldProblem(status, code, field, message)
}

func badRequest(code, message string) *ServiceError {
	return problem(http.StatusBadRequest, code, message)
}

func forbidden() *ServiceError {
	return problem(http.StatusForbidden, "forbidden", "You do not have permission to perform this content-block operation.")
}

func missingDocument() *ServiceError {
	return problem(http.StatusNotFound, "document_not_found", "The document was not found.")
}

func invalidBlockID() *ServiceError {
	return problem(http.StatusBadRequest, "invalid_block_id", "Block ID must be a valid UUID.")
}

func missingBlock() *ServiceError {
	return problem(http.StatusNotFound, "block_not_found", "The content block was not found.")
}

func missingMedia() *ServiceError {
	return problem(http.StatusNotFound, "media_not_found", "The referenced media asset was not found in this World.")
}

func invalidDocumentState() *ServiceError {
	return problem(http.StatusConflict, "invalid_document_state", "Archived documents are read-only and cannot be modified.")
}

func providerUnavailable() *ServiceError {
	return problem(http.StatusConflict, "block_provider_unavailable",
		"This block type or schema version is not supported by an available provider.")
}

func idempotencyReused() *ServiceError {
	return problem(http.StatusConflict, "idempotency_key_reused",
		"This Idempotency-Key was already used with a different block creation request.")
}

func unavailable(cause error) *ServiceError {
	retryAfter := defaultRetryAfter
	result := problem(http.StatusServiceUnavailable, "service_unavailable",
		"The content-block service is temporarily unavailable. Try again shortly.")
	result.cause = cause
	result.RetryAfterSeconds = &retryAfter
	return result
}

func preconditionRequired() *ServiceError {
	return problem(http.StatusPreconditionRequired, "precondition_required", "If-Match is required.")
}

func preconditionFailed(currentVersion int) *ServiceError {
	result := problem(http.StatusPreconditionFailed, "precondition_failed",
		"This document content changed since it was last loaded. Reload it before retrying.")
	result.CurrentVersion = currentVersion
	return result
}

func normalizeID(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func validUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}

func newID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		panic(fmt.Errorf("generate content block identifier: %w", err))
	}
	data[6] = (data[6] & 0x0f) | 0x40
	data[8] = (data[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[:4], data[4:6], data[6:8], data[8:10], data[10:])
}

func cloneBlock(block Block) Block {
	clone := block
	clone.Data = append(json.RawMessage(nil), block.Data...)
	return clone
}

func cloneBlocks(blocks []Block) []Block {
	result := make([]Block, 0, len(blocks))
	for _, block := range blocks {
		result = append(result, cloneBlock(block))
	}
	return result
}
