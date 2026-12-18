package accounts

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

func tooManyAttempts(retryAfterSeconds int) *ServiceError {
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	return &ServiceError{
		Status:            http.StatusTooManyRequests,
		Code:              "too_many_attempts",
		Message:           "Too many login attempts. Try again later.",
		RetryAfterSeconds: &retryAfterSeconds,
	}
}

// invalidCredentials deliberately returns the same response for unknown
// emails, wrong passwords, pending accounts, and deactivated accounts so the
// endpoint cannot be used for account enumeration.
func invalidCredentials() *ServiceError {
	return &ServiceError{
		Status:  http.StatusUnauthorized,
		Code:    "invalid_credentials",
		Message: "Invalid email or password.",
	}
}

func invalidRefreshToken() *ServiceError {
	return &ServiceError{
		Status:  http.StatusUnauthorized,
		Code:    "invalid_token",
		Message: "Refresh token is invalid or expired.",
	}
}

// Sentinel errors returned by repositories and authenticators.
var (
	ErrNotFound           = errors.New("account not found")
	ErrEmailExists        = errors.New("email already exists")
	ErrVersionConflict    = errors.New("account version conflict")
	ErrUnavailable        = errors.New("dependency unavailable")
	ErrUnauthenticated    = errors.New("unauthenticated")
	ErrCredentialNotFound = errors.New("credential not found")
	ErrSessionNotFound    = errors.New("session not found")
	ErrSessionExists      = errors.New("session already exists")
)
