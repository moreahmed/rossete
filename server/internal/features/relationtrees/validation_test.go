package relationtrees

import "testing"

const nodeOne = "11111111-1111-4111-8111-111111111111"
const nodeTwo = "22222222-2222-4222-8222-222222222222"
const edgeOne = "33333333-3333-4333-8333-333333333333"

func testGraph() Graph {
	first := "Ada"
	second := "Bora"
	return Graph{Nodes: []Node{{ID: nodeOne, Label: &first, Kind: "character", Position: Point{0, 0}}, {ID: nodeTwo, Label: &second, Kind: "character", Position: Point{100, 0}}}, Edges: []Edge{{ID: edgeOne, SourceNodeID: nodeOne, TargetNodeID: nodeTwo, Label: "sibling", Direction: "undirected", LineStyle: "dashed", SourceAnchor: Point{1, 0.5}, TargetAnchor: Point{0, 0.5}, BendPoints: []Point{}}}, Annotations: []Annotation{}}
}
func TestValidateGraph(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Graph)
		field  string
	}{
		{"valid", func(*Graph) {}, ""},
		{"duplicate ID", func(g *Graph) { g.Nodes[1].ID = nodeOne }, "nodes[1].id"},
		{"missing endpoint", func(g *Graph) { g.Edges[0].TargetNodeID = "44444444-4444-4444-8444-444444444444" }, "edges[0]"},
		{"self edge", func(g *Graph) { g.Edges[0].TargetNodeID = nodeOne }, "edges[0]"},
		{"invalid anchor", func(g *Graph) { g.Edges[0].SourceAnchor.X = 1.2 }, "edges[0]"},
		{"life status on other kind", func(g *Graph) { g.Nodes[0].Kind = "other"; status := "alive"; g.Nodes[0].LifeStatus = &status }, "nodes[0].lifeStatus"},
		{"markup", func(g *Graph) { g.Edges[0].Label = "<script>" }, "edges[0]"},
		{"blank independent label", func(g *Graph) { g.Nodes[0].Label = nil }, "nodes[0].label"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := testGraph()
			tc.change(&g)
			api := validateGraph(g)
			if tc.field == "" {
				if api != nil {
					t.Fatalf("unexpected error: %+v", api)
				}
				return
			}
			if api == nil || len(api.FieldErrors) == 0 || api.FieldErrors[0].Field != tc.field {
				t.Fatalf("expected field %q, got %+v", tc.field, api)
			}
		})
	}
}
func TestDuplicateVariantRemapsElementIDsAndKeepsReferences(t *testing.T) {
	g := testGraph()
	old := g.Nodes[0].ID
	g.Edges[0].RelationshipID = &old
	remapAll(&g)
	if g.Nodes[0].ID == old || g.Edges[0].SourceNodeID != g.Nodes[0].ID || g.Edges[0].RelationshipID == nil || *g.Edges[0].RelationshipID != old {
		t.Fatalf("bad duplicate remap: %+v", g)
	}
}
