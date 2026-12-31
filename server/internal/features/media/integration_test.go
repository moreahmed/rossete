package media

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"net/http"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/cards"
)

func hasCardFieldError(svcErr *cards.ServiceError, field string) bool {
	if svcErr == nil {
		return false
	}
	for _, fieldErr := range svcErr.FieldErrors {
		if fieldErr.Field == field {
			return true
		}
	}
	return false
}

func TestUsagesDerivedFromCardsAndTemplates(t *testing.T) {
	f := newMediaFixture(t)
	pngData := encodeTestPNG(t, 16, 16, solidColor(colorWhite))
	media1 := f.uploadOK(testWorldID, "owner", testUUID(600), "used.png", pngData, nil, nil)
	media2 := f.uploadOK(testWorldID, "owner", testUUID(601), "hidden.png", pngData, nil, nil)
	unused := f.uploadOK(testWorldID, "owner", testUUID(602), "unused.png", pngData, nil, nil)

	const (
		cardID            = "71000000-0000-4000-8000-000000000001"
		hiddenCardID      = "71000000-0000-4000-8000-000000000002"
		deletedCardID     = "71000000-0000-4000-8000-000000000003"
		activeTemplateID  = "72000000-0000-4000-8000-000000000001"
		archiveTemplateID = "72000000-0000-4000-8000-000000000002"
		block1ID          = "73000000-0000-4000-8000-000000000001"
		block2ID          = "73000000-0000-4000-8000-000000000002"
		templateBlockID   = "73000000-0000-4000-8000-000000000003"
	)

	cover1 := media1.ID
	f.cardsRepo.SeedCard(cardWithMedia(cardID, testWorldID, "Card One", &cover1, []cards.ContentBlock{
		{ID: block1ID, Type: "media", Data: map[string]any{"mediaId": strings.ToUpper(media1.ID)}},
	}, "active"))

	hiddenCover := media2.ID
	hiddenParent := testHiddenDocID
	hiddenCard := cardWithMedia(hiddenCardID, testWorldID, "Hidden Card", &hiddenCover, []cards.ContentBlock{
		{ID: "73000000-0000-4000-8000-000000000004", Type: "media", Data: map[string]any{"mediaId": strings.ToUpper(media2.ID)}},
	}, "active")
	hiddenCard.ParentDocumentID = &hiddenParent
	f.cardsRepo.SeedCard(hiddenCard)

	f.cardsRepo.SeedCard(cardWithMedia(deletedCardID, testWorldID, "Deleted Card", &cover1, []cards.ContentBlock{
		{ID: block2ID, Type: "media", Data: map[string]any{"mediaId": media1.ID}},
	}, "deleted"))

	templateTimestamp := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	f.cardsRepo.SeedCardTemplate(cards.CardTemplate{
		ID: activeTemplateID, WorldID: testWorldID, Name: "Active Template",
		PropertyValues: map[string]any{},
		ContentBlocks: []cards.ContentBlock{{
			ID: templateBlockID, Type: "text",
			Data: map[string]any{"text": "hello", "nested": map[string]any{"MEDIAID": media1.ID}},
		}},
		Status: cards.CardTemplateStatusActive, CreatedAt: templateTimestamp, UpdatedAt: templateTimestamp, Version: 1,
	})
	f.cardsRepo.SeedCardTemplate(cards.CardTemplate{
		ID: archiveTemplateID, WorldID: testWorldID, Name: "Archived Template",
		PropertyValues: map[string]any{},
		ContentBlocks: []cards.ContentBlock{{
			ID: "73000000-0000-4000-8000-000000000005", Type: "media",
			Data: map[string]any{"mediaId": media1.ID},
		}},
		Status: cards.CardTemplateStatusArchived, CreatedAt: templateTimestamp, UpdatedAt: templateTimestamp, Version: 1,
	})

	usagesRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/usages", "viewer", "", nil)
	if usagesRec.Code != http.StatusOK {
		t.Fatalf("usages status = %d, body = %s", usagesRec.Code, usagesRec.Body.String())
	}
	usages := decodeUsagePageResponse(t, usagesRec)
	if len(usages.Items) != 3 {
		t.Fatalf("usages = %+v, want 3 entries", usages.Items)
	}
	if usages.Items[0].ResourceType != ResourceTypeCard || usages.Items[0].ResourceID != cardID ||
		usages.Items[0].Role != UsageRoleContentBlock || usages.Items[0].BlockID == nil || *usages.Items[0].BlockID != block1ID {
		t.Fatalf("usage[0] = %+v", usages.Items[0])
	}
	if usages.Items[1].ResourceType != ResourceTypeCard || usages.Items[1].ResourceID != cardID ||
		usages.Items[1].Role != UsageRoleCover || usages.Items[1].BlockID != nil || usages.Items[1].ResourceName != "Card One" {
		t.Fatalf("usage[1] = %+v", usages.Items[1])
	}
	if usages.Items[2].ResourceType != ResourceTypeCardTemplate || usages.Items[2].ResourceID != activeTemplateID ||
		usages.Items[2].Role != UsageRoleContentBlock || usages.Items[2].BlockID == nil || *usages.Items[2].BlockID != templateBlockID {
		t.Fatalf("usage[2] = %+v", usages.Items[2])
	}

	// Usage pagination is deterministic and cursor-based.
	firstPage := decodeUsagePageResponse(t, f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/usages?limit=2", "viewer", "", nil))
	if len(firstPage.Items) != 2 || firstPage.NextCursor == nil {
		t.Fatalf("first usage page = %+v", firstPage)
	}
	secondPageRec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/usages?limit=2&cursor="+*firstPage.NextCursor, "viewer", "", nil)
	if secondPageRec.Code != http.StatusOK {
		t.Fatalf("second usage page status = %d, body = %s", secondPageRec.Code, secondPageRec.Body.String())
	}
	secondPage := decodeUsagePageResponse(t, secondPageRec)
	if len(secondPage.Items) != 1 || secondPage.NextCursor != nil || secondPage.Items[0].ResourceType != ResourceTypeCardTemplate {
		t.Fatalf("second usage page = %+v", secondPage)
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/usages?cursor=bad", "viewer", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad usage cursor status = %d", rec.Code)
	}

	// Hidden usages are filtered from results and counts but still block removal.
	hiddenUsages := decodeUsagePageResponse(t, f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media2.ID)+"/usages", "viewer", "", nil))
	if len(hiddenUsages.Items) != 0 {
		t.Fatalf("hidden usages were returned: %+v", hiddenUsages.Items)
	}
	media2Get := decodeAssetResponse(t, f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media2.ID), "viewer", "", nil))
	if media2Get.UsageCount != 0 {
		t.Fatalf("hidden usage counted in UsageCount = %d", media2Get.UsageCount)
	}
	media1Get := decodeAssetResponse(t, f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID), "viewer", "", nil))
	if media1Get.UsageCount != 3 {
		t.Fatalf("media1 UsageCount = %d, want 3", media1Get.UsageCount)
	}
	unusedGet := decodeAssetResponse(t, f.doJSON(http.MethodGet, mediaItemPath(testWorldID, unused.ID), "viewer", "", nil))
	if unusedGet.UsageCount != 0 {
		t.Fatalf("unused UsageCount = %d", unusedGet.UsageCount)
	}

	// Removing a used asset requires confirmation and leaves Card references intact.
	inUseRec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, media1.ID), "owner", "", map[string]string{"If-Match": `"1"`})
	if inUseRec.Code != http.StatusConflict {
		t.Fatalf("delete in-use status = %d, body = %s", inUseRec.Code, inUseRec.Body.String())
	}
	if errResp := decodeErrorResponse(t, inUseRec); errResp.Code != "media_in_use" {
		t.Fatalf("delete in-use code = %q", errResp.Code)
	}
	if current, err := f.cardsRepo.GetCard(context.Background(), testWorldID, cardID); err != nil || current.CoverImage == nil || current.CoverImage.MediaID != media1.ID {
		t.Fatalf("card changed after rejected delete: %+v err=%v", current, err)
	}
	confirmRec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, media1.ID)+"?confirmInUse=true", "owner", "", map[string]string{"If-Match": `"1"`})
	if confirmRec.Code != http.StatusNoContent {
		t.Fatalf("delete confirmed status = %d, body = %s", confirmRec.Code, confirmRec.Body.String())
	}
	if current, err := f.cardsRepo.GetCard(context.Background(), testWorldID, cardID); err != nil ||
		current.CoverImage == nil || current.CoverImage.MediaID != media1.ID ||
		len(current.ContentBlocks) != 1 || current.ContentBlocks[0].Data["mediaId"] != strings.ToUpper(media1.ID) {
		t.Fatalf("card references changed after confirmed delete: %+v err=%v", current, err)
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/content", "viewer", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("viewer removed content status = %d, want 404", rec.Code)
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/content", "owner", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("manager removed content status = %d, want 200", rec.Code)
	}

	// Hidden usages block removal even when the caller cannot see them.
	hiddenInUse := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, media2.ID), "owner", "", map[string]string{"If-Match": `"1"`})
	if hiddenInUse.Code != http.StatusConflict {
		t.Fatalf("delete hidden in-use status = %d, body = %s", hiddenInUse.Code, hiddenInUse.Body.String())
	}
	if rec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, media2.ID)+"?confirmInUse=true", "owner", "", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete hidden confirmed status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Restoring brings the asset back for viewers and keeps usages intact.
	restoreRec := f.doJSON(http.MethodPost, mediaItemPath(testWorldID, media1.ID)+"/restore", "owner", "", map[string]string{"If-Match": `"2"`})
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("restore status = %d, body = %s", restoreRec.Code, restoreRec.Body.String())
	}
	if rec := f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/content", "viewer", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("viewer restored content status = %d, body = %s", rec.Code, rec.Body.String())
	}
	restoredUsages := decodeUsagePageResponse(t, f.doJSON(http.MethodGet, mediaItemPath(testWorldID, media1.ID)+"/usages", "viewer", "", nil))
	if len(restoredUsages.Items) != 3 {
		t.Fatalf("restored usages = %+v", restoredUsages.Items)
	}
}

var colorWhite = color.NRGBA{R: 250, G: 250, B: 250, A: 255}

func TestCardAndTemplateMediaResolverRules(t *testing.T) {
	f := newMediaFixture(t)
	owner := f.principals["owner"]
	ctx := context.Background()
	pngData := encodeTestPNG(t, 16, 16, solidColor(colorWhite))

	mediaA := f.uploadOK(testWorldID, "owner", testUUID(700), "a.png", pngData, nil, nil)
	mediaB := f.uploadOK(testWorldID, "owner", testUUID(701), "b.png", pngData, nil, nil)
	mediaC := f.uploadOK(testWorldID, "owner", testUUID(702), "c.png", pngData, nil, nil)
	mediaOther := f.uploadOK(testOtherWorldID, "otherOwner", testUUID(703), "other.png", pngData, nil, nil)

	if err := f.service.ResolveCardMedia(ctx, testWorldID, testOwnerID, mediaOther.ID); !errors.Is(err, cards.ErrMediaNotFound) {
		t.Fatalf("cross-world ResolveCardMedia error = %v, want ErrMediaNotFound", err)
	}

	// Creating a Card with a valid media cover succeeds.
	created, svcErr := f.cardSvc.CreateCard(ctx, owner, testWorldID, cards.CreateCardRequest{
		Name:       "Cover Card",
		CoverImage: &cards.CoverImage{MediaID: mediaA.ID, Rotation: 0},
	}, "")
	if svcErr != nil {
		t.Fatalf("CreateCard with active cover error = %+v", svcErr)
	}
	if created.CoverImage == nil || created.CoverImage.MediaID != mediaA.ID {
		t.Fatalf("created cover = %+v", created.CoverImage)
	}

	// Cross-World media and unknown media cannot be newly attached.
	_, svcErr = f.cardSvc.CreateCard(ctx, owner, testWorldID, cards.CreateCardRequest{
		Name:       "Cross World Cover",
		CoverImage: &cards.CoverImage{MediaID: mediaOther.ID, Rotation: 0},
	}, "")
	if svcErr == nil || svcErr.Status != http.StatusUnprocessableEntity || !hasCardFieldError(svcErr, "coverImage.mediaId") {
		t.Fatalf("cross-world cover error = %+v", svcErr)
	}
	_, svcErr = f.cardSvc.CreateCard(ctx, owner, testWorldID, cards.CreateCardRequest{
		Name: "Cross World Block",
		ContentBlocks: []cards.ContentBlock{{
			ID:   testUUID(704),
			Type: "text",
			Data: map[string]any{"text": "hi", "nested": map[string]any{"MediaId": mediaOther.ID}},
		}},
	}, "")
	if svcErr == nil || svcErr.Status != http.StatusUnprocessableEntity ||
		!hasCardFieldError(svcErr, "contentBlocks[0].data.nested.MediaId") {
		t.Fatalf("cross-world nested content block error = %+v", svcErr)
	}
	if _, svcErr := f.cardSvc.CreateCard(ctx, owner, testWorldID, cards.CreateCardRequest{
		Name: "Media Block",
		ContentBlocks: []cards.ContentBlock{{
			ID: testUUID(705), Type: "media", Data: map[string]any{"mediaId": mediaOther.ID},
		}},
	}, ""); svcErr == nil || !hasCardFieldError(svcErr, "contentBlocks[0].data.mediaId") {
		t.Fatalf("cross-world media block error = %+v", svcErr)
	}

	// Remove mediaA (used by the created Card) and mediaB (unused).
	if rec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, mediaA.ID)+"?confirmInUse=true", "owner", "", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete mediaA status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, mediaB.ID), "owner", "", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete mediaB status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// The unchanged removed cover can still be saved, including new crop/rotation.
	cropX, cropY, cropWidth, cropHeight := 0.1, 0.2, 0.5, 0.4
	updated, svcErr := f.cardSvc.UpdateCard(ctx, owner, testWorldID, created.ID, cards.UpdateCardRequest{
		CoverImageSet: true,
		CoverImage: &cards.CoverImage{
			MediaID:  mediaA.ID,
			Rotation: 90,
			Crop:     &cards.Crop{X: &cropX, Y: &cropY, Width: &cropWidth, Height: &cropHeight},
		},
	}, `"1"`)
	if svcErr != nil {
		t.Fatalf("UpdateCard with unchanged removed cover error = %+v", svcErr)
	}
	if updated.CoverImage == nil || updated.CoverImage.MediaID != mediaA.ID || updated.CoverImage.Rotation != 90 || updated.CoverImage.Crop == nil {
		t.Fatalf("updated cover = %+v", updated.CoverImage)
	}

	// Changing to another removed media, or creating a new Card with removed media, fails.
	if _, svcErr := f.cardSvc.UpdateCard(ctx, owner, testWorldID, created.ID, cards.UpdateCardRequest{
		CoverImageSet: true,
		CoverImage:    &cards.CoverImage{MediaID: mediaB.ID, Rotation: 0},
	}, `"2"`); svcErr == nil || svcErr.Status != http.StatusUnprocessableEntity || !hasCardFieldError(svcErr, "coverImage.mediaId") {
		t.Fatalf("UpdateCard with newly introduced removed cover error = %+v", svcErr)
	}
	if _, svcErr := f.cardSvc.CreateCard(ctx, owner, testWorldID, cards.CreateCardRequest{
		Name:       "Removed Cover",
		CoverImage: &cards.CoverImage{MediaID: mediaA.ID, Rotation: 0},
	}, ""); svcErr == nil || !hasCardFieldError(svcErr, "coverImage.mediaId") {
		t.Fatalf("CreateCard with removed cover error = %+v", svcErr)
	}
	if _, svcErr := f.cardSvc.CreateCard(ctx, owner, testWorldID, cards.CreateCardRequest{
		Name: "Removed Block",
		ContentBlocks: []cards.ContentBlock{{
			ID: testUUID(706), Type: "media", Data: map[string]any{"mediaId": mediaB.ID},
		}},
	}, ""); svcErr == nil || !hasCardFieldError(svcErr, "contentBlocks[0].data.mediaId") {
		t.Fatalf("CreateCard with removed block error = %+v", svcErr)
	}

	// Card templates use the same resolver.
	templateBlockID := testUUID(710)
	template, svcErr := f.cardSvc.CreateCardTemplate(ctx, owner, testWorldID, cards.CreateCardTemplateRequest{
		Name: "Media Template",
		ContentBlocks: []cards.ContentBlock{{
			ID: templateBlockID, Type: "media", Data: map[string]any{"mediaId": mediaC.ID},
		}},
	})
	if svcErr != nil {
		t.Fatalf("CreateCardTemplate status = %+v", svcErr)
	}
	if _, svcErr := f.cardSvc.CreateCardTemplate(ctx, owner, testWorldID, cards.CreateCardTemplateRequest{
		Name: "Cross World Template",
		ContentBlocks: []cards.ContentBlock{{
			ID: testUUID(711), Type: "media", Data: map[string]any{"mediaId": mediaOther.ID},
		}},
	}); svcErr == nil || !hasCardFieldError(svcErr, "contentBlocks[0].data.mediaId") {
		t.Fatalf("CreateCardTemplate with cross-world media error = %+v", svcErr)
	}

	applyResult, svcErr := f.cardSvc.ApplyCardTemplate(ctx, owner, testWorldID, template.ID)
	if svcErr != nil {
		t.Fatalf("ApplyCardTemplate active error = %+v", svcErr)
	}
	if len(applyResult.ContentBlocks) != 1 || applyResult.ContentBlocks[0].Data["mediaId"] != mediaC.ID {
		t.Fatalf("applied template blocks = %+v", applyResult.ContentBlocks)
	}

	// Remove mediaC (used by the template) and confirm document usage semantics.
	if rec := f.doJSON(http.MethodDelete, mediaItemPath(testWorldID, mediaC.ID)+"?confirmInUse=true", "owner", "", map[string]string{"If-Match": `"1"`}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete mediaC status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Updating a template while retaining the unchanged removed mediaId succeeds.
	updatedTemplate, svcErr := f.cardSvc.UpdateCardTemplate(ctx, owner, testWorldID, template.ID, cards.UpdateCardTemplateRequest{
		ContentBlocksSet: true,
		ContentBlocks: []cards.ContentBlock{{
			ID: templateBlockID, Type: "media", Data: map[string]any{"mediaId": mediaC.ID, "caption": "kept"},
		}},
	}, `"1"`)
	if svcErr != nil {
		t.Fatalf("UpdateCardTemplate unchanged removed media error = %+v", svcErr)
	}
	if updatedTemplate.Version != 2 || len(updatedTemplate.ContentBlocks) != 1 || updatedTemplate.ContentBlocks[0].Data["caption"] != "kept" {
		t.Fatalf("updated template = %+v", updatedTemplate)
	}

	// Newly introducing a removed mediaId in a template update fails.
	if _, svcErr := f.cardSvc.UpdateCardTemplate(ctx, owner, testWorldID, template.ID, cards.UpdateCardTemplateRequest{
		ContentBlocksSet: true,
		ContentBlocks: []cards.ContentBlock{{
			ID: templateBlockID, Type: "media", Data: map[string]any{"mediaId": mediaA.ID},
		}},
	}, `"2"`); svcErr == nil || svcErr.Status != http.StatusUnprocessableEntity || !hasCardFieldError(svcErr, "contentBlocks[0].data.mediaId") {
		t.Fatalf("UpdateCardTemplate newly introduced removed media error = %+v", svcErr)
	}

	// Applying a template that now references removed media is rejected.
	if _, svcErr := f.cardSvc.ApplyCardTemplate(ctx, owner, testWorldID, template.ID); svcErr == nil || svcErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("ApplyCardTemplate with removed media error = %+v", svcErr)
	}
}

func TestLocalBlobStoreRejectsUnsafeKeys(t *testing.T) {
	store, err := NewLocalBlobStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalBlobStore() error = %v", err)
	}
	ctx := context.Background()
	if err := store.Put(ctx, "../escape", bytes.NewReader([]byte("x"))); err == nil {
		t.Fatalf("Put with traversal key succeeded")
	}
	if _, err := store.Open(ctx, "/absolute"); err == nil {
		t.Fatalf("Open with absolute key succeeded")
	}
	if err := store.Put(ctx, "worlds/a/media/original", bytes.NewReader([]byte("data"))); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	reader, err := store.Open(ctx, "worlds/a/media/original")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	reader.Close()
	if err := store.Delete(ctx, "worlds/a/media/original"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := store.Open(ctx, "worlds/a/media/original"); !errors.Is(err, ErrBlobNotFound) {
		t.Fatalf("Open deleted blob error = %v, want ErrBlobNotFound", err)
	}
}
