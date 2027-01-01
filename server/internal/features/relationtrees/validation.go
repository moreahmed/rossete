package relationtrees

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var idPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
var iconPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,99}$`)

func validID(s string) bool { return idPattern.MatchString(s) }
func itoa(i int) string     { return strconv.Itoa(i) }
func bounded(s string, min, max int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= min && n <= max && !strings.ContainsAny(s, "<>")
}
func finite(v, min, max float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= min && v <= max
}
func canvas(p Point) bool { return finite(p.X, -1e6, 1e6) && finite(p.Y, -1e6, 1e6) }
func anchor(p Point) bool { return finite(p.X, 0, 1) && finite(p.Y, 0, 1) }
func size(s *Size) bool {
	return s != nil && finite(s.Width, 0.000001, 2000) && finite(s.Height, 0.000001, 2000)
}
func optionalText(s *string, max int) bool {
	return s == nil || utf8.RuneCountInString(*s) <= max && !strings.ContainsAny(*s, "<>")
}
func optionalID(s *string) bool    { return s == nil || validID(*s) }
func optionalColor(s *string) bool { return s == nil || colorPattern.MatchString(*s) }
func optionalIcon(s *string) bool  { return s == nil || iconPattern.MatchString(*s) }
func validateGraph(g Graph) *APIError {
	if len(g.Nodes) > 2000 || len(g.Edges) > 5000 || len(g.Annotations) > 2000 {
		return invalid("graph", "Too many graph elements.")
	}
	ids := map[string]bool{}
	nodes := map[string]Node{}
	for i, n := range g.Nodes {
		f := "nodes[" + itoa(i) + "]"
		if n.ID != "" {
			if !validID(n.ID) || ids[n.ID] {
				return invalid(f+".id", "Use a unique UUID.")
			}
			ids[n.ID] = true
			nodes[n.ID] = n
		}
		if !optionalID(n.CardID) || !optionalID(n.ImageMediaID) || !optionalText(n.Label, 200) || !optionalText(n.Description, 2000) || !optionalColor(n.Style.Color) || !optionalIcon(n.Style.Icon) {
			return invalid(f, "Node fields are invalid.")
		}
		if n.CardID == nil && (n.Label == nil || !bounded(*n.Label, 1, 200)) {
			return invalid(f+".label", "Independent nodes require a label.")
		}
		if n.Kind != "character" && n.Kind != "entity" && n.Kind != "group" && n.Kind != "place" && n.Kind != "other" {
			return invalid(f+".kind", "Choose a supported node kind.")
		}
		if n.LifeStatus != nil && (n.Kind != "character" || (*n.LifeStatus != "alive" && *n.LifeStatus != "deceased")) {
			return invalid(f+".lifeStatus", "Life status is only available for characters.")
		}
		if !canvas(n.Position) || (n.Size != nil && !size(n.Size)) {
			return invalid(f+".position", "Node geometry is invalid.")
		}
	}
	for i, e := range g.Edges {
		f := "edges[" + itoa(i) + "]"
		if e.ID != "" {
			if !validID(e.ID) || ids[e.ID] {
				return invalid(f+".id", "Use a unique UUID.")
			}
			ids[e.ID] = true
		}
		if e.SourceNodeID == e.TargetNodeID || nodes[e.SourceNodeID].ID == "" || nodes[e.TargetNodeID].ID == "" {
			return invalid(f, "Edges must connect two different nodes.")
		}
		if !bounded(e.Label, 1, 100) || !optionalIcon(e.Icon) || !optionalID(e.RelationshipID) || !optionalColor(e.Color) {
			return invalid(f, "Edge fields are invalid.")
		}
		if e.Direction != "directed" && e.Direction != "undirected" {
			return invalid(f+".direction", "Choose a direction.")
		}
		if e.LineStyle != "solid" && e.LineStyle != "dashed" && e.LineStyle != "dotted" {
			return invalid(f+".lineStyle", "Choose a line style.")
		}
		if !anchor(e.SourceAnchor) || !anchor(e.TargetAnchor) || len(e.BendPoints) > 20 {
			return invalid(f, "Edge geometry is invalid.")
		}
		for _, p := range e.BendPoints {
			if !canvas(p) {
				return invalid(f+".bendPoints", "Bend points are invalid.")
			}
		}
	}
	for i, a := range g.Annotations {
		f := "annotations[" + itoa(i) + "]"
		if a.ID != "" {
			if !validID(a.ID) || ids[a.ID] {
				return invalid(f+".id", "Use a unique UUID.")
			}
			ids[a.ID] = true
		}
		if a.Kind == "text" {
			if !bounded(a.Text, 1, 5000) || a.Position == nil || !canvas(*a.Position) || !size(a.Size) {
				return invalid(f, "Text annotation is invalid.")
			}
		} else if a.Kind == "stroke" {
			if len(a.Points) < 2 || len(a.Points) > 10000 || !colorPattern.MatchString(a.Color) || !finite(a.Width, 0.5, 64) || !finite(a.Opacity, 0, 1) {
				return invalid(f, "Stroke is invalid.")
			}
			for _, p := range a.Points {
				if !canvas(p) {
					return invalid(f+".points", "Stroke point is invalid.")
				}
			}
		} else {
			return invalid(f+".kind", "Choose an annotation kind.")
		}
	}
	if g.Viewport != nil && (!finite(g.Viewport.X, -1e6, 1e6) || !finite(g.Viewport.Y, -1e6, 1e6) || !finite(g.Viewport.Zoom, 0.1, 4)) {
		return invalid("viewport", "Viewport is invalid.")
	}
	b, _ := json.Marshal(g)
	if len(b) > 5<<20 {
		return problem(413, "payload_too_large", "Graph exceeds 5 MiB.")
	}
	return nil
}
