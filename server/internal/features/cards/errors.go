package cards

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

func systemCardTypeReadOnly() *ServiceError {
	return &ServiceError{
		Status: http.StatusForbidden, Code: "system_card_type_read_only",
		Message: "System Card types are read-only.",
	}
}

func notFound(code, message string) *ServiceError {
	return &ServiceError{Status: http.StatusNotFound, Code: code, Message: message}
}

func conflict(code, message string) *ServiceError {
	return &ServiceError{Status: http.StatusConflict, Code: code, Message: message}
}

func conflictWithFields(code, message string, fields []FieldError) *ServiceError {
	return &ServiceError{Status: http.StatusConflict, Code: code, Message: message, FieldErrors: fields}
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

// Sentinel errors returned by Card repositories.
var (
	ErrCardNotFound                = errors.New("card not found")
	ErrCardTypeNotFound            = errors.New("card type not found")
	ErrCardVersionConflict         = errors.New("card version conflict")
	ErrCardTypeVersionConflict     = errors.New("card type version conflict")
	ErrCardTypeNameExists          = errors.New("card type name already exists")
	ErrCardTemplateNotFound        = errors.New("card template not found")
	ErrCardTemplateVersionConflict = errors.New("card template version conflict")
	ErrCardTemplateNameExists      = errors.New("card template name already exists")
	ErrCardExists                  = errors.New("card already exists")
)

// Sentinel errors returned by optional media/document integration hooks.
var (
	ErrMediaNotFound  = errors.New("media asset not found")
	ErrMediaForbidden = errors.New("media asset forbidden")
)
