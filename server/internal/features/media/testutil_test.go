package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
	"rossete/internal/platform/httpapi"
)

const (
	testOwnerID      = "11111111-1111-4111-8111-111111111111"
	testAdminID      = "22222222-2222-4222-8222-222222222222"
	testEditorID     = "33333333-3333-4333-8333-333333333333"
	testViewerID     = "44444444-4444-4444-8444-444444444444"
	testOutsiderID   = "55555555-5555-4555-8555-555555555555"
	testSuperID      = "66666666-6666-4666-8666-666666666666"
	testPlatformID   = "77777777-7777-4777-8777-777777777777"
	testOtherOwnerID = "88888888-8888-4888-8888-888888888888"

	testWorldID         = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	testOtherWorldID    = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	testDeletedWorldID  = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	testHiddenDocID     = "f0000000-0000-4000-8000-000000000001"
	testVisibleDocID    = "f0000000-0000-4000-8000-000000000002"
	baseWorldMediaPath  = "/api/v1/worlds/" + testWorldID + "/media"
	baseOtherMediaPath  = "/api/v1/worlds/" + testOtherWorldID + "/media"
	baseDeletedMediaURL = "/api/v1/worlds/" + testDeletedWorldID + "/media"
)

type testAuthenticator struct {
	principals map[string]accounts.Principal
}

func (a *testAuthenticator) Authenticate(_ context.Context, token string) (accounts.Principal, error) {
	principal, ok := a.principals[token]
	if !ok {
		return accounts.Principal{}, accounts.ErrUnauthenticated
	}
	return principal, nil
}

type fakeDocumentAccess struct {
	hidden map[string]bool
}

func (f *fakeDocumentAccess) CanReadDocument(_ context.Context, _ accounts.Principal, _, documentID string) (bool, error) {
	return !f.hidden[normalizeID(documentID)], nil
}

func (f *fakeDocumentAccess) CanWriteDocument(_ context.Context, _ accounts.Principal, _, documentID string) (bool, error) {
	return !f.hidden[normalizeID(documentID)], nil
}

type mediaFixture struct {
	t          *testing.T
	repo       *MemoryRepository
	worlds     *worlds.MemoryRepository
	blobs      *LocalBlobStore
	mediaDir   string
	service    *Service
	cardsRepo  *cards.MemoryRepository
	cardSvc    *cards.Service
	docs       *fakeDocumentAccess
	root       http.Handler
	tokens     map[string]string
	principals map[string]accounts.Principal
	clock      time.Time
	seq        int
}

func newMediaFixture(t *testing.T) *mediaFixture {
	t.Helper()
	repo := NewMemoryRepository()
	worldRepo := worlds.NewMemoryRepository()
	mediaDir := t.TempDir()
	blobs, err := NewLocalBlobStore(mediaDir)
	if err != nil {
		t.Fatalf("NewLocalBlobStore() error = %v", err)
	}
	f := &mediaFixture{
		t:        t,
		repo:     repo,
		worlds:   worldRepo,
		blobs:    blobs,
		mediaDir: mediaDir,
		clock:    time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
	}
	f.service = NewService(repo, worldRepo, blobs, 1<<20)
	f.service.now = func() time.Time {
		f.clock = f.clock.Add(time.Second)
		return f.clock
	}
	f.service.newID = func() string {
		f.seq++
		return fmt.Sprintf("70000000-0000-4000-8000-%012x", f.seq)
	}
	f.docs = &fakeDocumentAccess{hidden: map[string]bool{testHiddenDocID: true}}
	f.service.SetDocumentAccess(f.docs)
	f.cardsRepo = cards.NewMemoryRepository()
	f.cardSvc = cards.NewService(f.cardsRepo, worldRepo)
	f.cardSvc.SetDocumentAccess(f.docs)
	f.cardSvc.SetMediaResolver(f.service)
	f.service.AddUsageProvider(NewCardsUsageProvider(f.cardsRepo, f.docs))

	seedWorld := func(id, name string, ownerID string) {
		worldRepo.Seed(worlds.World{
			ID:             id,
			OwnerAccountID: ownerID,
			Name:           name,
			Theme:          worlds.DefaultTheme(),
			Status:         worlds.StatusActive,
			CreatedAt:      f.clock,
			UpdatedAt:      f.clock,
			Version:        1,
		})
		worldRepo.SeedMembership(worlds.Membership{
			WorldID: id, AccountID: ownerID, RoleID: worlds.RoleOwner, Status: worlds.MembershipActive,
		})
	}
	seedWorld(testWorldID, "Media World", testOwnerID)
	seedWorld(testOtherWorldID, "Other Media World", testOtherOwnerID)
	worldRepo.Seed(worlds.World{
		ID:             testDeletedWorldID,
		OwnerAccountID: testOwnerID,
		Name:           "Deleted Media World",
		Theme:          worlds.DefaultTheme(),
		Status:         worlds.StatusDeleted,
		CreatedAt:      f.clock,
		UpdatedAt:      f.clock,
		Version:        2,
	})
	worldRepo.SeedMembership(worlds.Membership{
		WorldID: testDeletedWorldID, AccountID: testOwnerID, RoleID: worlds.RoleOwner, Status: worlds.MembershipActive,
	})
	for id, role := range map[string]string{
		testAdminID:  worlds.RoleAdmin,
		testEditorID: worlds.RoleEditor,
		testViewerID: worlds.RoleViewer,
	} {
		worldRepo.SeedMembership(worlds.Membership{
			WorldID: testWorldID, AccountID: id, RoleID: role, Status: worlds.MembershipActive,
		})
	}

	f.principals = map[string]accounts.Principal{
		"owner":      {AccountID: testOwnerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		"admin":      {AccountID: testAdminID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		"editor":     {AccountID: testEditorID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		"viewer":     {AccountID: testViewerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		"outsider":   {AccountID: testOutsiderID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		"super":      {AccountID: testSuperID, PlatformRole: accounts.RoleSuperAdmin, Status: accounts.StatusActive},
		"platform":   {AccountID: testPlatformID, PlatformRole: accounts.RolePlatformAdmin, Status: accounts.StatusActive},
		"otherOwner": {AccountID: testOtherOwnerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
	}
	f.tokens = map[string]string{
		"owner":      "token-media-owner",
		"admin":      "token-media-admin",
		"editor":     "token-media-editor",
		"viewer":     "token-media-viewer",
		"outsider":   "token-media-outsider",
		"super":      "token-media-super",
		"platform":   "token-media-platform",
		"otherOwner": "token-media-other-owner",
	}

	auth := &testAuthenticator{}
	auth.principals = make(map[string]accounts.Principal, len(f.tokens))
	for role, token := range f.tokens {
		auth.principals[token] = f.principals[role]
	}
	handler := NewHandler(f.service, auth, log.New(io.Discard, "", 0))
	mux := http.NewServeMux()
	handler.Register(mux)
	f.root = httpapi.Correlation(mux)
	return f
}

func (f *mediaFixture) request(method, path, role string, body io.Reader, contentType string, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+f.tokens[role])
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	f.root.ServeHTTP(rec, req)
	return rec
}

func (f *mediaFixture) doJSON(method, path, role, body string, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	return f.request(method, path, role, reader, "application/json", headers)
}

func (f *mediaFixture) uploadImage(worldID, role, key, filename string, data []byte, name *string, tags []string, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		f.t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err := part.Write(data); err != nil {
		f.t.Fatalf("write file part: %v", err)
	}
	if name != nil {
		if err := writer.WriteField("name", *name); err != nil {
			f.t.Fatalf("write name: %v", err)
		}
	}
	for _, tag := range tags {
		if err := writer.WriteField("tags", tag); err != nil {
			f.t.Fatalf("write tag: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		f.t.Fatalf("close multipart writer: %v", err)
	}
	requestHeaders := make(map[string]string, len(headers)+1)
	for k, v := range headers {
		requestHeaders[k] = v
	}
	if key != "" {
		requestHeaders["Idempotency-Key"] = key
	}
	return f.request(http.MethodPost, "/api/v1/worlds/"+worldID+"/media", role, &body, writer.FormDataContentType(), requestHeaders)
}

func (f *mediaFixture) uploadOK(worldID, role, key, filename string, data []byte, name *string, tags []string) MediaAsset {
	f.t.Helper()
	rec := f.uploadImage(worldID, role, key, filename, data, name, tags, nil)
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("upload status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var asset MediaAsset
	if err := json.Unmarshal(rec.Body.Bytes(), &asset); err != nil {
		f.t.Fatalf("decode asset: %v", err)
	}
	return asset
}

func testUUID(n int) string {
	return fmt.Sprintf("50000000-0000-4000-8000-%012x", n)
}

func (f *mediaFixture) countFiles() int {
	f.t.Helper()
	count := 0
	err := filepath.WalkDir(f.mediaDir, func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		f.t.Fatalf("walk media dir: %v", err)
	}
	return count
}

func decodeAssetResponse(t *testing.T, rec *httptest.ResponseRecorder) MediaAsset {
	t.Helper()
	var asset MediaAsset
	if err := json.Unmarshal(rec.Body.Bytes(), &asset); err != nil {
		t.Fatalf("decode MediaAsset: %v (body %s)", err, rec.Body.String())
	}
	return asset
}

func decodePageResponse(t *testing.T, rec *httptest.ResponseRecorder) Page {
	t.Helper()
	var page Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode Page: %v (body %s)", err, rec.Body.String())
	}
	return page
}

func decodeUsagePageResponse(t *testing.T, rec *httptest.ResponseRecorder) UsagePage {
	t.Helper()
	var page UsagePage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode UsagePage: %v (body %s)", err, rec.Body.String())
	}
	return page
}

func decodeTagListResponse(t *testing.T, rec *httptest.ResponseRecorder) TagList {
	t.Helper()
	var tags TagList
	if err := json.Unmarshal(rec.Body.Bytes(), &tags); err != nil {
		t.Fatalf("decode TagList: %v (body %s)", err, rec.Body.String())
	}
	return tags
}

func decodeErrorResponse(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()
	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode ErrorResponse: %v (body %s)", err, rec.Body.String())
	}
	return response
}

func solidColor(c color.NRGBA) func(x, y int) color.NRGBA {
	return func(int, int) color.NRGBA { return c }
}

func encodeTestPNG(t *testing.T, width, height int, pixel func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, pixel(x, y))
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
	return buffer.Bytes()
}

func encodeTestJPEG(t *testing.T, width, height int, pixel func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, pixel(x, y))
		}
	}
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode JPEG: %v", err)
	}
	return buffer.Bytes()
}

func encodeTestGIF(t *testing.T, width, height int) []byte {
	t.Helper()
	palette := color.Palette{color.NRGBA{R: 255, A: 255}, color.NRGBA{B: 255, A: 255}}
	first := image.NewPaletted(image.Rect(0, 0, width, height), palette)
	second := image.NewPaletted(image.Rect(0, 0, width, height), palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var buffer bytes.Buffer
	if err := gif.EncodeAll(&buffer, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{0, 0}}); err != nil {
		t.Fatalf("encode GIF: %v", err)
	}
	return buffer.Bytes()
}

// withJPEGOrientation injects an EXIF APP1 segment declaring the orientation.
func withJPEGOrientation(t *testing.T, jpegData []byte, orientation uint16) []byte {
	t.Helper()
	if len(jpegData) < 2 || jpegData[0] != 0xFF || jpegData[1] != 0xD8 {
		t.Fatalf("not a JPEG")
	}
	tiff := make([]byte, 8+2+12+4)
	copy(tiff[0:2], "II")
	binary.LittleEndian.PutUint16(tiff[2:4], 42)
	binary.LittleEndian.PutUint32(tiff[4:8], 8)
	binary.LittleEndian.PutUint16(tiff[8:10], 1)
	binary.LittleEndian.PutUint16(tiff[10:12], 0x0112)
	binary.LittleEndian.PutUint16(tiff[12:14], 3)
	binary.LittleEndian.PutUint32(tiff[14:18], 1)
	binary.LittleEndian.PutUint16(tiff[18:20], orientation)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := make([]byte, 4+len(payload))
	segment[0] = 0xFF
	segment[1] = 0xE1
	binary.BigEndian.PutUint16(segment[2:4], uint16(2+len(payload)))
	copy(segment[4:], payload)
	result := make([]byte, 0, len(jpegData)+len(segment))
	result = append(result, jpegData[0:2]...)
	result = append(result, segment...)
	result = append(result, jpegData[2:]...)
	return result
}

// pngHeaderOnly returns a PNG containing only an IHDR chunk. DecodeConfig can
// read its dimensions without decoding pixel data, making it a compact
// decompression-bomb fixture.
func pngHeaderOnly(width, height uint32) []byte {
	var buffer bytes.Buffer
	buffer.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8
	ihdr[9] = 2
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], 13)
	buffer.Write(length[:])
	buffer.WriteString("IHDR")
	buffer.Write(ihdr)
	crc := crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...))
	binary.BigEndian.PutUint32(length[:], crc)
	buffer.Write(length[:])
	return buffer.Bytes()
}

const testWebPBase64 = "UklGRrIBAABXRUJQVlA4TKUBAAAvSsAYAA8w//M///MfeJAkbXvaSG7m8Q3GfYSBJekwQztm/IcZlgwnmWImn2BK7aFmBtnVir6q//8VOkFE/xm4baTIu8c48ArEo6+B3zFKYln3pqClSCKX0begFTAXFOLXHSyF8cCNcZEG4OywuA4KVVfJCiArU7GAgJI8+lJP/OKMT/fBAjevg1cYB7YVkFuWga2lyPi5I0HFy5YTpWIHg0RZpkniRVW9odHAKOwosWuOGdxIyn2OvaCDvhg/we6TwadPBPbqBV58MsLmMJ8yZnOWk8SRz4N+QoyPL+MnamzMvcE1rHNEr91F9GKZPVUcS9w7PhhH36suB9qPeYb/oLk6cuTiJ0wOK3m5h1cKjW6EVZCYMK7dxcKCBdgP9HkKr9gkAO2P8GKZGWVdIAatQa+1IDpt6qyorVwdy01xdW8Jkfk6xjEXmVQQ+HQdFr6OKhIN34dXWq0+0qr6EJSCeeVLH9+gvGTLyqM65PQ44ihzlTXxQKjKbAvshXgir7Lil9w4L2bvMycmjQcqXaMCO6BlY28i+FOLzbfI1vEqxAhotocAAA=="

func mediaItemPath(worldID, mediaID string) string {
	return "/api/v1/worlds/" + worldID + "/media/" + mediaID
}

func decodeConfigAndFormat(data []byte) (image.Config, string, error) {
	return image.DecodeConfig(bytes.NewReader(data))
}

func cardWithMedia(id, worldID, name string, coverMediaID *string, blocks []cards.ContentBlock, status string) cards.Card {
	timestamp := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	card := cards.Card{
		ID:            id,
		WorldID:       worldID,
		Name:          name,
		Aliases:       []string{},
		Properties:    map[string]any{},
		ContentBlocks: blocks,
		Status:        cards.CardStatus(status),
		CreatedBy:     testOwnerID,
		UpdatedBy:     testOwnerID,
		CreatedAt:     timestamp,
		UpdatedAt:     timestamp,
		Version:       1,
	}
	if coverMediaID != nil {
		card.CoverImage = &cards.CoverImage{MediaID: *coverMediaID}
	}
	return card
}
