package relationtrees

import (
	"encoding/json"
	"strconv"
	"time"
)

type Tree struct {
	ID          string     `json:"id"`
	WorldID     string     `json:"worldId"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	DeletedAt   *time.Time `json:"deletedAt"`
	Version     int        `json:"version"`
}
type TreeDetail struct {
	Tree
	Variants []Variant `json:"variants"`
}
type Variant struct {
	ID              string     `json:"id"`
	TreeID          string     `json:"treeId"`
	WorldID         string     `json:"worldId"`
	Name            string     `json:"name"`
	Description     *string    `json:"description"`
	Position        int        `json:"position"`
	GraphVersion    int        `json:"graphVersion"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	DeletedAt       *time.Time `json:"deletedAt"`
	MetadataVersion int        `json:"-"`
}
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type Size struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}
type Style struct {
	Color *string `json:"color,omitempty"`
	Icon  *string `json:"icon,omitempty"`
}
type Node struct {
	ID           string  `json:"id,omitempty"`
	CardID       *string `json:"cardId"`
	Label        *string `json:"label"`
	Kind         string  `json:"kind"`
	Description  *string `json:"description"`
	ImageMediaID *string `json:"imageMediaId"`
	LifeStatus   *string `json:"lifeStatus"`
	Position     Point   `json:"position"`
	Size         *Size   `json:"size"`
	Style        Style   `json:"style"`
}
type Edge struct {
	ID             string  `json:"id,omitempty"`
	SourceNodeID   string  `json:"sourceNodeId"`
	TargetNodeID   string  `json:"targetNodeId"`
	Label          string  `json:"label"`
	Icon           *string `json:"icon"`
	RelationshipID *string `json:"relationshipId"`
	Direction      string  `json:"direction"`
	LineStyle      string  `json:"lineStyle"`
	SourceAnchor   Point   `json:"sourceAnchor"`
	TargetAnchor   Point   `json:"targetAnchor"`
	BendPoints     []Point `json:"bendPoints"`
	Color          *string `json:"color"`
}
type Annotation struct {
	ID       string  `json:"id,omitempty"`
	Kind     string  `json:"kind"`
	Text     string  `json:"text,omitempty"`
	Position *Point  `json:"position,omitempty"`
	Size     *Size   `json:"size,omitempty"`
	Points   []Point `json:"points,omitempty"`
	Color    string  `json:"color,omitempty"`
	Width    float64 `json:"width,omitempty"`
	Opacity  float64 `json:"opacity,omitempty"`
}

func (a Annotation) MarshalJSON() ([]byte, error) {
	if a.Kind == "stroke" {
		return json.Marshal(struct {
			ID      string  `json:"id"`
			Kind    string  `json:"kind"`
			Points  []Point `json:"points"`
			Color   string  `json:"color"`
			Width   float64 `json:"width"`
			Opacity float64 `json:"opacity"`
		}{a.ID, a.Kind, a.Points, a.Color, a.Width, a.Opacity})
	}
	return json.Marshal(struct {
		ID       string `json:"id"`
		Kind     string `json:"kind"`
		Text     string `json:"text"`
		Position *Point `json:"position"`
		Size     *Size  `json:"size"`
	}{a.ID, a.Kind, a.Text, a.Position, a.Size})
}

type Viewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}
type Graph struct {
	VariantID   string       `json:"variantId,omitempty"`
	Nodes       []Node       `json:"nodes"`
	Edges       []Edge       `json:"edges"`
	Annotations []Annotation `json:"annotations"`
	Viewport    *Viewport    `json:"viewport"`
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
	return &APIError{Status: 422, Code: "validation_error", Message: "Please correct the highlighted fields.", FieldErrors: []FieldError{{field, message}}}
}
func missing() *APIError { return problem(404, "not_found", "The requested resource is unavailable.") }
func unavailable() *APIError {
	return problem(503, "service_unavailable", "Relation Tree services are temporarily unavailable. Try again.")
}
func etag(v int) string { return "\"" + strconv.Itoa(v) + "\"" }
func emptyGraph(id string) Graph {
	return Graph{VariantID: id, Nodes: []Node{}, Edges: []Edge{}, Annotations: []Annotation{}}
}
