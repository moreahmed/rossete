package media

import (
	"image/color"
	"net/http"
	"testing"
)

func TestResolveContentMediaAuthorizationAndVisibility(t *testing.T) {
	f := newMediaFixture(t)
	pngData := encodeTestPNG(t, 8, 8, solidColor(color.NRGBA{R: 10, G: 120, B: 220, A: 255}))
	asset := f.uploadOK(testWorldID, "owner", testUUID(600), "content.png", pngData, nil, nil)

	check := func(name string, actorRole, worldID, mediaID string, want bool) {
		t.Helper()
		allowed, err := f.service.ResolveContentMedia(
			t.Context(), f.principals[actorRole], worldID, mediaID,
		)
		if err != nil || allowed != want {
			t.Fatalf("%s ResolveContentMedia = %v, %v; want %v", name, allowed, err, want)
		}
	}
	check("owner active asset", "owner", testWorldID, asset.ID, true)
	check("member with read access", "viewer", testWorldID, asset.ID, true)
	check("non-member", "outsider", testWorldID, asset.ID, false)
	check("other World owner", "otherOwner", testWorldID, asset.ID, false)
	check("cross-World lookup", "owner", testOtherWorldID, asset.ID, false)
	check("unknown asset", "owner", testWorldID, testUUID(601), false)
	check("invalid asset id", "owner", testWorldID, "not-a-uuid", false)
	check("invalid World", "owner", "not-a-uuid", asset.ID, false)

	deleted := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, asset.ID), "owner", "", map[string]string{"If-Match": `"1"`})
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete asset status = %d body=%s", deleted.Code, deleted.Body.String())
	}
	check("removed asset", "owner", testWorldID, asset.ID, false)
}
