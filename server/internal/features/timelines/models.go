package timelines

import (
	"crypto/rand"
	"fmt"
	"time"
)

type Month struct {
	Name string `json:"name"`
	Days int    `json:"days"`
}
type Calendar struct {
	Kind         string  `json:"kind"`
	PresetID     *string `json:"presetId,omitempty"`
	Name         string  `json:"name"`
	Months       []Month `json:"months"`
	HoursPerDay  int     `json:"hoursPerDay"`
	LeapYearRule *string `json:"leapYearRule,omitempty"`
}
type Era struct {
	ID         string  `json:"id,omitempty"`
	TimelineID string  `json:"timelineId,omitempty"`
	Name       string  `json:"name"`
	StartYear  int     `json:"startYear"`
	EndYear    int     `json:"endYear"`
	Suffix     *string `json:"suffix"`
	Position   int     `json:"position"`
}
type Date struct {
	EraID     *string `json:"eraId,omitempty"`
	Year      int     `json:"year"`
	Month     *int    `json:"month,omitempty"`
	Day       *int    `json:"day,omitempty"`
	Hour      *int    `json:"hour,omitempty"`
	Precision string  `json:"precision"`
}
type Timeline struct {
	ID          string     `json:"id"`
	WorldID     string     `json:"worldId"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	TimeMode    string     `json:"timeMode"`
	Calendar    Calendar   `json:"calendar"`
	Eras        []Era      `json:"eras"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	DeletedAt   *time.Time `json:"deletedAt,omitempty"`
	Version     int        `json:"version"`
}
type Entry struct {
	ID           string     `json:"id"`
	TimelineID   string     `json:"timelineId"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	Description  *string    `json:"description"`
	ImageMediaID *string    `json:"imageMediaId"`
	Color        *string    `json:"color"`
	Icon         *string    `json:"icon"`
	CardIDs      []string   `json:"cardIds"`
	DisplayOrder int        `json:"displayOrder"`
	Date         *Date      `json:"date,omitempty"`
	StartDate    *Date      `json:"startDate,omitempty"`
	EndDate      *Date      `json:"endDate,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	DeletedAt    *time.Time `json:"deletedAt,omitempty"`
	Version      int        `json:"version"`
}
type Preset struct {
	ID       string   `json:"id"`
	WorldID  *string  `json:"worldId"`
	Name     string   `json:"name"`
	Calendar Calendar `json:"calendar"`
	BuiltIn  bool     `json:"builtIn"`
	Version  int      `json:"version"`
}
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}
type APIError struct {
	Status      int          `json:"-"`
	Code        string       `json:"code"`
	Message     string       `json:"message"`
	FieldErrors []FieldError `json:"fieldErrors,omitempty"`
}

func (e *APIError) Error() string { return e.Message }
func problem(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}
func invalid(field, message string) *APIError {
	e := problem(422, "validation_error", "Please correct the highlighted fields.")
	e.FieldErrors = []FieldError{{field, message}}
	return e
}
func unavailable() *APIError {
	return problem(503, "service_unavailable", "Timeline services are temporarily unavailable. Try again.")
}
func missing() *APIError { return problem(404, "not_found", "The requested resource is unavailable.") }
func uuid() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func etag(v int) string { return fmt.Sprintf("\"%d\"", v) }
