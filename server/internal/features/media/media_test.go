package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestAuthorizationViewerAndWorldScope(t *testing.T) {
	f := newMediaFixture(t)
	pngData := encodeTestPNG(t, 32, 16, solidColor(color.NRGBA{R: 10, G: 120, B: 220, A: 255}))
	asset := f.uploadOK(testWorldID, "owner", testUUID(1), "hero.png", pngData, nil, []string{"Cover"})

	// Viewer can browse, inspect, download, list tags and usages, but cannot mutate.
	listRec := f.doJSON(http.MethodGet, baseWorldMediaPath, "viewer", "", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("viewer list status = %d, body = %s", listRec.Code, listRec.Body.String())
	}
	if got := listRec.Header().Get("X-Rossete-Can-Manage-Media"); got != "false" {
		t.Fatalf("viewer capability header = %q, want false", got)
	}
	if page := decodePageResponse(t, listRec); len(page.Items) != 1 || page.Items[0].ID != asset.ID {
		t.Fatalf("viewer list items = %+v", page.Items)
	}

	getRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, asset.ID), "viewer", "", nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("viewer get status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if got := getRec.Header().Get("X-Rossete-Can-Manage-Media"); got != "false" {
		t.Fatalf("viewer get capability header = %q, want false", got)
	}
	if got := getRec.Header().Get("ETag"); got != `"1"` {
		t.Fatalf("viewer get ETag = %q, want \"1\"", got)
	}

	contentRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, asset.ID)+"/content", "viewer", "", nil)
	if contentRec.Code != http.StatusOK {
		t.Fatalf("viewer content status = %d, body = %s", contentRec.Code, contentRec.Body.String())
	}
	if !bytes.Equal(contentRec.Body.Bytes(), pngData) {
		t.Fatalf("viewer content bytes differ from uploaded bytes")
	}
	if got := contentRec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content type = %q, want image/png", got)
	}
	if got := contentRec.Header().Get("ETag"); got != `"`+sha256Hex(pngData)+`"` {
		t.Fatalf("content ETag = %q, want byte ETag", got)
	}
	if got := contentRec.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := contentRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}

	tagsRec := f.doJSON(http.MethodGet, "/api/v1/worlds/"+testWorldID+"/media-tags", "viewer", "", nil)
	if tagsRec.Code != http.StatusOK {
		t.Fatalf("viewer tags status = %d, body = %s", tagsRec.Code, tagsRec.Body.String())
	}
	if got := tagsRec.Header().Get("X-Rossete-Can-Manage-Media"); got != "false" {
		t.Fatalf("viewer tags capability header = %q", got)
	}
	if tags := decodeTagListResponse(t, tagsRec); len(tags.Items) != 1 || tags.Items[0].Tag != "cover" || tags.Items[0].Count != 1 {
		t.Fatalf("tags = %+v", tags.Items)
	}

	usagesRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, asset.ID)+"/usages", "viewer", "", nil)
	if usagesRec.Code != http.StatusOK {
		t.Fatalf("viewer usages status = %d, body = %s", usagesRec.Code, usagesRec.Body.String())
	}
	if page := decodeUsagePageResponse(t, usagesRec); len(page.Items) != 0 {
		t.Fatalf("viewer usages = %+v", page.Items)
	}

	viewerMutations := []struct {
		name   string
		method string
		path   string
		body   string
		header map[string]string
	}{
		{"upload", http.MethodPost, baseWorldMediaPath, "", nil},
		{"patch", http.MethodPatch, mediaItemPath(testWorldID, asset.ID), `{"name":"Nope"}`, map[string]string{"If-Match": `"1"`}},
		{"delete", http.MethodDelete, mediaItemPath(testWorldID, asset.ID), "", map[string]string{"If-Match": `"1"`}},
		{"restore", http.MethodPost, mediaItemPath(testWorldID, asset.ID) + "/restore", "", map[string]string{"If-Match": `"1"`}},
	}
	for _, mutation := range viewerMutations {
		var rec = f.doJSON(mutation.method, mutation.path, "viewer", mutation.body, mutation.header)
		if mutation.name == "upload" {
			rec = f.uploadImage(testWorldID, "viewer", testUUID(2), "nope.png", pngData, nil, nil, nil)
		}
		if rec.Code != http.StatusForbidden {
			t.Fatalf("viewer %s status = %d, body = %s", mutation.name, rec.Code, rec.Body.String())
		}
		if errResp := decodeErrorResponse(t, rec); errResp.Code != "forbidden" {
			t.Fatalf("viewer %s error code = %q", mutation.name, errResp.Code)
		}
	}
	// Authorization precedes body/query validation for mutations.
	if rec := f.doJSON(http.MethodPatch, mediaItemPath(testWorldID, asset.ID), "viewer", "{not-json", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer malformed patch status = %d, want 403", rec.Code)
	}
	if rec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, asset.ID)+"?confirmInUse=maybe", "viewer", "", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer malformed delete status = %d, want 403", rec.Code)
	}

	// Editor and admin are managers.
	editorRec := f.uploadImage(testWorldID, "editor", testUUID(3), "editor.png", pngData, nil, nil, nil)
	if editorRec.Code != http.StatusCreated {
		t.Fatalf("editor upload status = %d, body = %s", editorRec.Code, editorRec.Body.String())
	}
	if got := editorRec.Header().Get("X-Rossete-Can-Manage-Media"); got != "true" {
		t.Fatalf("editor upload capability header = %q", got)
	}
	if got := editorRec.Header().Get("Location"); got == "" {
		t.Fatalf("upload Location header missing")
	}
	editorAsset := decodeAssetResponse(t, editorRec)
	patchRec := f.doJSON(http.MethodPatch, mediaItemPath(testWorldID, editorAsset.ID), "editor", `{"name":"Edited"}`, map[string]string{"If-Match": `"1"`})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("editor patch status = %d, body = %s", patchRec.Code, patchRec.Body.String())
	}
	deleteRec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, editorAsset.ID), "editor", "", map[string]string{"If-Match": `"2"`})
	if deleteRec.Code != http.StatusNoContent {
		t.Fatalf("editor delete status = %d, body = %s", deleteRec.Code, deleteRec.Body.String())
	}
	restoreRec := f.doJSON(http.MethodPost, mediaItemPath(testWorldID, editorAsset.ID)+"/restore", "editor", "", map[string]string{"If-Match": `"3"`})
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("editor restore status = %d, body = %s", restoreRec.Code, restoreRec.Body.String())
	}

	// Unauthenticated requests are rejected with a bearer challenge.
	unauth := f.doJSON(http.MethodGet, baseWorldMediaPath, "", "", nil)
	if unauth.Code != http.StatusUnauthorized || unauth.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("unauthenticated status = %d, challenge = %q", unauth.Code, unauth.Header().Get("WWW-Authenticate"))
	}

	// Non-members, platform_admins without membership, and deleted Worlds get 404.
	for _, role := range []string{"outsider", "platform"} {
		rec := f.doJSON(http.MethodGet, baseWorldMediaPath, role, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s list status = %d, want 404", role, rec.Code)
		}
		rec = f.doJSON(http.MethodGet, mediaItemPath(testWorldID, asset.ID), role, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s get status = %d, want 404", role, rec.Code)
		}
		rec = f.doJSON(http.MethodGet, mediaItemPath(testWorldID, asset.ID)+"/content", role, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s content status = %d, want 404", role, rec.Code)
		}
	}
	if rec := f.doJSON(http.MethodGet, baseDeletedMediaURL, "owner", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted world list status = %d, want 404", rec.Code)
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath, "super", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("super_admin list status = %d, body = %s", rec.Code, rec.Body.String())
	} else if got := rec.Header().Get("X-Rossete-Can-Manage-Media"); got != "true" {
		t.Fatalf("super_admin capability header = %q", got)
	}

	// Cross-World asset IDs are not visible through another World.
	otherAsset := f.uploadOK(testOtherWorldID, "otherOwner", testUUID(4), "other.png", pngData, nil, nil)
	for _, path := range []string{
		mediaItemPath(testWorldID, otherAsset.ID),
		mediaItemPath(testWorldID, otherAsset.ID) + "/content",
		mediaItemPath(testWorldID, otherAsset.ID) + "/usages",
		mediaItemPath(testOtherWorldID, asset.ID),
		mediaItemPath(testOtherWorldID, asset.ID) + "/content",
	} {
		role := "owner"
		if strings.Contains(path, testOtherWorldID) {
			role = "otherOwner"
		}
		if rec := f.doJSON(http.MethodGet, path, role, "", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("cross-world GET %s status = %d, want 404 (body %s)", path, rec.Code, rec.Body.String())
		}
	}

	// Removed assets are visible and served to managers only.
	removed := f.uploadOK(testWorldID, "owner", testUUID(5), "removed.png", pngData, nil, nil)
	delRec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, removed.ID), "owner", "", map[string]string{"If-Match": `"1"`})
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?status=deleted", "viewer", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer deleted list status = %d, want 403", rec.Code)
	}
	for _, suffix := range []string{"", "/content", "/usages"} {
		if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, removed.ID)+suffix, "viewer", "", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("viewer removed asset %q status = %d, want 404", suffix, rec.Code)
		}
	}
	managerGet := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, removed.ID), "owner", "", nil)
	if managerGet.Code != http.StatusOK {
		t.Fatalf("owner removed get status = %d, body = %s", managerGet.Code, managerGet.Body.String())
	}
	if got := decodeAssetResponse(t, managerGet); got.Status != StatusDeleted || got.DeletedAt == nil {
		t.Fatalf("removed asset response = %+v", got)
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, removed.ID)+"/content", "owner", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("owner removed content status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?status=deleted", "owner", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("owner deleted list status = %d", rec.Code)
	} else if page := decodePageResponse(t, rec); len(page.Items) != 1 || page.Items[0].ID != removed.ID {
		t.Fatalf("owner deleted list items = %+v", page.Items)
	}
}

func TestUploadRejectsInvalidFilesWithoutWriting(t *testing.T) {
	f := newMediaFixture(t)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	spoofed := []byte("this is definitely not an image")
	bomb := pngHeaderOnly(10000, 10000)
	corruptPNG := pngHeaderOnly(10, 10)
	oversized := bytes.Repeat([]byte{0xFF}, 513)

	cases := []struct {
		name       string
		filename   string
		data       []byte
		wantStatus int
	}{
		{"svg", "image.png", svg, http.StatusUnsupportedMediaType},
		{"spoofed text as jpeg", "photo.jpg", spoofed, http.StatusUnsupportedMediaType},
		{"corrupt png", "broken.png", corruptPNG, http.StatusUnprocessableEntity},
		{"corrupt jpeg", "broken.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x01}, http.StatusUnprocessableEntity},
		{"decompression bomb", "bomb.png", bomb, http.StatusUnprocessableEntity},
	}
	for index, tc := range cases {
		rec := f.uploadImage(testWorldID, "owner", testUUID(100+index), tc.filename, tc.data, nil, nil, nil)
		if rec.Code != tc.wantStatus {
			t.Fatalf("%s status = %d, want %d (body %s)", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
		}
		if tc.name == "decompression bomb" {
			if errResp := decodeErrorResponse(t, rec); errResp.Code != "image_too_large" {
				t.Fatalf("bomb error code = %q", errResp.Code)
			}
		}
	}

	// Empty file.
	if rec := f.uploadImage(testWorldID, "owner", testUUID(110), "empty.png", nil, nil, nil, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty file status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Oversized file against the configured maximum.
	originalMax := f.service.maxUploadBytes
	f.service.maxUploadBytes = 512
	overRec := f.uploadImage(testWorldID, "owner", testUUID(111), "large.png", oversized, nil, nil, nil)
	f.service.maxUploadBytes = originalMax
	if overRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d, want 413 (body %s)", overRec.Code, overRec.Body.String())
	}

	// Invalid metadata is rejected too.
	validPNG := encodeTestPNG(t, 10, 10, solidColor(color.NRGBA{R: 255, A: 255}))
	if rec := f.uploadImage(testWorldID, "owner", testUUID(112), "ok.png", validPNG, nil, []string{""}, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty tag status = %d, body = %s", rec.Code, rec.Body.String())
	}
	longName := strings.Repeat("n", 201)
	if rec := f.uploadImage(testWorldID, "owner", testUUID(113), "ok.png", validPNG, &longName, nil, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("long name status = %d, body = %s", rec.Code, rec.Body.String())
	}
	tooManyTags := make([]string, 21)
	for i := range tooManyTags {
		tooManyTags[i] = testUUID(i + 1)
	}
	if rec := f.uploadImage(testWorldID, "owner", testUUID(114), "ok.png", validPNG, nil, tooManyTags, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("too many tags status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Idempotency-Key and content-type requirements.
	noKey := f.uploadImage(testWorldID, "owner", "", "ok.png", validPNG, nil, nil, nil)
	if noKey.Code != http.StatusBadRequest {
		t.Fatalf("missing Idempotency-Key status = %d, body = %s", noKey.Code, noKey.Body.String())
	}
	badKey := f.uploadImage(testWorldID, "owner", "not-a-uuid", "ok.png", validPNG, nil, nil, nil)
	if badKey.Code != http.StatusBadRequest {
		t.Fatalf("invalid Idempotency-Key status = %d, body = %s", badKey.Code, badKey.Body.String())
	}
	nonMultipart := f.request(
		http.MethodPost, baseWorldMediaPath, "owner", strings.NewReader(`{"name":"x"}`),
		"application/json", map[string]string{"Idempotency-Key": testUUID(115)},
	)
	if nonMultipart.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-multipart status = %d, body = %s", nonMultipart.Code, nonMultipart.Body.String())
	}

	if page := f.listAssetsForTest(StatusActive); len(page) != 0 {
		t.Fatalf("rejected uploads created active assets: %+v", page)
	}
	if page := f.listAssetsForTest(StatusDeleted); len(page) != 0 {
		t.Fatalf("rejected uploads created deleted assets: %+v", page)
	}
	if files := f.countFiles(); files != 0 {
		t.Fatalf("rejected uploads left %d files in media directory", files)
	}
	if audits := f.repo.AuditEntries(); len(audits) != 0 {
		t.Fatalf("rejected uploads wrote %d audit entries", len(audits))
	}
}

func (f *mediaFixture) listAssetsForTest(status Status) []MediaAsset {
	f.t.Helper()
	assets, err := f.repo.ListAssets(f.t.Context(), AssetListFilter{WorldID: testWorldID, Status: status})
	if err != nil {
		f.t.Fatalf("ListAssets() error = %v", err)
	}
	return assets
}

func TestUploadFormatsThumbnailsOrientationAndContent(t *testing.T) {
	f := newMediaFixture(t)

	// Transparent PNG: thumbnail stays PNG, tags normalize, name defaults to filename.
	transparent := encodeTestPNG(t, 40, 20, func(x, _ int) color.NRGBA {
		if x < 10 {
			return color.NRGBA{R: 255, A: 0}
		}
		return color.NRGBA{R: 30, G: 180, B: 40, A: 255}
	})
	pngAsset := f.uploadOK(testWorldID, "owner", testUUID(200), "Hero Image.PNG", transparent, nil, []string{"  Tag ", "tag", "Blue"})
	if pngAsset.Name != "Hero Image.PNG" || pngAsset.OriginalFilename != "Hero Image.PNG" {
		t.Fatalf("png name/filename = %q / %q", pngAsset.Name, pngAsset.OriginalFilename)
	}
	if strings.Join(pngAsset.Tags, ",") != "blue,tag" {
		t.Fatalf("normalized tags = %v", pngAsset.Tags)
	}
	if pngAsset.MimeType != "image/png" || pngAsset.Width != 40 || pngAsset.Height != 20 || pngAsset.ByteSize != int64(len(transparent)) {
		t.Fatalf("png asset metadata = %+v", pngAsset)
	}
	if pngAsset.Kind != KindImage || pngAsset.Status != StatusActive || pngAsset.Version != 1 || pngAsset.UsageCount != 0 {
		t.Fatalf("png lifecycle metadata = %+v", pngAsset)
	}
	if pngAsset.CreatedBy != testOwnerID || pngAsset.UpdatedBy != testOwnerID || pngAsset.DeletedAt != nil {
		t.Fatalf("png audit metadata = %+v", pngAsset)
	}
	thumbRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, pngAsset.ID)+"/content?variant=thumbnail", "viewer", "", nil)
	if thumbRec.Code != http.StatusOK {
		t.Fatalf("png thumbnail status = %d, body = %s", thumbRec.Code, thumbRec.Body.String())
	}
	if got := thumbRec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("transparent png thumbnail content type = %q, want image/png", got)
	}
	thumbETag := thumbRec.Header().Get("ETag")
	if thumbETag != `"`+sha256Hex(thumbRec.Body.Bytes())+`"` || thumbETag == `"`+pngAsset.Sha256+`"` {
		t.Fatalf("thumbnail ETag = %q", thumbETag)
	}
	thumbConfig, format, err := decodeConfigAndFormat(thumbRec.Body.Bytes())
	if err != nil || format != "png" || thumbConfig.Width != 40 || thumbConfig.Height != 20 {
		t.Fatalf("png thumbnail decoded = %+v format=%q err=%v", thumbConfig, format, err)
	}

	// Original content and conditional requests.
	originalRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, pngAsset.ID)+"/content", "owner", "", nil)
	if originalRec.Code != http.StatusOK || !bytes.Equal(originalRec.Body.Bytes(), transparent) {
		t.Fatalf("original content mismatch status=%d", originalRec.Code)
	}
	etag := originalRec.Header().Get("ETag")
	notModified := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, pngAsset.ID)+"/content", "owner", "", map[string]string{"If-None-Match": etag})
	if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 {
		t.Fatalf("If-None-Match status = %d bodyLen=%d", notModified.Code, notModified.Body.Len())
	}
	if got := notModified.Header().Get("ETag"); got != etag {
		t.Fatalf("304 ETag = %q, want %q", got, etag)
	}
	if got := notModified.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Fatalf("304 Cache-Control = %q", got)
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, pngAsset.ID)+"/content", "owner", "", map[string]string{"If-None-Match": `"stale"`}); rec.Code != http.StatusOK {
		t.Fatalf("stale If-None-Match status = %d, want 200", rec.Code)
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, pngAsset.ID)+"/content?variant=bogus", "owner", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid variant status = %d, want 400", rec.Code)
	}

	// Opaque JPEG is downscaled to a JPEG thumbnail with longest edge 512.
	wideJPEG := encodeTestJPEG(t, 800, 400, solidColor(color.NRGBA{R: 220, G: 120, B: 20, A: 255}))
	jpegAsset := f.uploadOK(testWorldID, "owner", testUUID(201), "wide.jpg", wideJPEG, nil, nil)
	if jpegAsset.MimeType != "image/jpeg" || jpegAsset.Width != 800 || jpegAsset.Height != 400 {
		t.Fatalf("jpeg metadata = %+v", jpegAsset)
	}
	jpegThumb := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, jpegAsset.ID)+"/content?variant=thumbnail", "owner", "", nil)
	if got := jpegThumb.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("jpeg thumbnail content type = %q", got)
	}
	jpegThumbConfig, _, err := decodeConfigAndFormat(jpegThumb.Body.Bytes())
	if err != nil || jpegThumbConfig.Width != 512 || jpegThumbConfig.Height != 256 {
		t.Fatalf("jpeg thumbnail dims = %dx%d err=%v", jpegThumbConfig.Width, jpegThumbConfig.Height, err)
	}

	// GIF uses the first frame and is not upscaled.
	gifData := encodeTestGIF(t, 30, 15)
	gifAsset := f.uploadOK(testWorldID, "owner", testUUID(202), "anim.gif", gifData, nil, nil)
	if gifAsset.MimeType != "image/gif" || gifAsset.Width != 30 || gifAsset.Height != 15 {
		t.Fatalf("gif metadata = %+v", gifAsset)
	}
	gifThumb := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, gifAsset.ID)+"/content?variant=thumbnail", "owner", "", nil)
	if got := gifThumb.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("gif thumbnail content type = %q, want image/jpeg", got)
	}
	gifThumbConfig, _, err := decodeConfigAndFormat(gifThumb.Body.Bytes())
	if err != nil || gifThumbConfig.Width != 30 || gifThumbConfig.Height != 15 {
		t.Fatalf("gif thumbnail dims = %dx%d err=%v", gifThumbConfig.Width, gifThumbConfig.Height, err)
	}

	// WebP is detected and decoded from bytes.
	webpData, err := base64.StdEncoding.DecodeString(testWebPBase64)
	if err != nil {
		t.Fatalf("decode webp fixture: %v", err)
	}
	webpAsset := f.uploadOK(testWorldID, "owner", testUUID(203), "picture.webp", webpData, nil, nil)
	if webpAsset.MimeType != "image/webp" || webpAsset.Width < 1 || webpAsset.Height < 1 {
		t.Fatalf("webp metadata = %+v", webpAsset)
	}
	webpContent := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, webpAsset.ID)+"/content", "owner", "", nil)
	if webpContent.Code != http.StatusOK || !bytes.Equal(webpContent.Body.Bytes(), webpData) {
		t.Fatalf("webp content mismatch status=%d", webpContent.Code)
	}
	if got := webpContent.Header().Get("Content-Type"); got != "image/webp" {
		t.Fatalf("webp content type = %q", got)
	}

	// EXIF orientation swaps dimensions and rotates the thumbnail.
	orientedBase := encodeTestJPEG(t, 200, 100, func(x, _ int) color.NRGBA {
		if x < 100 {
			return color.NRGBA{R: 230, G: 20, B: 20, A: 255}
		}
		return color.NRGBA{R: 20, G: 20, B: 230, A: 255}
	})
	orientedData := withJPEGOrientation(t, orientedBase, 6)
	orientedAsset := f.uploadOK(testWorldID, "owner", testUUID(204), "rotated.jpg", orientedData, nil, nil)
	if orientedAsset.Width != 100 || orientedAsset.Height != 200 {
		t.Fatalf("oriented dims = %dx%d, want 100x200", orientedAsset.Width, orientedAsset.Height)
	}
	orientedThumb := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, orientedAsset.ID)+"/content?variant=thumbnail", "owner", "", nil)
	if orientedThumb.Code != http.StatusOK {
		t.Fatalf("oriented thumbnail status = %d, body = %s", orientedThumb.Code, orientedThumb.Body.String())
	}
	orientedConfig, _, err := decodeConfigAndFormat(orientedThumb.Body.Bytes())
	if err != nil || orientedConfig.Width != 100 || orientedConfig.Height != 200 {
		t.Fatalf("oriented thumbnail dims = %dx%d err=%v", orientedConfig.Width, orientedConfig.Height, err)
	}
	decodedThumb, err := jpeg.Decode(bytes.NewReader(orientedThumb.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode oriented thumbnail: %v", err)
	}
	top := color.NRGBAModel.Convert(decodedThumb.At(50, 20)).(color.NRGBA)
	bottom := color.NRGBAModel.Convert(decodedThumb.At(50, 180)).(color.NRGBA)
	if top.R < 180 || top.B > 80 {
		t.Fatalf("oriented thumbnail top pixel = %+v, want red", top)
	}
	if bottom.B < 180 || bottom.R > 80 {
		t.Fatalf("oriented thumbnail bottom pixel = %+v, want blue", bottom)
	}
	orientedOriginal := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, orientedAsset.ID)+"/content", "owner", "", nil)
	if !bytes.Equal(orientedOriginal.Body.Bytes(), orientedData) {
		t.Fatalf("original bytes were not preserved for oriented JPEG")
	}
}

func TestUploadIdempotencyReplayAndConflict(t *testing.T) {
	f := newMediaFixture(t)
	firstBytes := encodeTestPNG(t, 24, 12, solidColor(color.NRGBA{R: 15, G: 90, B: 190, A: 255}))
	secondBytes := encodeTestPNG(t, 12, 12, solidColor(color.NRGBA{G: 200, B: 20, A: 255}))
	key := testUUID(300)

	rec := f.uploadImage(testWorldID, "owner", key, "first.png", firstBytes, nil, []string{"version1"}, map[string]string{"X-Request-ID": "req-upload-1"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("first upload status = %d, body = %s", rec.Code, rec.Body.String())
	}
	first := decodeAssetResponse(t, rec)
	if got := rec.Header().Get("ETag"); got != `"1"` {
		t.Fatalf("upload ETag = %q", got)
	}
	if got := rec.Header().Get("Location"); got != mediaItemPath(testWorldID, first.ID) {
		t.Fatalf("upload Location = %q", got)
	}

	replayRec := f.uploadImage(testWorldID, "owner", key, "renamed-file.png", firstBytes, nil, []string{"different"}, nil)
	if replayRec.Code != http.StatusCreated {
		t.Fatalf("replay status = %d, body = %s", replayRec.Code, replayRec.Body.String())
	}
	replay := decodeAssetResponse(t, replayRec)
	if replay.ID != first.ID || replay.Name != first.Name || len(replay.Tags) != 1 || replay.Tags[0] != "version1" {
		t.Fatalf("replay asset = %+v, want original %+v", replay, first)
	}
	if got := replayRec.Header().Get("Location"); got != mediaItemPath(testWorldID, first.ID) {
		t.Fatalf("replay Location = %q", got)
	}
	if assets := f.listAssetsForTest(StatusActive); len(assets) != 1 {
		t.Fatalf("retry created %d active assets, want 1", len(assets))
	}
	if files := f.countFiles(); files != 2 {
		t.Fatalf("retry left %d files, want 2", files)
	}
	if audits := f.repo.AuditEntries(); len(audits) != 1 || audits[0].Action != EventMediaUploaded || audits[0].CorrelationID != "req-upload-1" {
		t.Fatalf("upload audits = %+v", audits)
	}

	// Same key with different bytes conflicts and leaves no new files.
	conflictRec := f.uploadImage(testWorldID, "owner", key, "second.png", secondBytes, nil, nil, nil)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("different bytes status = %d, body = %s", conflictRec.Code, conflictRec.Body.String())
	}
	if errResp := decodeErrorResponse(t, conflictRec); errResp.Code != "idempotency_key_reused" {
		t.Fatalf("different bytes error code = %q", errResp.Code)
	}
	invalidConflict := f.uploadImage(testWorldID, "owner", key, "second.png", []byte("invalid"), nil, nil, nil)
	if invalidConflict.Code != http.StatusConflict {
		t.Fatalf("different invalid bytes status = %d, body = %s", invalidConflict.Code, invalidConflict.Body.String())
	}
	if files := f.countFiles(); files != 2 {
		t.Fatalf("conflicting uploads left %d files, want 2", files)
	}

	// A different actor may use the same key independently.
	adminRec := f.uploadImage(testWorldID, "admin", key, "admin.png", secondBytes, nil, nil, nil)
	if adminRec.Code != http.StatusCreated {
		t.Fatalf("admin same key status = %d, body = %s", adminRec.Code, adminRec.Body.String())
	}
	adminAsset := decodeAssetResponse(t, adminRec)
	if adminAsset.ID == first.ID {
		t.Fatalf("different actor reused asset %q", adminAsset.ID)
	}
	if assets := f.listAssetsForTest(StatusActive); len(assets) != 2 {
		t.Fatalf("active assets after admin upload = %d, want 2", len(assets))
	}

	// Replay returns the original asset in its current state.
	patchRec := f.doJSON(http.MethodPatch, mediaItemPath(testWorldID, first.ID), "owner", `{"name":"Renamed"}`, map[string]string{"If-Match": `"1"`})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch status = %d, body = %s", patchRec.Code, patchRec.Body.String())
	}
	currentRec := f.uploadImage(testWorldID, "owner", key, "first.png", firstBytes, nil, nil, nil)
	if currentRec.Code != http.StatusCreated {
		t.Fatalf("replay after patch status = %d, body = %s", currentRec.Code, currentRec.Body.String())
	}
	current := decodeAssetResponse(t, currentRec)
	if current.ID != first.ID || current.Name != "Renamed" || current.Version != 2 {
		t.Fatalf("replay after patch asset = %+v", current)
	}
	if got := currentRec.Header().Get("ETag"); got != `"2"` {
		t.Fatalf("replay after patch ETag = %q", got)
	}
	if audits := f.repo.AuditEntries(); len(audits) != 3 {
		t.Fatalf("audit count after upload/replay/patch/admin = %d, want 3", len(audits))
	}
}

func TestListSearchTagsUsageAndPagination(t *testing.T) {
	f := newMediaFixture(t)
	pngData := encodeTestPNG(t, 8, 8, solidColor(color.NRGBA{R: 120, G: 120, B: 120, A: 255}))
	a1 := f.uploadOK(testWorldID, "owner", testUUID(400), "alpha.png", pngData, nil, []string{"blue", "sky"})
	a2 := f.uploadOK(testWorldID, "owner", testUUID(401), "beta.png", pngData, nil, []string{"blue"})
	a3 := f.uploadOK(testWorldID, "owner", testUUID(402), "gamma.png", pngData, nil, []string{"sun"})

	pageOneRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?limit=2", "viewer", "", nil)
	if pageOneRec.Code != http.StatusOK {
		t.Fatalf("page one status = %d", pageOneRec.Code)
	}
	pageOne := decodePageResponse(t, pageOneRec)
	if len(pageOne.Items) != 2 || pageOne.Items[0].ID != a3.ID || pageOne.Items[1].ID != a2.ID {
		t.Fatalf("page one items = %+v, want [%s %s]", pageOne.Items, a3.ID, a2.ID)
	}
	if pageOne.NextCursor == nil {
		t.Fatalf("page one nextCursor = nil, want cursor")
	}
	pageTwoRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?limit=2&cursor="+url.QueryEscape(*pageOne.NextCursor), "viewer", "", nil)
	pageTwo := decodePageResponse(t, pageTwoRec)
	if len(pageTwo.Items) != 1 || pageTwo.Items[0].ID != a1.ID || pageTwo.NextCursor != nil {
		t.Fatalf("page two = %+v next=%v", pageTwo.Items, pageTwo.NextCursor)
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?cursor=bad", "viewer", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad cursor status = %d", rec.Code)
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?limit=0", "viewer", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad limit status = %d", rec.Code)
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?usage=maybe", "viewer", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad usage filter status = %d", rec.Code)
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?status=archived", "viewer", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status filter status = %d", rec.Code)
	}

	queryRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?query=ALP", "viewer", "", nil)
	if page := decodePageResponse(t, queryRec); len(page.Items) != 1 || page.Items[0].ID != a1.ID {
		t.Fatalf("query items = %+v", page.Items)
	}
	tagRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?tag=BLUE", "viewer", "", nil)
	if page := decodePageResponse(t, tagRec); len(page.Items) != 2 || page.Items[0].ID != a2.ID || page.Items[1].ID != a1.ID {
		t.Fatalf("tag filter items = %+v", page.Items)
	}
	bothTagsRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?tag=blue&tag=sky", "viewer", "", nil)
	if page := decodePageResponse(t, bothTagsRec); len(page.Items) != 1 || page.Items[0].ID != a1.ID {
		t.Fatalf("multi tag filter items = %+v", page.Items)
	}
	if rec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?tag=", "viewer", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty tag filter status = %d", rec.Code)
	}

	tagsRec := f.doJSON(http.MethodGet, "/api/v1/worlds/"+testWorldID+"/media-tags", "viewer", "", nil)
	tags := decodeTagListResponse(t, tagsRec)
	wantTags := []TagCount{{Tag: "blue", Count: 2}, {Tag: "sky", Count: 1}, {Tag: "sun", Count: 1}}
	if len(tags.Items) != len(wantTags) {
		t.Fatalf("tags = %+v", tags.Items)
	}
	for i := range wantTags {
		if tags.Items[i] != wantTags[i] {
			t.Fatalf("tags[%d] = %+v, want %+v", i, tags.Items[i], wantTags[i])
		}
	}

	// Usage filters reflect visible usages.
	usedRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?usage=used", "viewer", "", nil)
	if page := decodePageResponse(t, usedRec); len(page.Items) != 0 {
		t.Fatalf("used filter before cards = %+v", page.Items)
	}
	unusedRec := f.doJSON(http.MethodGet, baseWorldMediaPath+"?usage=unused", "viewer", "", nil)
	if page := decodePageResponse(t, unusedRec); len(page.Items) != 3 {
		t.Fatalf("unused filter before cards = %d items", len(page.Items))
	}

	// Seed a card with a cover referencing a1.
	f.cardsRepo.SeedCard(cardWithMedia("70000000-0000-4000-8000-000000000101", testWorldID, "A1 Card", &a1.ID, nil, "active"))
	usedRec = f.doJSON(http.MethodGet, baseWorldMediaPath+"?usage=used", "viewer", "", nil)
	if page := decodePageResponse(t, usedRec); len(page.Items) != 1 || page.Items[0].ID != a1.ID || page.Items[0].UsageCount != 1 {
		t.Fatalf("used filter after card = %+v", page.Items)
	}
	unusedRec = f.doJSON(http.MethodGet, baseWorldMediaPath+"?usage=unused", "viewer", "", nil)
	if page := decodePageResponse(t, unusedRec); len(page.Items) != 2 {
		t.Fatalf("unused filter after card = %+v", page.Items)
	}
	a1Rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, a1.ID), "viewer", "", nil)
	if got := decodeAssetResponse(t, a1Rec); got.UsageCount != 1 {
		t.Fatalf("a1 usageCount = %d, want 1", got.UsageCount)
	}

	// Removed assets disappear from default listings and tag counts, and are
	// available through the deleted view to managers.
	delRec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, a2.ID), "owner", "", map[string]string{"If-Match": `"1"`})
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete a2 status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	activePage := decodePageResponse(t, f.doJSON(http.MethodGet, baseWorldMediaPath, "viewer", "", nil))
	if len(activePage.Items) != 2 {
		t.Fatalf("active list after delete = %d items, want 2", len(activePage.Items))
	}
	for _, item := range activePage.Items {
		if item.ID == a2.ID {
			t.Fatalf("deleted asset appears in active list")
		}
	}
	deletedPage := decodePageResponse(t, f.doJSON(http.MethodGet, baseWorldMediaPath+"?status=deleted", "owner", "", nil))
	if len(deletedPage.Items) != 1 || deletedPage.Items[0].ID != a2.ID || deletedPage.Items[0].Status != StatusDeleted {
		t.Fatalf("deleted list = %+v", deletedPage.Items)
	}
	tagsAfterDelete := decodeTagListResponse(t, f.doJSON(http.MethodGet, "/api/v1/worlds/"+testWorldID+"/media-tags", "viewer", "", nil))
	for _, tag := range tagsAfterDelete.Items {
		if tag.Tag == "blue" && tag.Count != 1 {
			t.Fatalf("blue tag count after delete = %d, want 1", tag.Count)
		}
	}
	restoreRec := f.doJSON(http.MethodPost, mediaItemPath(testWorldID, a2.ID)+"/restore", "owner", "", map[string]string{"If-Match": `"2"`})
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("restore a2 status = %d, body = %s", restoreRec.Code, restoreRec.Body.String())
	}
	activeAfterRestore := decodePageResponse(t, f.doJSON(http.MethodGet, baseWorldMediaPath, "viewer", "", nil))
	if len(activeAfterRestore.Items) != 3 {
		t.Fatalf("active list after restore = %d items, want 3", len(activeAfterRestore.Items))
	}
	deletedAfterRestore := decodePageResponse(t, f.doJSON(http.MethodGet, baseWorldMediaPath+"?status=deleted", "owner", "", nil))
	if len(deletedAfterRestore.Items) != 0 {
		t.Fatalf("deleted list after restore = %+v", deletedAfterRestore.Items)
	}
}

func TestUpdateDeleteRestoreConcurrencyAndAudit(t *testing.T) {
	f := newMediaFixture(t)
	pngData := encodeTestPNG(t, 12, 12, solidColor(color.NRGBA{R: 40, G: 130, B: 90, A: 255}))
	rec := f.uploadImage(testWorldID, "owner", testUUID(500), "edit.png", pngData, nil, []string{"a", "b"}, map[string]string{"X-Request-ID": "req-upload-500"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, body = %s", rec.Code, rec.Body.String())
	}
	asset := decodeAssetResponse(t, rec)
	path := mediaItemPath(testWorldID, asset.ID)

	// Missing, malformed, and stale If-Match.
	if rec := f.doJSON(http.MethodPatch, path, "owner", `{"name":"x"}`, nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := f.doJSON(http.MethodPatch, path, "owner", `{"name":"x"}`, map[string]string{"If-Match": "not-a-version"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed If-Match status = %d, body = %s", rec.Code, rec.Body.String())
	}
	staleRec := f.doJSON(http.MethodPatch, path, "owner", `{"name":"x"}`, map[string]string{"If-Match": `"9"`})
	if staleRec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match status = %d, body = %s", staleRec.Code, staleRec.Body.String())
	}
	if got := staleRec.Header().Get("ETag"); got != `"1"` {
		t.Fatalf("stale If-Match ETag = %q, want \"1\"", got)
	}
	if errResp := decodeErrorResponse(t, staleRec); errResp.Code != "precondition_failed" {
		t.Fatalf("stale error code = %q", errResp.Code)
	}

	// Validation of patch payloads.
	if rec := f.doJSON(http.MethodPatch, path, "owner", `{}`, map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty patch status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := f.doJSON(http.MethodPatch, path, "owner", `{"kind":"image"}`, map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := f.doJSON(http.MethodPatch, path, "owner", `{"name":null}`, map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("null name status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Valid update modifies only changed fields and increments the version.
	updateRec := f.doJSON(http.MethodPatch, path, "owner", `{"name":"  Renamed  ","tags":[" Zeta ","alpha","ALPHA"]}`, map[string]string{
		"If-Match": `"1"`, "X-Request-ID": "req-update-1",
	})
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update status = %d, body = %s", updateRec.Code, updateRec.Body.String())
	}
	updated := decodeAssetResponse(t, updateRec)
	if updated.Name != "Renamed" || strings.Join(updated.Tags, ",") != "alpha,zeta" || updated.Version != 2 {
		t.Fatalf("updated asset = %+v", updated)
	}
	if got := updateRec.Header().Get("ETag"); got != `"2"` {
		t.Fatalf("update ETag = %q", got)
	}
	if got := updateRec.Header().Get("X-Rossete-Can-Manage-Media"); got != "true" {
		t.Fatalf("update capability header = %q", got)
	}
	audits := f.repo.AuditEntries()
	if len(audits) != 2 || audits[1].Action != EventMediaUpdated || audits[1].CorrelationID != "req-update-1" ||
		strings.Join(audits[1].ChangedFields, ",") != "name,tags" {
		t.Fatalf("audit after update = %+v", audits)
	}

	// No-op update does not bump the version or write an audit entry.
	noopRec := f.doJSON(http.MethodPatch, path, "owner", `{"name":"Renamed"}`, map[string]string{"If-Match": `"2"`})
	if noopRec.Code != http.StatusOK {
		t.Fatalf("noop status = %d, body = %s", noopRec.Code, noopRec.Body.String())
	}
	if got := decodeAssetResponse(t, noopRec); got.Version != 2 {
		t.Fatalf("noop version = %d, want 2", got.Version)
	}
	if len(f.repo.AuditEntries()) != 2 {
		t.Fatalf("noop wrote an audit entry")
	}

	tagsOnlyRec := f.doJSON(http.MethodPatch, path, "owner", `{"tags":[]}`, map[string]string{"If-Match": `"2"`})
	if tagsOnlyRec.Code != http.StatusOK {
		t.Fatalf("tags-only status = %d, body = %s", tagsOnlyRec.Code, tagsOnlyRec.Body.String())
	}
	if got := decodeAssetResponse(t, tagsOnlyRec); got.Version != 3 || got.Tags == nil || len(got.Tags) != 0 {
		t.Fatalf("tags-only asset = %+v", got)
	}

	// Delete requires If-Match, is idempotent, and blocks edits while removed.
	if rec := f.doJSON(http.MethodDelete, path, "owner", "", nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("delete missing If-Match status = %d", rec.Code)
	}
	if rec := f.doJSON(http.MethodDelete, path, "owner", "", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("delete stale If-Match status = %d", rec.Code)
	}
	if rec := f.doJSON(http.MethodDelete, path+"?confirmInUse=maybe", "owner", "", map[string]string{"If-Match": `"3"`}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid confirmInUse status = %d", rec.Code)
	}
	deleteRec := f.doJSON(http.MethodDelete, path, "owner", "", map[string]string{"If-Match": `"3"`})
	if deleteRec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body = %s", deleteRec.Code, deleteRec.Body.String())
	}
	if got := deleteRec.Header().Get("X-Rossete-Can-Manage-Media"); got != "true" {
		t.Fatalf("delete capability header = %q", got)
	}
	repeatRec := f.doJSON(http.MethodDelete, path, "owner", "", map[string]string{"If-Match": `"3"`})
	if repeatRec.Code != http.StatusNoContent {
		t.Fatalf("repeat delete status = %d, body = %s", repeatRec.Code, repeatRec.Body.String())
	}
	if audits := f.repo.AuditEntries(); len(audits) != 4 || audits[3].Action != EventMediaDeleted || audits[3].ChangedFields[0] != "status" {
		t.Fatalf("audit after delete = %+v", audits)
	}
	editDeleted := f.doJSON(http.MethodPatch, path, "owner", `{"name":"x"}`, map[string]string{"If-Match": `"4"`})
	if editDeleted.Code != http.StatusConflict {
		t.Fatalf("edit deleted status = %d, body = %s", editDeleted.Code, editDeleted.Body.String())
	}
	if errResp := decodeErrorResponse(t, editDeleted); errResp.Code != "media_deleted" {
		t.Fatalf("edit deleted code = %q", errResp.Code)
	}

	// Restore requires If-Match and returns the active asset.
	if rec := f.doJSON(http.MethodPost, path+"/restore", "owner", "", nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("restore missing If-Match status = %d", rec.Code)
	}
	if rec := f.doJSON(http.MethodPost, path+"/restore", "owner", "", map[string]string{"If-Match": `"3"`}); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("restore stale If-Match status = %d", rec.Code)
	}
	restoreRec := f.doJSON(http.MethodPost, path+"/restore", "owner", "", map[string]string{"If-Match": `"4"`})
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("restore status = %d, body = %s", restoreRec.Code, restoreRec.Body.String())
	}
	restored := decodeAssetResponse(t, restoreRec)
	if restored.Status != StatusActive || restored.DeletedAt != nil || restored.Version != 5 {
		t.Fatalf("restored asset = %+v", restored)
	}
	if got := restoreRec.Header().Get("ETag"); got != `"5"` {
		t.Fatalf("restore ETag = %q", got)
	}
	if rec := f.doJSON(http.MethodPost, path+"/restore", "owner", "", map[string]string{"If-Match": `"5"`}); rec.Code != http.StatusConflict {
		t.Fatalf("restore active status = %d, body = %s", rec.Code, rec.Body.String())
	}
	audits = f.repo.AuditEntries()
	wantActions := []string{EventMediaUploaded, EventMediaUpdated, EventMediaUpdated, EventMediaDeleted, EventMediaRestored}
	if len(audits) != len(wantActions) {
		t.Fatalf("audit count = %d, want %d: %+v", len(audits), len(wantActions), audits)
	}
	for i, action := range wantActions {
		if audits[i].Action != action {
			t.Fatalf("audit[%d].Action = %q, want %q", i, audits[i].Action, action)
		}
		if audits[i].ActorID != testOwnerID || audits[i].WorldID != testWorldID ||
			audits[i].ResourceType != "media_asset" || audits[i].ResourceID != asset.ID {
			t.Fatalf("audit[%d] context = %+v", i, audits[i])
		}
	}

	// Response JSON exposes no internal storage fields.
	finalRec := f.doJSON(http.MethodGet, path, "owner", "", nil)
	var raw map[string]any
	if err := json.Unmarshal(finalRec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw asset: %v", err)
	}
	for _, forbidden := range []string{"sha256", "thumbnailSha256", "storageKey", "thumbnailKey", "thumbnailMimeType"} {
		if _, exists := raw[forbidden]; exists {
			t.Fatalf("response exposed internal field %q", forbidden)
		}
	}
}
