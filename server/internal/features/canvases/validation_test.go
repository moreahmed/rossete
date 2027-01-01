package canvases

import (
	"context"
	"encoding/json"
	"testing"

	"rossete/internal/features/accounts"
	"rossete/internal/features/contentblocks"
	"rossete/internal/features/worlds"
)

func TestValidateSceneAssignsStableIDsAndCollectsCanonicalReferences(t *testing.T) {
	scene := testScene(`[
		{"type":"card","x":12,"y":-8,"card":{"cardId":"30000000-0000-4000-8000-000000000001"}},
		{"type":"image","x":0,"y":0,"image":{"mediaId":"30000000-0000-4000-8000-000000000002"}}
	]`, `[]`)

	if api := validateScene(&scene); api != nil {
		t.Fatalf("validateScene() error = %#v", api)
	}
	for _, raw := range scene.Elements {
		var element map[string]json.RawMessage
		if err := json.Unmarshal(raw, &element); err != nil {
			t.Fatal(err)
		}
		var id string
		if err := json.Unmarshal(element["id"], &id); err != nil || !validUUID(id) {
			t.Fatalf("generated element id = %q, err = %v", id, err)
		}
	}
	if len(scene.references) != 2 || scene.references[0].Kind != "card" || scene.references[1].Kind != "media" {
		t.Fatalf("references = %#v; want card and media IDs", scene.references)
	}
}

func TestValidateSceneRejectsOutOfBoundsAndUnknownElementFields(t *testing.T) {
	tests := []struct {
		name     string
		elements string
	}{
		{
			name:     "coordinate bounds",
			elements: `[{"id":"30000000-0000-4000-8000-000000000001","type":"text","x":1000001,"y":0,"text":{"text":"x"}}]`,
		},
		{
			name:     "unknown element field",
			elements: `[{"id":"30000000-0000-4000-8000-000000000001","type":"text","x":0,"y":0,"unsafe":"value","text":{"text":"x"}}]`,
		},
		{
			name:     "wrong type payload",
			elements: `[{"id":"30000000-0000-4000-8000-000000000001","type":"text","x":0,"y":0,"card":{"cardId":"30000000-0000-4000-8000-000000000002"},"text":{"text":"x"}}]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scene := testScene(test.elements, `[]`)
			if api := validateScene(&scene); api == nil || api.Status != 422 {
				t.Fatalf("validateScene() error = %#v; want 422", api)
			}
		})
	}
}

func TestValidateSceneRejectsGroupCyclesAndMultipleParents(t *testing.T) {
	t.Run("cycle", func(t *testing.T) {
		groups := `[
			{"id":"30000000-0000-4000-8000-000000000001","name":"A","childIds":["30000000-0000-4000-8000-000000000002"]},
			{"id":"30000000-0000-4000-8000-000000000002","name":"B","childIds":["30000000-0000-4000-8000-000000000001"]}
		]`
		scene := testScene(`[]`, groups)
		if api := validateScene(&scene); api == nil || api.Status != 422 {
			t.Fatalf("validateScene() error = %#v; want 422", api)
		}
	})
	t.Run("multiple parents", func(t *testing.T) {
		groups := `[
			{"id":"30000000-0000-4000-8000-000000000001","name":"A","childIds":["30000000-0000-4000-8000-000000000003"]},
			{"id":"30000000-0000-4000-8000-000000000002","name":"B","childIds":["30000000-0000-4000-8000-000000000003"]}
		]`
		elements := `[{"id":"30000000-0000-4000-8000-000000000003","type":"text","x":0,"y":0,"text":{"text":"x"}}]`
		scene := testScene(elements, groups)
		if api := validateScene(&scene); api == nil || api.Status != 422 {
			t.Fatalf("validateScene() error = %#v; want 422", api)
		}
	})
}

func TestWorldAuthorizationFailsClosedAndUsesWorldRoles(t *testing.T) {
	const worldID = "30000000-0000-4000-8000-000000000010"
	const ownerID = "30000000-0000-4000-8000-000000000011"
	const editorID = "30000000-0000-4000-8000-000000000012"
	const viewerID = "30000000-0000-4000-8000-000000000013"
	worldStore := authWorldStore{
		world: worlds.World{ID: worldID, OwnerAccountID: ownerID, Status: worlds.StatusActive},
		memberships: map[string]worlds.Membership{
			editorID: {WorldID: worldID, AccountID: editorID, RoleID: worlds.RoleEditor, Status: worlds.MembershipActive},
			viewerID: {WorldID: worldID, AccountID: viewerID, RoleID: worlds.RoleViewer, Status: worlds.MembershipActive},
		},
	}
	service := NewService(nil, worldStore, nil, nil)

	editor := accounts.Principal{AccountID: editorID, Status: accounts.StatusActive}
	if api := service.authorize(t.Context(), editor, worldID, true, false); api != nil {
		t.Fatalf("editor write authorization = %#v", api)
	}
	viewer := accounts.Principal{AccountID: viewerID, Status: accounts.StatusActive}
	if api := service.authorize(t.Context(), viewer, worldID, false, false); api != nil {
		t.Fatalf("viewer read authorization = %#v", api)
	}
	if api := service.authorize(t.Context(), viewer, worldID, true, false); api == nil || api.Status != 403 {
		t.Fatalf("viewer write authorization = %#v; want 403", api)
	}
	if api := NewService(nil, nil, nil, nil).authorize(t.Context(), editor, worldID, false, false); api == nil || api.Status != 503 {
		t.Fatalf("missing authorization dependency = %#v; want fail-closed 503", api)
	}
}

func TestCanvasBlockProviderValidatesReferenceAndFailsClosedWithoutService(t *testing.T) {
	provider := NewBlockProvider(nil)
	if provider.Type() != "tool.canvas" || !provider.SupportsVersion(1) || provider.SupportsVersion(2) {
		t.Fatalf("provider type/version = %q; unexpected", provider.Type())
	}
	payload := json.RawMessage(`{"canvasId":"30000000-0000-4000-8000-000000000010","viewMode":"preview","showTitle":true}`)
	api := provider.Validate(contentblocks.ValidationContext{}, 1, payload)
	if api == nil || api.Status != 503 {
		t.Fatalf("missing Canvas authorization service = %#v; want fail-closed 503", api)
	}
	api = provider.Validate(contentblocks.ValidationContext{}, 1, json.RawMessage(`{"canvasId":"bad","unknown":true}`))
	if api == nil || api.Status != 422 {
		t.Fatalf("invalid block payload = %#v; want 422", api)
	}
}

func TestStrongETagRequiresResourceAndVersion(t *testing.T) {
	if version, ok := parseStrongETag(`"scene-12"`, "scene"); !ok || version != 12 {
		t.Fatalf("parseStrongETag scene = (%d, %v); want (12, true)", version, ok)
	}
	for _, value := range []string{`W/"scene-12"`, `"metadata-12"`, `"scene-0"`, `"scene-+1"`, `"scene-01"`, `*`} {
		if _, ok := parseStrongETag(value, "scene"); ok {
			t.Fatalf("parseStrongETag(%q) succeeded; want strong scene ETag rejection", value)
		}
	}
}

type authWorldStore struct {
	world       worlds.World
	memberships map[string]worlds.Membership
}

func (s authWorldStore) Get(_ context.Context, id string) (worlds.World, error) {
	if id != s.world.ID {
		return worlds.World{}, worlds.ErrWorldNotFound
	}
	return s.world, nil
}

func (s authWorldStore) GetMembership(_ context.Context, _, accountID string) (worlds.Membership, error) {
	member, ok := s.memberships[accountID]
	if !ok {
		return worlds.Membership{}, worlds.ErrMembershipNotFound
	}
	return member, nil
}

func testScene(elements, groups string) Scene {
	return Scene{
		CanvasID:      "30000000-0000-4000-8000-000000000010",
		SchemaVersion: 1,
		SceneVersion:  1,
		Elements:      rawMessages(elements),
		Groups:        rawMessages(groups),
		Viewport:      json.RawMessage(`{"x":0,"y":0,"zoom":1}`),
	}
}

func rawMessages(raw string) []json.RawMessage {
	var values []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		panic(err)
	}
	if values == nil {
		return []json.RawMessage{}
	}
	return values
}
