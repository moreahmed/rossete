package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
	"rossete/internal/platform/httpx"
)

// WorldStore is the subset of World persistence needed for media authorization.
type WorldStore interface {
	Get(ctx context.Context, id string) (worlds.World, error)
	GetMembership(ctx context.Context, worldID, accountID string) (worlds.Membership, error)
}

// Service implements media gallery use cases and authorization rules.
type Service struct {
	repo           Repository
	worlds         WorldStore
	blobs          BlobStore
	maxUploadBytes int64
	providers      []UsageProvider
	documents      DocumentAccess
	now            func() time.Time
	newID          func() string
}

func NewService(repo Repository, worldStore WorldStore, blobs BlobStore, maxUploadBytes int64) *Service {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 20 * 1024 * 1024
	}
	return &Service{
		repo:           repo,
		worlds:         worldStore,
		blobs:          blobs,
		maxUploadBytes: maxUploadBytes,
		providers:      make([]UsageProvider, 0),
		now:            time.Now,
		newID:          newUUID,
	}
}

func (s *Service) MaxUploadBytes() int64 {
	return s.maxUploadBytes
}

func (s *Service) SetDocumentAccess(docs DocumentAccess) {
	s.documents = docs
}

func (s *Service) AddUsageProvider(provider UsageProvider) {
	if provider != nil {
		s.providers = append(s.providers, provider)
	}
}

type worldAuth struct {
	world     worlds.World
	canManage bool
}

func (s *Service) requireActor(actor accounts.Principal) *ServiceError {
	if actor.AccountID == "" {
		return unauthorized("Authentication required.")
	}
	if actor.Status != "" && actor.Status != accounts.StatusActive {
		return unauthorized("Authentication required or account is inactive.")
	}
	return nil
}

func (s *Service) authorizeWorld(ctx context.Context, actor accounts.Principal, worldID string) (worldAuth, *ServiceError) {
	if err := s.requireActor(actor); err != nil {
		return worldAuth{}, err
	}
	if !validateUUID(worldID) {
		return worldAuth{}, badRequest("invalid_world_id", "World ID must be a valid UUID.")
	}
	world, err := s.worlds.Get(ctx, normalizeID(worldID))
	if err != nil {
		if errors.Is(err, worlds.ErrWorldNotFound) {
			return worldAuth{}, notFound("world_not_found", "World was not found.")
		}
		return worldAuth{}, unavailable("World service is temporarily unavailable. Try again shortly.")
	}
	if world.Status != worlds.StatusActive {
		return worldAuth{}, notFound("world_not_found", "World was not found.")
	}
	actorID := normalizeID(actor.AccountID)
	membership, err := s.worlds.GetMembership(ctx, world.ID, actorID)
	hasMembership := false
	if err == nil {
		hasMembership = true
	} else if !errors.Is(err, worlds.ErrMembershipNotFound) {
		return worldAuth{}, unavailable("World service is temporarily unavailable. Try again shortly.")
	}
	activeMember := hasMembership && strings.EqualFold(strings.TrimSpace(membership.Status), worlds.MembershipActive)
	isSuper := actor.PlatformRole == accounts.RoleSuperAdmin
	role := strings.ToLower(strings.TrimSpace(membership.RoleID))
	isOwner := normalizeID(world.OwnerAccountID) == actorID || (activeMember && role == worlds.RoleOwner)
	if !isSuper && !isOwner && !activeMember {
		return worldAuth{}, notFound("world_not_found", "World was not found.")
	}
	canManage := isSuper || isOwner ||
		(activeMember && (role == worlds.RoleOwner || role == worlds.RoleAdmin || role == worlds.RoleEditor))
	return worldAuth{world: world, canManage: canManage}, nil
}

// Capabilities resolves World-scoped media capabilities for the UI.
func (s *Service) Capabilities(ctx context.Context, actor accounts.Principal, worldID string) (Capabilities, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return Capabilities{}, svcErr
	}
	return Capabilities{CanManage: auth.canManage}, nil
}

// AuthorizeUpload verifies upload authorization before the request body is read.
func (s *Service) AuthorizeUpload(ctx context.Context, actor accounts.Principal, worldID string) *ServiceError {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return svcErr
	}
	if !auth.canManage {
		return forbidden("You do not have permission to upload media in this World.")
	}
	return nil
}

// AuthorizeManage verifies media management permission before a handler reads
// or validates the request body or query parameters.
func (s *Service) AuthorizeManage(ctx context.Context, actor accounts.Principal, worldID string) *ServiceError {
	_, svcErr := s.requireManage(ctx, actor, worldID)
	return svcErr
}

func (s *Service) requireManage(ctx context.Context, actor accounts.Principal, worldID string) (worldAuth, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return worldAuth{}, svcErr
	}
	if !auth.canManage {
		return worldAuth{}, forbidden("You do not have permission to manage media in this World.")
	}
	return auth, nil
}

func (s *Service) loadAsset(ctx context.Context, worldID, mediaID string) (MediaAsset, *ServiceError) {
	mediaID = normalizeID(mediaID)
	if !validateUUID(mediaID) {
		return MediaAsset{}, badRequest("invalid_media_id", "Media ID must be a valid UUID.")
	}
	asset, err := s.repo.GetAsset(ctx, normalizeID(worldID), mediaID)
	if err != nil {
		if errors.Is(err, ErrMediaNotFound) {
			return MediaAsset{}, notFound("media_not_found", "Media asset was not found.")
		}
		return MediaAsset{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
	}
	return asset, nil
}

func (s *Service) requireReadableAsset(auth worldAuth, asset MediaAsset) *ServiceError {
	if asset.Status == StatusDeleted && !auth.canManage {
		return notFound("media_not_found", "Media asset was not found.")
	}
	return nil
}

func (s *Service) collectUsages(ctx context.Context, actor accounts.Principal, worldID string) ([]UsageRecord, *ServiceError) {
	result := make([]UsageRecord, 0)
	for _, provider := range s.providers {
		records, err := provider.ListUsages(ctx, actor, worldID)
		if err != nil {
			return nil, unavailable("Media usage lookup is temporarily unavailable. Try again shortly.")
		}
		for _, record := range records {
			record.MediaID = normalizeID(record.MediaID)
			record.Usage.ResourceID = normalizeID(record.Usage.ResourceID)
			if record.Usage.BlockID != nil {
				value := normalizeID(*record.Usage.BlockID)
				record.Usage.BlockID = &value
			}
			result = append(result, record)
		}
	}
	return result, nil
}

func visibleUsageCounts(records []UsageRecord) map[string]int {
	counts := make(map[string]int)
	for _, record := range records {
		if record.Visible {
			counts[record.MediaID]++
		}
	}
	return counts
}

func (s *Service) enrichUsage(ctx context.Context, actor accounts.Principal, worldID string, asset MediaAsset) (MediaAsset, *ServiceError) {
	records, svcErr := s.collectUsages(ctx, actor, worldID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	counts := visibleUsageCounts(records)
	asset.UsageCount = counts[asset.ID]
	return asset, nil
}

// List returns a deterministic cursor-paginated page of media assets.
func (s *Service) List(ctx context.Context, actor accounts.Principal, worldID string, req ListRequest) (Page, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return Page{}, svcErr
	}
	fieldErrors := make([]FieldError, 0)
	if utf8.RuneCountInString(req.Query) > maxQueryLength {
		fieldErrors = append(fieldErrors, FieldError{Field: "query", Message: "Query must be at most 200 characters."})
	}
	limit := req.Limit
	if limit == 0 {
		limit = pageDefaultLimit
	}
	if limit < 1 || limit > pageMaximumLimit {
		fieldErrors = append(fieldErrors, FieldError{Field: "limit", Message: "Limit must be between 1 and 100."})
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		status = string(StatusActive)
	}
	if status != string(StatusActive) && status != string(StatusDeleted) {
		fieldErrors = append(fieldErrors, FieldError{Field: "status", Message: "Status must be active or deleted."})
	}
	usageFilter := strings.ToLower(strings.TrimSpace(req.Usage))
	if usageFilter != "" && usageFilter != "used" && usageFilter != "unused" {
		fieldErrors = append(fieldErrors, FieldError{Field: "usage", Message: "Usage must be used or unused."})
	}
	tags, tagErrors := normalizeFilterTags(req.Tags)
	fieldErrors = append(fieldErrors, tagErrors...)
	if len(fieldErrors) > 0 {
		return Page{}, validationError(http.StatusBadRequest, fieldErrors)
	}
	if status == string(StatusDeleted) && !auth.canManage {
		return Page{}, forbidden("You do not have permission to view removed media assets.")
	}

	var cursorNanos int64
	var cursorID string
	hasCursor := false
	if req.Cursor != "" {
		nanos, id, err := decodeAssetCursor(req.Cursor)
		if err != nil {
			return Page{}, badRequest("invalid_cursor", "Cursor is invalid or expired.")
		}
		cursorNanos, cursorID, hasCursor = nanos, id, true
	}

	assets, err := s.repo.ListAssets(ctx, AssetListFilter{
		WorldID: auth.world.ID,
		Status:  Status(status),
		Query:   strings.TrimSpace(req.Query),
		Tags:    tags,
	})
	if err != nil {
		return Page{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
	}
	usageRecords, svcErr := s.collectUsages(ctx, actor, auth.world.ID)
	if svcErr != nil {
		return Page{}, svcErr
	}
	counts := visibleUsageCounts(usageRecords)

	filtered := make([]MediaAsset, 0, len(assets))
	for _, asset := range assets {
		if usageFilter == "used" && counts[asset.ID] == 0 {
			continue
		}
		if usageFilter == "unused" && counts[asset.ID] > 0 {
			continue
		}
		if hasCursor && !isAfterAssetCursor(asset, cursorNanos, cursorID) {
			continue
		}
		asset.UsageCount = counts[asset.ID]
		filtered = append(filtered, cloneAsset(asset))
	}
	page := Page{Items: make([]MediaAsset, 0, minInt(limit, len(filtered)))}
	if len(filtered) > limit {
		page.Items = append(page.Items, filtered[:limit]...)
		next := encodeAssetCursor(filtered[limit-1])
		page.NextCursor = &next
	} else {
		page.Items = append(page.Items, filtered...)
	}
	return page, nil
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

// Get retrieves one visible media asset; removed assets are returned to managers only.
func (s *Service) Get(ctx context.Context, actor accounts.Principal, worldID, mediaID string) (MediaAsset, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	asset, svcErr := s.loadAsset(ctx, auth.world.ID, mediaID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	if svcErr := s.requireReadableAsset(auth, asset); svcErr != nil {
		return MediaAsset{}, svcErr
	}
	return s.enrichUsage(ctx, actor, auth.world.ID, asset)
}

// ListTags returns tags used by active assets, sorted by tag.
func (s *Service) ListTags(ctx context.Context, actor accounts.Principal, worldID string) (TagList, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return TagList{}, svcErr
	}
	tags, err := s.repo.ListTags(ctx, auth.world.ID)
	if err != nil {
		return TagList{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
	}
	if tags == nil {
		tags = []TagCount{}
	}
	return TagList{Items: tags}, nil
}

// Update renames or retags an active asset with optimistic concurrency.
func (s *Service) Update(ctx context.Context, actor accounts.Principal, worldID, mediaID string, req UpdateRequest, ifMatch string) (MediaAsset, *ServiceError) {
	auth, svcErr := s.requireManage(ctx, actor, worldID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	if !validateUUID(mediaID) {
		return MediaAsset{}, badRequest("invalid_media_id", "Media ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Media asset")
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	if req.Name == nil && !req.TagsSet {
		return MediaAsset{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "request",
			Message: "At least one mutable media asset field must be provided.",
		}})
	}

	current, svcErr := s.loadAsset(ctx, auth.world.ID, mediaID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	if current.Status == StatusDeleted {
		return MediaAsset{}, conflict("media_deleted", "Removed media assets cannot be edited. Restore the asset first.")
	}
	if !expected.matches(current.Version) {
		return MediaAsset{}, preconditionFailed("Media asset", current.Version)
	}

	fieldErrors := make([]FieldError, 0)
	updated := cloneAsset(current)
	changed := make([]string, 0, 2)
	if req.Name != nil {
		name := normalizeName(*req.Name)
		if fieldErr := validateName(name, "name"); fieldErr != nil {
			fieldErrors = append(fieldErrors, *fieldErr)
		} else if name != updated.Name {
			updated.Name = name
			changed = append(changed, "name")
		}
	}
	if req.TagsSet {
		tags, tagErrors := normalizeTags(req.Tags)
		fieldErrors = append(fieldErrors, tagErrors...)
		if len(tagErrors) == 0 && !stringSlicesEqual(tags, updated.Tags) {
			updated.Tags = tags
			changed = append(changed, "tags")
		}
	}
	if len(fieldErrors) > 0 {
		return MediaAsset{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if len(changed) == 0 {
		return s.enrichUsage(ctx, actor, auth.world.ID, current)
	}

	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	updated.UpdatedAt = now
	updated.UpdatedBy = actorID
	updated.Version = current.Version + 1
	audit := s.newAudit(ctx, actorID, auth.world.ID, updated.ID, EventMediaUpdated, changed, now)
	if err := s.repo.UpdateAsset(ctx, updated, current.Version, audit); err != nil {
		return MediaAsset{}, s.mapUpdateError(ctx, auth.world.ID, mediaID, err)
	}
	return s.enrichUsage(ctx, actor, auth.world.ID, updated)
}

func (s *Service) mapUpdateError(ctx context.Context, worldID, mediaID string, err error) *ServiceError {
	if errors.Is(err, ErrVersionConflict) {
		if latest, getErr := s.repo.GetAsset(ctx, worldID, normalizeID(mediaID)); getErr == nil {
			return preconditionFailed("Media asset", latest.Version)
		}
	}
	if errors.Is(err, ErrMediaNotFound) {
		return notFound("media_not_found", "Media asset was not found.")
	}
	return unavailable("Media service is temporarily unavailable. Try again shortly.")
}

// Delete soft-removes an asset. Repeating it is idempotent; used assets require
// explicit confirmation.
func (s *Service) Delete(ctx context.Context, actor accounts.Principal, worldID, mediaID, ifMatch string, confirmInUse bool) *ServiceError {
	auth, svcErr := s.requireManage(ctx, actor, worldID)
	if svcErr != nil {
		return svcErr
	}
	if !validateUUID(mediaID) {
		return badRequest("invalid_media_id", "Media ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Media asset")
	if svcErr != nil {
		return svcErr
	}
	current, svcErr := s.loadAsset(ctx, auth.world.ID, mediaID)
	if svcErr != nil {
		return svcErr
	}
	if current.Status == StatusDeleted {
		return nil
	}
	if !expected.matches(current.Version) {
		return preconditionFailed("Media asset", current.Version)
	}
	usageRecords, svcErr := s.collectUsages(ctx, actor, auth.world.ID)
	if svcErr != nil {
		return svcErr
	}
	used := false
	for _, record := range usageRecords {
		if record.MediaID == current.ID {
			used = true
			break
		}
	}
	if used && !confirmInUse {
		return conflict("media_in_use", "Media asset is in use. Confirm removal to remove it anyway.")
	}

	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	updated := cloneAsset(current)
	updated.Status = StatusDeleted
	updated.DeletedAt = &now
	updated.UpdatedAt = now
	updated.UpdatedBy = actorID
	updated.Version = current.Version + 1
	changed := []string{"status", "deletedAt"}
	audit := s.newAudit(ctx, actorID, auth.world.ID, updated.ID, EventMediaDeleted, changed, now)
	if err := s.repo.UpdateAsset(ctx, updated, current.Version, audit); err != nil {
		return s.mapUpdateError(ctx, auth.world.ID, mediaID, err)
	}
	return nil
}

// Restore returns a removed asset to active status.
func (s *Service) Restore(ctx context.Context, actor accounts.Principal, worldID, mediaID, ifMatch string) (MediaAsset, *ServiceError) {
	auth, svcErr := s.requireManage(ctx, actor, worldID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	if !validateUUID(mediaID) {
		return MediaAsset{}, badRequest("invalid_media_id", "Media ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Media asset")
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	current, svcErr := s.loadAsset(ctx, auth.world.ID, mediaID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	if current.Status != StatusDeleted {
		return MediaAsset{}, conflict("invalid_state", "Only removed media assets can be restored.")
	}
	if !expected.matches(current.Version) {
		return MediaAsset{}, preconditionFailed("Media asset", current.Version)
	}

	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	updated := cloneAsset(current)
	updated.Status = StatusActive
	updated.DeletedAt = nil
	updated.UpdatedAt = now
	updated.UpdatedBy = actorID
	updated.Version = current.Version + 1
	changed := []string{"status", "deletedAt"}
	audit := s.newAudit(ctx, actorID, auth.world.ID, updated.ID, EventMediaRestored, changed, now)
	if err := s.repo.UpdateAsset(ctx, updated, current.Version, audit); err != nil {
		return MediaAsset{}, s.mapUpdateError(ctx, auth.world.ID, mediaID, err)
	}
	return s.enrichUsage(ctx, actor, auth.world.ID, updated)
}

// ContentResult describes the downloadable bytes or a 304 response.
type ContentResult struct {
	Body        io.ReadCloser
	ContentType string
	ETag        string
	NotModified bool
}

// Content opens the original or thumbnail bytes for an authorized caller.
func (s *Service) Content(ctx context.Context, actor accounts.Principal, worldID, mediaID, variant, ifNoneMatch string) (ContentResult, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return ContentResult{}, svcErr
	}
	asset, svcErr := s.loadAsset(ctx, auth.world.ID, mediaID)
	if svcErr != nil {
		return ContentResult{}, svcErr
	}
	if svcErr := s.requireReadableAsset(auth, asset); svcErr != nil {
		return ContentResult{}, svcErr
	}
	variant = strings.ToLower(strings.TrimSpace(variant))
	var key, contentType, etag string
	switch variant {
	case "", "original":
		key = asset.StorageKey
		contentType = asset.MimeType
		etag = `"` + asset.Sha256 + `"`
	case "thumbnail":
		key = asset.ThumbnailKey
		contentType = asset.ThumbnailMimeType
		etag = `"` + asset.ThumbnailSha256 + `"`
	default:
		return ContentResult{}, badRequest("invalid_variant", "Variant must be original or thumbnail.")
	}
	if ifNoneMatchMatches(ifNoneMatch, etag) {
		return ContentResult{ContentType: contentType, ETag: etag, NotModified: true}, nil
	}
	body, err := s.blobs.Open(ctx, key)
	if err != nil {
		return ContentResult{}, unavailable("Media content is temporarily unavailable. Try again shortly.")
	}
	return ContentResult{Body: body, ContentType: contentType, ETag: etag}, nil
}

func ifNoneMatchMatches(header, etag string) bool {
	value := strings.TrimSpace(header)
	if value == "" {
		return false
	}
	for _, part := range strings.Split(value, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		candidate = strings.TrimSpace(candidate)
		if candidate == etag {
			return true
		}
	}
	return false
}

// ListUsages returns a cursor-paginated page of visible usages for one asset.
func (s *Service) ListUsages(ctx context.Context, actor accounts.Principal, worldID, mediaID, cursor string, limit int) (UsagePage, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return UsagePage{}, svcErr
	}
	asset, svcErr := s.loadAsset(ctx, auth.world.ID, mediaID)
	if svcErr != nil {
		return UsagePage{}, svcErr
	}
	if svcErr := s.requireReadableAsset(auth, asset); svcErr != nil {
		return UsagePage{}, svcErr
	}
	fieldErrors := make([]FieldError, 0)
	if limit == 0 {
		limit = pageDefaultLimit
	}
	if limit < 1 || limit > pageMaximumLimit {
		fieldErrors = append(fieldErrors, FieldError{Field: "limit", Message: "Limit must be between 1 and 100."})
	}
	if len(fieldErrors) > 0 {
		return UsagePage{}, validationError(http.StatusBadRequest, fieldErrors)
	}
	var hasCursor bool
	var usageCursorValue usageCursor
	if cursor != "" {
		decoded, err := decodeUsageCursor(cursor)
		if err != nil {
			return UsagePage{}, badRequest("invalid_cursor", "Cursor is invalid or expired.")
		}
		usageCursorValue = decoded
		hasCursor = true
	}
	records, svcErr := s.collectUsages(ctx, actor, auth.world.ID)
	if svcErr != nil {
		return UsagePage{}, svcErr
	}
	visible := make([]MediaUsage, 0)
	for _, record := range records {
		if record.MediaID != asset.ID || !record.Visible {
			continue
		}
		visible = append(visible, record.Usage)
	}
	sort.Slice(visible, func(i, j int) bool { return compareUsage(visible[i], visible[j]) < 0 })
	filtered := make([]MediaUsage, 0, len(visible))
	for _, usage := range visible {
		if hasCursor && !isAfterUsageCursor(usage, usageCursorValue) {
			continue
		}
		filtered = append(filtered, usage)
	}
	page := UsagePage{Items: make([]MediaUsage, 0, minInt(limit, len(filtered)))}
	if len(filtered) > limit {
		page.Items = append(page.Items, filtered[:limit]...)
		next := encodeUsageCursor(filtered[limit-1])
		page.NextCursor = &next
	} else {
		page.Items = append(page.Items, filtered...)
	}
	return page, nil
}

// Upload validates, processes, stores, and records one image upload.
func (s *Service) Upload(ctx context.Context, actor accounts.Principal, worldID string, input UploadInput) (MediaAsset, *ServiceError) {
	auth, svcErr := s.requireManage(ctx, actor, worldID)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}
	idempotencyKey := normalizeID(input.IdempotencyKey)
	if !validateUUID(idempotencyKey) {
		return MediaAsset{}, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID.")
	}
	info, err := os.Stat(input.FilePath)
	if err != nil {
		return MediaAsset{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "file",
			Message: "An image file is required.",
		}})
	}
	if info.Size() > s.maxUploadBytes {
		return MediaAsset{}, payloadTooLarge(fmt.Sprintf("Uploaded file exceeds the maximum allowed size of %d bytes.", s.maxUploadBytes))
	}
	if info.Size() == 0 {
		return MediaAsset{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "file",
			Message: "An image file is required.",
		}})
	}
	data, err := os.ReadFile(input.FilePath)
	if err != nil {
		return MediaAsset{}, unavailable("Media upload is temporarily unavailable. Try again shortly.")
	}
	originalHash := sha256.Sum256(data)
	originalSha := hex.EncodeToString(originalHash[:])
	world := auth.world.ID
	actorID := normalizeID(actor.AccountID)

	// Resolve replays before validating or decoding the image so the original
	// outcome is stable for a given key and byte payload.
	existing, found, err := s.repo.FindUploadIdempotency(ctx, world, actorID, idempotencyKey)
	if err != nil {
		return MediaAsset{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
	}
	if found {
		if existing.Sha256 != originalSha {
			return MediaAsset{}, conflict("idempotency_key_reused", "This Idempotency-Key was already used with different file bytes.")
		}
		stored, getErr := s.repo.GetAsset(ctx, world, existing.AssetID)
		if getErr != nil {
			return MediaAsset{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
		}
		return s.enrichUsage(ctx, actor, world, stored)
	}

	filename := cleanOriginalFilename(input.Filename)
	name := filename
	if input.NameSet {
		name = normalizeName(input.Name)
	}
	fieldErrors := make([]FieldError, 0)
	if fieldErr := validateName(name, "name"); fieldErr != nil {
		fieldErrors = append(fieldErrors, *fieldErr)
	}
	tags, tagErrors := normalizeTags(input.Tags)
	fieldErrors = append(fieldErrors, tagErrors...)
	if len(fieldErrors) > 0 {
		return MediaAsset{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}

	processed, svcErr := processImageBytes(data)
	if svcErr != nil {
		return MediaAsset{}, svcErr
	}

	now := s.now().UTC()
	assetID := s.newID()
	if !validateUUID(assetID) {
		return MediaAsset{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
	}
	assetID = normalizeID(assetID)
	asset := MediaAsset{
		ID:                assetID,
		WorldID:           world,
		Name:              name,
		Tags:              tags,
		Kind:              KindImage,
		MimeType:          processed.MimeType,
		ByteSize:          processed.ByteSize,
		Width:             processed.Width,
		Height:            processed.Height,
		OriginalFilename:  filename,
		Status:            StatusActive,
		UsageCount:        0,
		CreatedBy:         actorID,
		UpdatedBy:         actorID,
		CreatedAt:         now,
		UpdatedAt:         now,
		DeletedAt:         nil,
		Version:           1,
		Sha256:            processed.Sha256,
		ThumbnailSha256:   processed.ThumbnailSha256,
		StorageKey:        "worlds/" + world + "/media/" + assetID + "/original",
		ThumbnailKey:      "worlds/" + world + "/media/" + assetID + "/thumbnail",
		ThumbnailMimeType: processed.ThumbnailMimeType,
	}

	savedKeys := make([]string, 0, 2)
	cleanup := func() {
		for _, key := range savedKeys {
			_ = s.blobs.Delete(context.Background(), key)
		}
	}
	saved := false
	defer func() {
		if !saved {
			cleanup()
		}
	}()
	if err := s.blobs.Put(ctx, asset.StorageKey, bytes.NewReader(data)); err != nil {
		return MediaAsset{}, unavailable("Media storage is temporarily unavailable. Try again shortly.")
	}
	savedKeys = append(savedKeys, asset.StorageKey)
	if err := s.blobs.Put(ctx, asset.ThumbnailKey, bytes.NewReader(processed.Thumbnail)); err != nil {
		return MediaAsset{}, unavailable("Media storage is temporarily unavailable. Try again shortly.")
	}
	savedKeys = append(savedKeys, asset.ThumbnailKey)

	idempotency := &UploadIdempotency{
		WorldID:   world,
		ActorID:   actorID,
		Key:       idempotencyKey,
		AssetID:   assetID,
		Sha256:    processed.Sha256,
		CreatedAt: now,
	}
	audit := s.newAudit(ctx, actorID, world, assetID, EventMediaUploaded, []string{"name", "tags", "file"}, now)
	stored, created, err := s.repo.CreateAsset(ctx, asset, idempotency, audit)
	if err != nil {
		if errors.Is(err, ErrIdempotencyKeyReused) {
			return MediaAsset{}, conflict("idempotency_key_reused", "This Idempotency-Key was already used with different file bytes.")
		}
		return MediaAsset{}, unavailable("Media service is temporarily unavailable. Try again shortly.")
	}
	saved = created
	if !created {
		return s.enrichUsage(ctx, actor, auth.world.ID, stored)
	}
	return cloneAsset(stored), nil
}

func (s *Service) newAudit(ctx context.Context, actorID, worldID, resourceID, action string, changed []string, occurredAt time.Time) AuditEntry {
	return AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actorID),
		WorldID:       normalizeID(worldID),
		ResourceType:  "media_asset",
		ResourceID:    normalizeID(resourceID),
		Action:        action,
		ChangedFields: append([]string(nil), changed...),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    occurredAt,
	}
}

// ResolveCardMedia implements cards.MediaResolver: a referenced asset must be
// active and belong to the same World.
func (s *Service) ResolveCardMedia(ctx context.Context, worldID, _, mediaID string) error {
	normalizedWorld := normalizeID(worldID)
	normalizedMedia := normalizeID(mediaID)
	if !validateUUID(normalizedWorld) || !validateUUID(normalizedMedia) {
		return cards.ErrMediaNotFound
	}
	asset, err := s.repo.GetAsset(ctx, normalizedWorld, normalizedMedia)
	if err != nil {
		if errors.Is(err, ErrMediaNotFound) {
			return cards.ErrMediaNotFound
		}
		return err
	}
	if asset.WorldID != normalizedWorld || asset.Status != StatusActive {
		return cards.ErrMediaNotFound
	}
	return nil
}

// ResolveContentMedia reports whether a media asset may be referenced by a
// document content block: it must belong to the same active World and be an
// active asset visible to the caller. Non-visible references return false
// without an error; only dependency failures return an error.
func (s *Service) ResolveContentMedia(ctx context.Context, actor accounts.Principal, worldID, mediaID string) (bool, error) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		if svcErr.Status >= 500 {
			return false, errors.New(svcErr.Message)
		}
		return false, nil
	}
	normalizedMedia := normalizeID(mediaID)
	if !validateUUID(normalizedMedia) {
		return false, nil
	}
	asset, err := s.repo.GetAsset(ctx, auth.world.ID, normalizedMedia)
	if err != nil {
		if errors.Is(err, ErrMediaNotFound) {
			return false, nil
		}
		return false, err
	}
	if asset.WorldID != auth.world.ID || asset.Status != StatusActive {
		return false, nil
	}
	return true, nil
}

func stringSlicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

var _ cards.MediaResolver = (*Service)(nil)
