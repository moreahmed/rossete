package canvases

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxSceneBytes    = 10 << 20
	maxSceneElements = 2000
	maxSceneGroups   = 500
	maxScenePoints   = 20000
)

type Canvas struct {
	ID              string    `json:"id"`
	WorldID         string    `json:"worldId"`
	Name            string    `json:"name"`
	Description     *string   `json:"description"`
	CreatedBy       string    `json:"createdBy"`
	UpdatedBy       string    `json:"updatedBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
	MetadataVersion int       `json:"metadataVersion"`
	SceneVersion    int       `json:"sceneVersion"`
}

type CanvasList struct {
	Items      []Canvas `json:"items"`
	NextCursor *string  `json:"nextCursor"`
}

type CreateRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

type UpdateRequest struct {
	Name           *string
	Description    *string
	DescriptionSet bool
}

type Scene struct {
	CanvasID      string            `json:"canvasId"`
	SchemaVersion int               `json:"schemaVersion"`
	SceneVersion  int               `json:"sceneVersion"`
	Elements      []json.RawMessage `json:"elements"`
	Groups        []json.RawMessage `json:"groups"`
	Viewport      json.RawMessage   `json:"viewport"`
	references    []sceneReference
}

type APIError struct {
	Status            int                 `json:"-"`
	Code              string              `json:"code"`
	Message           string              `json:"message"`
	FieldErrors       map[string][]string `json:"fieldErrors,omitempty"`
	RetryAfterSeconds *int                `json:"retryAfterSeconds,omitempty"`
}

func (e *APIError) Error() string { return e.Message }

func problem(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}

func invalid(field, message string) *APIError {
	e := problem(422, "validation_error", "Please correct the highlighted fields.")
	e.FieldErrors = map[string][]string{field: {message}}
	return e
}

func missing() *APIError {
	return problem(404, "not_found", "The requested resource is unavailable.")
}

func unavailable() *APIError {
	retryAfter := 5
	api := problem(503, "service_unavailable", "Canvas services are temporarily unavailable. Try again.")
	api.RetryAfterSeconds = &retryAfter
	return api
}

func conflict(code, message string) *APIError { return problem(409, code, message) }

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate UUID: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func validUUID(value string) bool     { return uuidPattern.MatchString(value) }
func normalizeID(value string) string { return strings.ToLower(value) }

func metadataETag(version int) string { return fmt.Sprintf(`"metadata-%d"`, version) }
func sceneETag(version int) string    { return fmt.Sprintf(`"scene-%d"`, version) }

func parseCursor(value string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return time.Time{}, "", err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 2 || !validUUID(parts[1]) {
		return time.Time{}, "", fmt.Errorf("invalid cursor")
	}
	nanos, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, "", err
	}
	return time.Unix(0, nanos).UTC(), normalizeID(parts[1]), nil
}

func encodeCursor(canvas Canvas) string {
	raw := strconv.FormatInt(canvas.UpdatedAt.UTC().UnixNano(), 10) + "|" + canvas.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func newEmptyScene(canvasID string) Scene {
	return Scene{
		CanvasID:      canvasID,
		SchemaVersion: 1,
		SceneVersion:  1,
		Elements:      []json.RawMessage{},
		Groups:        []json.RawMessage{},
		Viewport:      json.RawMessage(`{"x":0,"y":0,"zoom":1}`),
	}
}

func parseStrongETag(value, prefix string) (int, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, `"`+prefix+`-`) || !strings.HasSuffix(value, `"`) {
		return 0, false
	}
	rawVersion := strings.TrimSuffix(strings.TrimPrefix(value, `"`+prefix+`-`), `"`)
	if rawVersion == "" || rawVersion[0] == '0' {
		return 0, false
	}
	for _, char := range rawVersion {
		if char < '0' || char > '9' {
			return 0, false
		}
	}
	version, err := strconv.Atoi(rawVersion)
	return version, err == nil && version > 0
}

func isNull(raw json.RawMessage) bool { return strings.TrimSpace(string(raw)) == "null" }
