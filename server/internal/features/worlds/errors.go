package worlds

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

func preconditionRequired() *ServiceError {
	return &ServiceError{
		Status:  http.StatusPreconditionRequired,
		Code:    "precondition_required",
		Message: "If-Match header with the latest World version is required.",
	}
}

func preconditionFailed(currentVersion int) *ServiceError {
	version := currentVersion
	return &ServiceError{
		Status:         http.StatusPreconditionFailed,
		Code:           "precondition_failed",
		Message:        fmt.Sprintf("The World was modified by another request. Current version is %d. Reload and try again.", currentVersion),
		CurrentVersion: &version,
	}
}

// Sentinel errors returned by World repositories.
var (
	ErrWorldNotFound      = errors.New("world not found")
	ErrMembershipNotFound = errors.New("world membership not found")
	ErrVersionConflict    = errors.New("world version conflict")
	ErrWorldExists        = errors.New("world already exists")
)
