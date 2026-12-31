package media

import (
	"errors"
	"fmt"
	"net/http"
)

// ServiceError is a typed error that maps directly to an API error response.
type ServiceError struct {
	Status            int
	Code              string
	Message           string
	FieldErrors       []FieldError
	RetryAfterSeconds *int
	CurrentVersion    *int
}

func (e *ServiceError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// FieldError describes a single validation failure for an API field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ErrorResponse is the canonical API error envelope.
type ErrorResponse struct {
	Code              string       `json:"code"`
	Message           string       `json:"message"`
	FieldErrors       []FieldError `json:"fieldErrors,omitempty"`
	RetryAfterSeconds *int         `json:"retryAfterSeconds,omitempty"`
}

func validationError(status int, fields []FieldError) *ServiceError {
	message := "Request validation failed."
	if status == http.StatusBadRequest {
		message = "Invalid request."
	}
	return &ServiceError{
		Status:      status,
		Code:        "validation_error",
		Message:     message,
		FieldErrors: fields,
	}
}

func badRequest(code, message string) *ServiceError {
	return &ServiceError{Status: http.StatusBadRequest, Code: code, Message: message}
}

func unauthorized(message string) *ServiceError {
	return &ServiceError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: message}
}

func forbidden(message string) *ServiceError {
	return &ServiceError{Status: http.StatusForbidden, Code: "forbidden", Message: message}
}

func notFound(code, message string) *ServiceError {
	return &ServiceError{Status: http.StatusNotFound, Code: code, Message: message}
}

func conflict(code, message string) *ServiceError {
	return &ServiceError{Status: http.StatusConflict, Code: code, Message: message}
}

func unavailable(message string) *ServiceError {
	retryAfter := 5
	return &ServiceError{
		Status:            http.StatusServiceUnavailable,
		Code:              "service_unavailable",
		Message:           message,
		RetryAfterSeconds: &retryAfter,
	}
}

func preconditionRequired(resource string) *ServiceError {
	return &ServiceError{
		Status:  http.StatusPreconditionRequired,
		Code:    "precondition_required",
		Message: fmt.Sprintf("If-Match header with the latest %s version is required.", resource),
	}
}

func preconditionFailed(resource string, currentVersion int) *ServiceError {
	version := currentVersion
	return &ServiceError{
		Status:         http.StatusPreconditionFailed,
		Code:           "precondition_failed",
		Message:        fmt.Sprintf("The %s was modified by another request. Current version is %d. Reload and try again.", resource, currentVersion),
		CurrentVersion: &version,
	}
}

func unsupportedMediaType(message string) *ServiceError {
	return &ServiceError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: message}
}

func payloadTooLarge(message string) *ServiceError {
	return &ServiceError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: message}
}

// Sentinel errors returned by media repositories.
var (
	ErrMediaNotFound        = errors.New("media asset not found")
	ErrVersionConflict      = errors.New("media asset version conflict")
	ErrIdempotencyKeyReused = errors.New("idempotency key reused with different bytes")
)

// Sentinel errors returned by the blob store.
var (
	ErrBlobNotFound = errors.New("blob not found")
)
