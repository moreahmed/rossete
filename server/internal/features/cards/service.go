package cards

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
	"rossete/internal/features/worlds"
	"rossete/internal/platform/httpx"
)

// WorldStore is the subset of World persistence needed for Card authorization.
type WorldStore interface {
	Get(ctx context.Context, id string) (worlds.World, error)
	GetMembership(ctx context.Context, worldID, accountID string) (worlds.Membership, error)
}

// Service implements Card and Card-type use cases and authorization rules.
type Service struct {
	repo      Repository
	worlds    WorldStore
	events    EventPublisher
	blocks    BlockRegistry
	media     MediaResolver
	documents DocumentAccess
	now       func() time.Time
	newID     func() string
}

// Capabilities describes the Card operations the caller may perform in a World.
type Capabilities struct {
	CanCreate      bool
	CanUpdate      bool
	CanDelete      bool
	CanManageTypes bool
}

// Capabilities resolves World-scoped Card capabilities for the UI.
func (s *Service) Capabilities(ctx context.Context, actor accounts.Principal, worldID string) (Capabilities, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return Capabilities{}, svcErr
	}
	canWrite := auth.canWriteCards()
	return Capabilities{
		CanCreate:      canWrite,
		CanUpdate:      canWrite,
		CanDelete:      canWrite,
		CanManageTypes: auth.canManageTypes(),
	}, nil
}

// NewService builds the Card application service.
func NewService(repo Repository, worldStore WorldStore, events ...EventPublisher) *Service {
	var publisher EventPublisher
	if len(events) > 0 {
		publisher = events[0]
	}
	return &Service{
		repo:   repo,
		worlds: worldStore,
		events: publisher,
		blocks: NewDefaultBlockRegistry(),
		now:    time.Now,
		newID:  newUUID,
	}
}

// SetBlockRegistry configures the content block validation registry.
func (s *Service) SetBlockRegistry(registry BlockRegistry) {
	if registry != nil {
		s.blocks = registry
	}
}

// SetMediaResolver configures media asset authorization/lookup.
func (s *Service) SetMediaResolver(resolver MediaResolver) {
	s.media = resolver
}

// SetDocumentAccess configures parent document permission checks.
func (s *Service) SetDocumentAccess(access DocumentAccess) {
	s.documents = access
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

type worldAuth struct {
	world         worlds.World
	membership    worlds.Membership
	hasMembership bool
	isSuper       bool
	isOwner       bool
	activeMember  bool
}

func (a worldAuth) canWriteCards() bool {
	if a.isSuper || a.isOwner {
		return true
	}
	if !a.activeMember {
		return false
	}
	role := strings.ToLower(strings.TrimSpace(a.membership.RoleID))
	return role == worlds.RoleOwner || role == worlds.RoleAdmin || role == worlds.RoleEditor
}

func (a worldAuth) canManageTypes() bool {
	if a.isSuper || a.isOwner {
		return true
	}
	if !a.activeMember {
		return false
	}
	role := strings.ToLower(strings.TrimSpace(a.membership.RoleID))
	return role == worlds.RoleOwner || role == worlds.RoleAdmin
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
	isOwner := normalizeID(world.OwnerAccountID) == actorID ||
		(activeMember && strings.EqualFold(strings.TrimSpace(membership.RoleID), worlds.RoleOwner))
	if !isSuper && !isOwner && !activeMember {
		return worldAuth{}, notFound("world_not_found", "World was not found.")
	}
	return worldAuth{
		world:         world,
		membership:    membership,
		hasMembership: hasMembership,
		isSuper:       isSuper,
		isOwner:       isOwner,
		activeMember:  activeMember,
	}, nil
}

func (s *Service) canReadDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (bool, *ServiceError) {
	if s.documents == nil {
		return false, unavailable("Document authorization is temporarily unavailable. Try again shortly.")
	}
	allowed, err := s.documents.CanReadDocument(ctx, actor, worldID, normalizeID(documentID))
	if err != nil {
		return false, unavailable("Document authorization is temporarily unavailable. Try again shortly.")
	}
	return allowed, nil
}

func (s *Service) canWriteDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (bool, *ServiceError) {
	if s.documents == nil {
		return false, unavailable("Document authorization is temporarily unavailable. Try again shortly.")
	}
	allowed, err := s.documents.CanWriteDocument(ctx, actor, worldID, normalizeID(documentID))
	if err != nil {
		return false, unavailable("Document authorization is temporarily unavailable. Try again shortly.")
	}
	return allowed, nil
}

func (s *Service) publish(ctx context.Context, event Event) {
	if s.events == nil {
		return
	}
	s.events.Publish(ctx, event)
}

func (s *Service) newAudit(ctx context.Context, actorID, worldID, resourceType, resourceID, action string, changed []string, occurredAt time.Time) AuditEntry {
	return AuditEntry{
		ID:            s.newID(),
		ActorID:       normalizeID(actorID),
		WorldID:       normalizeID(worldID),
		ResourceType:  resourceType,
		ResourceID:    normalizeID(resourceID),
		Action:        action,
		ChangedFields: append([]string(nil), changed...),
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    occurredAt,
	}
}

func (s *Service) loadCard(ctx context.Context, worldID, cardID string, activeOnly bool) (Card, *ServiceError) {
	card, err := s.repo.GetCard(ctx, worldID, normalizeID(cardID))
	if err != nil {
		if errors.Is(err, ErrCardNotFound) {
			return Card{}, notFound("card_not_found", "Card was not found.")
		}
		return Card{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if activeOnly && card.Status != CardStatusActive {
		return Card{}, notFound("card_not_found", "Card was not found.")
	}
	return card, nil
}

func (s *Service) validateMediaReference(ctx context.Context, actor accounts.Principal, worldID, mediaID string) (string, *ServiceError) {
	return s.validateMediaReferenceWithExisting(ctx, actor, worldID, mediaID, nil)
}

func (s *Service) validateMediaReferenceWithExisting(
	ctx context.Context,
	actor accounts.Principal,
	worldID, mediaID string,
	existing map[string]struct{},
) (string, *ServiceError) {
	mediaID = normalizeID(mediaID)
	if !validateUUID(mediaID) {
		return "Media ID must be a valid UUID.", nil
	}
	// Unchanged references remain valid on edits even when the referenced
	// asset has since been removed; only newly introduced mediaIds are resolved.
	if existing != nil {
		if _, ok := existing[mediaID]; ok {
			return "", nil
		}
	}
	if s.media == nil {
		return "", unavailable("Media lookup is temporarily unavailable. Try again shortly.")
	}
	err := s.media.ResolveCardMedia(ctx, worldID, normalizeID(actor.AccountID), mediaID)
	if err == nil {
		return "", nil
	}
	if errors.Is(err, ErrMediaNotFound) || errors.Is(err, ErrMediaForbidden) {
		return "Media asset is not available in this World.", nil
	}
	return "", unavailable("Media lookup is temporarily unavailable. Try again shortly.")
}

func (s *Service) validateCardReference(ctx context.Context, actor accounts.Principal, worldID, cardID string, checkExistence bool) (string, *ServiceError) {
	const referenceError = "Card reference must target an active Card visible to you in this World."
	cardID = normalizeID(cardID)
	if !validateUUID(cardID) {
		return "Card reference must contain a valid cardId UUID.", nil
	}
	if !checkExistence {
		return "", nil
	}
	target, err := s.repo.GetCard(ctx, worldID, cardID)
	if err != nil {
		if errors.Is(err, ErrCardNotFound) {
			return referenceError, nil
		}
		return "", unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if target.Status != CardStatusActive {
		return referenceError, nil
	}
	if target.ParentDocumentID != nil {
		allowed, docErr := s.canReadDocument(ctx, actor, worldID, *target.ParentDocumentID)
		if docErr != nil {
			return "", docErr
		}
		if !allowed {
			return referenceError, nil
		}
	}
	return "", nil
}

// propertyValuesEqual compares canonical property values without treating
// equivalent JSON number representations as a property change.
func propertyValuesEqual(left, right any) bool {
	if reflect.DeepEqual(left, right) {
		return true
	}
	leftNumber, leftIsNumber := toFloat64(left)
	rightNumber, rightIsNumber := toFloat64(right)
	if leftIsNumber && rightIsNumber {
		return !math.IsNaN(leftNumber) && !math.IsNaN(rightNumber) && leftNumber == rightNumber
	}
	leftObject, leftIsObject := left.(map[string]any)
	rightObject, rightIsObject := right.(map[string]any)
	if leftIsObject && rightIsObject {
		if len(leftObject) != len(rightObject) {
			return false
		}
		for key, leftValue := range leftObject {
			rightValue, exists := rightObject[key]
			if !exists || !propertyValuesEqual(leftValue, rightValue) {
				return false
			}
		}
		return true
	}
	leftSlice, leftIsSlice := left.([]any)
	rightSlice, rightIsSlice := right.([]any)
	if leftIsSlice && rightIsSlice {
		if len(leftSlice) != len(rightSlice) {
			return false
		}
		for index := range leftSlice {
			if !propertyValuesEqual(leftSlice[index], rightSlice[index]) {
				return false
			}
		}
		return true
	}
	return false
}

func (s *Service) validateProperties(
	ctx context.Context,
	actor accounts.Principal,
	worldID string,
	definitions []CardPropertyDefinition,
	values map[string]any,
	checkReferenceKeys map[string]bool,
	retained map[string]any,
) (map[string]any, []FieldError, *ServiceError) {
	fields := make([]FieldError, 0)
	normalized := make(map[string]any, len(values))
	if len(values) > maxProperties {
		fields = append(fields, FieldError{
			Field:   "properties",
			Message: "A Card may contain at most 200 properties.",
		})
	}
	byKey := make(map[string]CardPropertyDefinition, len(definitions))
	for _, definition := range definitions {
		byKey[definition.Key] = definition
	}
	unknownKeys := make([]string, 0)
	retainedUnknown := make(map[string]any)
	for key, raw := range values {
		if _, ok := byKey[key]; ok {
			continue
		}
		if retained != nil && raw != nil {
			if previous, existed := retained[key]; existed && propertyValuesEqual(raw, previous) {
				retainedUnknown[key] = cloneAny(previous)
				continue
			}
		}
		unknownKeys = append(unknownKeys, key)
	}
	sort.Strings(unknownKeys)
	for _, key := range unknownKeys {
		fields = append(fields, FieldError{
			Field:   "properties." + key,
			Message: "Property is not defined by the Card type.",
		})
	}
	for key, value := range retainedUnknown {
		normalized[key] = value
	}
	for _, definition := range definitions {
		raw, exists := values[definition.Key]
		field := "properties." + definition.Key
		if !exists {
			if definition.Required {
				fields = append(fields, FieldError{Field: field, Message: "Property is required."})
			}
			continue
		}
		if raw == nil {
			fields = append(fields, FieldError{Field: field, Message: "Property value cannot be null."})
			continue
		}
		switch definition.Kind {
		case PropertyKindText:
			value, ok := raw.(string)
			if !ok {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be a string."})
				continue
			}
			normalized[definition.Key] = value
		case PropertyKindNumber:
			value, ok := toFloat64(raw)
			if !ok {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be a number."})
				continue
			}
			if math.IsNaN(value) || math.IsInf(value, 0) {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be a finite number."})
				continue
			}
			normalized[definition.Key] = value
		case PropertyKindDateTime:
			value, ok := raw.(string)
			if !ok {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be an RFC3339 date-time string."})
				continue
			}
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be an RFC3339 date-time string."})
				continue
			}
			normalized[definition.Key] = value
		case PropertyKindBoolean:
			value, ok := raw.(bool)
			if !ok {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be a boolean."})
				continue
			}
			normalized[definition.Key] = value
		case PropertyKindOption:
			value, ok := raw.(string)
			if !ok || !optionAllowed(definition.Options, value) {
				fields = append(fields, FieldError{Field: field, Message: "Property value must be one of the defined options."})
				continue
			}
			normalized[definition.Key] = value
		case PropertyKindCardReference:
			referenceID, message := parseCardReferenceValue(raw)
			if message != "" {
				fields = append(fields, FieldError{Field: field, Message: message})
				continue
			}
			checkExistence := checkReferenceKeys == nil || checkReferenceKeys[definition.Key]
			if message, svcErr := s.validateCardReference(ctx, actor, worldID, referenceID, checkExistence); svcErr != nil {
				return nil, nil, svcErr
			} else if message != "" {
				fields = append(fields, FieldError{Field: field, Message: message})
				continue
			}
			normalized[definition.Key] = map[string]any{"cardId": normalizeID(referenceID)}
		default:
			fields = append(fields, FieldError{Field: field, Message: "Property definition kind is not supported."})
		}
	}
	return normalized, fields, nil
}

func optionAllowed(options []string, value string) bool {
	for _, option := range options {
		if option == value {
			return true
		}
	}
	return false
}

func parseCardReferenceValue(raw any) (string, string) {
	switch typed := raw.(type) {
	case CardReference:
		if !validateUUID(normalizeID(typed.CardID)) {
			return "", "Card reference must contain a valid cardId UUID."
		}
		return normalizeID(typed.CardID), ""
	case map[string]any:
		if len(typed) != 1 {
			return "", "Card reference must contain only cardId."
		}
		value, exists := typed["cardId"]
		if !exists {
			return "", "Card reference must contain cardId."
		}
		cardID, ok := value.(string)
		if !ok || !validateUUID(normalizeID(cardID)) {
			return "", "Card reference must contain a valid cardId UUID."
		}
		return normalizeID(cardID), ""
	default:
		return "", "Property value must be a Card reference object."
	}
}

func toFloat64(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		if err != nil {
			var numErr *strconv.NumError
			if errors.As(err, &numErr) && numErr.Err == strconv.ErrRange {
				// Preserve overflow as a non-finite number so validation reports it
				// as outside the finite-number contract instead of a type mismatch.
				return number, true
			}
			return 0, false
		}
		return number, true
	default:
		return 0, false
	}
}

func collectContentBlockMediaIDs(blocks []ContentBlock) map[string]struct{} {
	ids := make(map[string]struct{})
	for _, block := range blocks {
		collectMediaIDValues(block.Data, ids)
	}
	return ids
}

func collectMediaIDValues(value any, out map[string]struct{}) {
	switch typed := value.(type) {
	case map[string]any:
		for key, entry := range typed {
			if strings.EqualFold(key, "mediaId") {
				if mediaID, ok := entry.(string); ok {
					normalized := normalizeID(mediaID)
					if validateUUID(normalized) {
						out[normalized] = struct{}{}
					}
				}
			}
			collectMediaIDValues(entry, out)
		}
	case []any:
		for _, entry := range typed {
			collectMediaIDValues(entry, out)
		}
	}
}

func (s *Service) validateContentBlocks(
	ctx context.Context,
	actor accounts.Principal,
	worldID string,
	blocks []ContentBlock,
	existingMediaIDs map[string]struct{},
) ([]ContentBlock, []FieldError, *ServiceError) {
	fields := make([]FieldError, 0)
	normalized := make([]ContentBlock, 0, len(blocks))
	if len(blocks) > 0 && s.blocks == nil {
		return nil, nil, unavailable("Block registry is temporarily unavailable. Try again shortly.")
	}
	if len(blocks) > maxContentBlocks {
		fields = append(fields, FieldError{
			Field:   "contentBlocks",
			Message: "A Card may contain at most 100 content blocks.",
		})
		return normalized, fields, nil
	}
	seenIDs := make(map[string]int, len(blocks))
	if payload, err := json.Marshal(blocks); err != nil || len(payload) > 256*1024 {
		return nil, []FieldError{{Field: "contentBlocks", Message: "Content blocks must be at most 256 KiB."}}, nil
	}
	for index, block := range blocks {
		if block.SchemaVersion == 0 {
			block.SchemaVersion = 1
		}
		if block.SchemaVersion != 1 {
			fields = append(fields, formatBlockError(index, FieldError{Field: "schemaVersion", Message: "Content block schema version is not supported."}))
		}
		prefix := "contentBlocks[" + strconv.Itoa(index) + "]"
		block.ID = normalizeID(block.ID)
		if !validateUUID(block.ID) {
			fields = append(fields, FieldError{Field: prefix + ".id", Message: "Content block ID must be a valid UUID."})
		} else if previous, exists := seenIDs[block.ID]; exists {
			fields = append(fields, FieldError{Field: prefix + ".id", Message: "Content block ID duplicates contentBlocks[" + strconv.Itoa(previous) + "].id."})
		} else {
			seenIDs[block.ID] = index
		}
		block.Type = strings.TrimSpace(block.Type)
		if block.Type == "" {
			fields = append(fields, FieldError{Field: prefix + ".type", Message: "Content block type is required."})
		} else if utf8.RuneCountInString(block.Type) > maxBlockTypeLength {
			fields = append(fields, FieldError{Field: prefix + ".type", Message: "Content block type is too long."})
		}
		if block.Data == nil {
			fields = append(fields, FieldError{Field: prefix + ".data", Message: "Content block data must be an object."})
			continue
		}
		normalizedData := make(map[string]any, len(block.Data))
		for key, value := range block.Data {
			normalizedData[key] = normalizePropertyValue(cloneAny(value))
		}
		block.Data = normalizedData
		if block.Type != "" {
			for _, blockErr := range s.blocks.Validate(block.Type, block.Data) {
				fields = append(fields, formatBlockError(index, blockErr))
			}
		}
		referenceErrors, svcErr := s.validateBlockDataReferences(ctx, actor, worldID, block.Data, prefix+".data", existingMediaIDs)
		if svcErr != nil {
			return nil, nil, svcErr
		}
		fields = append(fields, referenceErrors...)
		normalized = append(normalized, block)
	}
	return normalized, fields, nil
}

func (s *Service) validateBlockDataReferences(
	ctx context.Context,
	actor accounts.Principal,
	worldID string,
	value any,
	path string,
	existingMediaIDs map[string]struct{},
) ([]FieldError, *ServiceError) {
	fields := make([]FieldError, 0)
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			entry := typed[key]
			entryPath := path + "." + key
			normalizedKey := strings.ToLower(key)
			switch normalizedKey {
			case "cardid":
				cardID, ok := entry.(string)
				if !ok {
					fields = append(fields, FieldError{Field: entryPath, Message: "Card reference must contain a valid cardId UUID."})
					continue
				}
				message, svcErr := s.validateCardReference(ctx, actor, worldID, cardID, true)
				if svcErr != nil {
					return nil, svcErr
				}
				if message != "" {
					fields = append(fields, FieldError{Field: entryPath, Message: message})
				}
			case "cardids":
				values, ok := entry.([]any)
				if !ok {
					fields = append(fields, FieldError{Field: entryPath, Message: "Card references must be an array of card IDs."})
					continue
				}
				for index, item := range values {
					cardID, ok := item.(string)
					if !ok {
						fields = append(fields, FieldError{Field: entryPath + "[" + strconv.Itoa(index) + "]", Message: "Card reference must contain a valid cardId UUID."})
						continue
					}
					message, svcErr := s.validateCardReference(ctx, actor, worldID, cardID, true)
					if svcErr != nil {
						return nil, svcErr
					}
					if message != "" {
						fields = append(fields, FieldError{Field: entryPath + "[" + strconv.Itoa(index) + "]", Message: message})
					}
				}
			case "mediaid":
				mediaID, ok := entry.(string)
				if !ok {
					fields = append(fields, FieldError{Field: entryPath, Message: "Media ID must be a valid UUID."})
					continue
				}
				message, svcErr := s.validateMediaReferenceWithExisting(ctx, actor, worldID, mediaID, existingMediaIDs)
				if svcErr != nil {
					return nil, svcErr
				}
				if message != "" {
					fields = append(fields, FieldError{Field: entryPath, Message: message})
				}
			default:
				nested, svcErr := s.validateBlockDataReferences(ctx, actor, worldID, entry, entryPath, existingMediaIDs)
				if svcErr != nil {
					return nil, svcErr
				}
				fields = append(fields, nested...)
			}
		}
	case []any:
		for index, entry := range typed {
			nested, svcErr := s.validateBlockDataReferences(ctx, actor, worldID, entry, path+"["+strconv.Itoa(index)+"]", existingMediaIDs)
			if svcErr != nil {
				return nil, svcErr
			}
			fields = append(fields, nested...)
		}
	}
	return fields, nil
}

func (s *Service) resolveCardType(ctx context.Context, worldID, typeID string) (CardType, error) {
	return s.repo.GetCardType(ctx, normalizeID(worldID), normalizeID(typeID))
}

// CreateCard validates and creates a Card inside an active World.
func (s *Service) CreateCard(ctx context.Context, actor accounts.Principal, worldID string, req CreateCardRequest, idempotencyKey string) (Card, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return Card{}, svcErr
	}
	if !auth.canWriteCards() {
		return Card{}, forbidden("You do not have permission to create Cards in this World.")
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" && !validateUUID(idempotencyKey) {
		return Card{}, badRequest("invalid_idempotency_key", "Idempotency-Key must be a valid UUID.")
	}

	fieldErrors := make([]FieldError, 0)
	name := strings.TrimSpace(req.Name)
	if message := validateCardName(name); message != "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
	}
	aliases, aliasErrors := normalizeAliases(req.Aliases)
	fieldErrors = append(fieldErrors, aliasErrors...)
	fieldErrors = append(fieldErrors, validateAliasName(aliases, name)...)

	var typeID *string
	var cardType CardType
	typeLoaded := false
	if req.TypeID != nil {
		normalized := normalizeID(*req.TypeID)
		if !validateUUID(normalized) {
			fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Type ID must be a valid UUID."})
		} else {
			loaded, err := s.resolveCardType(ctx, auth.world.ID, normalized)
			if err != nil {
				if errors.Is(err, ErrCardTypeNotFound) {
					fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Card type must exist in this World."})
				} else {
					return Card{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
				}
			} else if loaded.Status != CardTypeStatusActive {
				fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Card type must be active."})
			} else {
				cardType = loaded
				typeLoaded = true
				value := normalized
				typeID = &value
			}
		}
	}

	var subtypeID *string
	if req.SubtypeID != nil {
		normalized := normalizeID(*req.SubtypeID)
		if req.TypeID == nil {
			fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype ID must be null for an untyped Card."})
		} else if !validateUUID(normalized) {
			fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype ID must be a valid UUID."})
		} else if typeLoaded && !activeSubtypeOf(cardType, normalized) {
			fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype must be an active subtype of the selected Card type."})
		} else if typeLoaded {
			subtypeID = &normalized
		}
	}

	var parentDocumentID *string
	if req.ParentDocumentID != nil {
		normalized := normalizeID(*req.ParentDocumentID)
		if !validateUUID(normalized) {
			fieldErrors = append(fieldErrors, FieldError{Field: "parentDocumentId", Message: "Parent document ID must be a valid UUID."})
		} else {
			allowed, docErr := s.canWriteDocument(ctx, actor, auth.world.ID, normalized)
			if docErr != nil {
				return Card{}, docErr
			}
			if !allowed {
				return Card{}, forbidden("You do not have permission to use this parent document.")
			}
			parentDocumentID = &normalized
		}
	}

	var cover *CoverImage
	if req.CoverImage != nil {
		candidate := cloneCoverImage(req.CoverImage)
		coverErrors := validateCoverImage(candidate)
		if len(coverErrors) == 0 {
			if message, mediaErr := s.validateMediaReference(ctx, actor, auth.world.ID, candidate.MediaID); mediaErr != nil {
				return Card{}, mediaErr
			} else if message != "" {
				coverErrors = append(coverErrors, FieldError{Field: "coverImage.mediaId", Message: message})
			}
		}
		if len(coverErrors) > 0 {
			fieldErrors = append(fieldErrors, coverErrors...)
		} else {
			cover = candidate
		}
	}

	properties := map[string]any{}
	if req.TypeID == nil {
		if len(req.Properties) > 0 {
			fieldErrors = append(fieldErrors, FieldError{Field: "properties", Message: "Properties must be empty for an untyped Card."})
		}
	} else if typeLoaded {
		values := req.Properties
		if values == nil {
			values = map[string]any{}
		}
		normalized, propertyErrors, propertySvcErr := s.validateProperties(ctx, actor, auth.world.ID, cardType.PropertyDefinitions, values, nil, nil)
		if propertySvcErr != nil {
			return Card{}, propertySvcErr
		}
		fieldErrors = append(fieldErrors, propertyErrors...)
		if len(propertyErrors) == 0 {
			properties = normalized
		}
	}

	blocks, blockErrors, blockSvcErr := s.validateContentBlocks(ctx, actor, auth.world.ID, req.ContentBlocks, nil)
	if blockSvcErr != nil {
		return Card{}, blockSvcErr
	}
	fieldErrors = append(fieldErrors, blockErrors...)

	if len(fieldErrors) > 0 {
		return Card{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}

	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	card := Card{
		ID:               s.newID(),
		WorldID:          auth.world.ID,
		ParentDocumentID: parentDocumentID,
		Name:             name,
		Aliases:          aliases,
		TypeID:           typeID,
		SubtypeID:        subtypeID,
		CoverImage:       cover,
		Properties:       properties,
		ContentBlocks:    blocks,
		Status:           CardStatusActive,
		CreatedBy:        actorID,
		UpdatedBy:        actorID,
		CreatedAt:        now,
		UpdatedAt:        now,
		Version:          1,
	}
	changed := []string{"name", "aliases", "typeId", "properties", "contentBlocks"}
	if parentDocumentID != nil {
		changed = append(changed, "parentDocumentId")
	}
	if subtypeID != nil {
		changed = append(changed, "subtypeId")
	}
	if cover != nil {
		changed = append(changed, "coverImage")
	}
	var idempotency *IdempotencyRecord
	if idempotencyKey != "" {
		idempotency = &IdempotencyRecord{
			WorldID:   auth.world.ID,
			ActorID:   actorID,
			Key:       normalizeID(idempotencyKey),
			CardID:    card.ID,
			CreatedAt: now,
		}
	}
	audit := s.newAudit(ctx, actorID, auth.world.ID, "card", card.ID, EventCardCreated, changed, now)
	stored, created, err := s.repo.CreateCard(ctx, card, idempotency, audit)
	if err != nil {
		if errors.Is(err, ErrCardExists) {
			return Card{}, conflict("card_exists", "A Card with this identifier already exists.")
		}
		if errors.Is(err, documents.ErrParentDocumentUnavailable) {
			return Card{}, forbidden("You do not have permission to use this parent document.")
		}
		return Card{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if created {
		s.publish(ctx, Event{
			Type:          EventCardCreated,
			WorldID:       auth.world.ID,
			ActorID:       actorID,
			CardID:        stored.ID,
			Version:       stored.Version,
			ChangedFields: changed,
			CorrelationID: httpx.CorrelationID(ctx),
			OccurredAt:    now,
		})
	}
	return cloneCard(stored), nil
}

func activeSubtypeOf(cardType CardType, subtypeID string) bool {
	for _, subtype := range cardType.Subtypes {
		if normalizeID(subtype.ID) == normalizeID(subtypeID) {
			return normalizeSubtypeStatus(subtype.Status) == CardSubtypeStatusActive
		}
	}
	return false
}

// ListCards returns a deterministic cursor-paginated page of visible Cards.
func (s *Service) ListCards(ctx context.Context, actor accounts.Principal, worldID string, req ListCardsRequest) (CardPage, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardPage{}, svcErr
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
	typeID := strings.TrimSpace(req.TypeID)
	if typeID != "" {
		if !validateUUID(typeID) {
			fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Type ID must be a valid UUID."})
		} else {
			typeID = normalizeID(typeID)
		}
	}
	parentDocumentID := strings.TrimSpace(req.ParentDocumentID)
	if parentDocumentID != "" {
		if !validateUUID(parentDocumentID) {
			fieldErrors = append(fieldErrors, FieldError{Field: "parentDocumentId", Message: "Parent document ID must be a valid UUID."})
		} else {
			parentDocumentID = normalizeID(parentDocumentID)
		}
	}
	if len(fieldErrors) > 0 {
		return CardPage{}, validationError(http.StatusBadRequest, fieldErrors)
	}

	var cursorNanos int64
	var cursorID string
	hasCursor := false
	if req.Cursor != "" {
		nanos, id, err := decodeCursor(req.Cursor)
		if err != nil {
			return CardPage{}, badRequest("invalid_cursor", "Cursor is invalid or expired.")
		}
		cursorNanos, cursorID, hasCursor = nanos, id, true
	}

	cards, err := s.repo.ListCards(ctx, CardListFilter{
		WorldID:          auth.world.ID,
		Query:            strings.TrimSpace(req.Query),
		TypeID:           typeID,
		ParentDocumentID: parentDocumentID,
	})
	if err != nil {
		return CardPage{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}

	filtered := make([]Card, 0, len(cards))
	for _, card := range cards {
		if card.ParentDocumentID != nil {
			allowed, docErr := s.canReadDocument(ctx, actor, auth.world.ID, *card.ParentDocumentID)
			if docErr != nil {
				return CardPage{}, docErr
			}
			if !allowed {
				continue
			}
		}
		if hasCursor && !isAfterCursor(card, cursorNanos, cursorID) {
			continue
		}
		filtered = append(filtered, card)
	}

	page := CardPage{Items: make([]Card, 0, min(limit, len(filtered)))}
	if len(filtered) > limit {
		page.Items = append(page.Items, filtered[:limit]...)
		next := encodeCursor(filtered[limit-1])
		page.NextCursor = &next
	} else {
		page.Items = append(page.Items, filtered...)
	}
	return page, nil
}

// GetCard retrieves one visible active Card.
func (s *Service) GetCard(ctx context.Context, actor accounts.Principal, worldID, cardID string) (Card, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return Card{}, svcErr
	}
	if !validateUUID(cardID) {
		return Card{}, badRequest("invalid_card_id", "Card ID must be a valid UUID.")
	}
	card, svcErr := s.loadCard(ctx, auth.world.ID, cardID, true)
	if svcErr != nil {
		return Card{}, svcErr
	}
	if card.ParentDocumentID != nil {
		allowed, docErr := s.canReadDocument(ctx, actor, auth.world.ID, *card.ParentDocumentID)
		if docErr != nil {
			return Card{}, docErr
		}
		if !allowed {
			return Card{}, notFound("card_not_found", "Card was not found.")
		}
	}
	return cloneCard(card), nil
}

// UpdateCard applies a merge patch to mutable Card fields with optimistic concurrency.
func (s *Service) UpdateCard(ctx context.Context, actor accounts.Principal, worldID, cardID string, req UpdateCardRequest, ifMatch string) (Card, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return Card{}, svcErr
	}
	if !auth.canWriteCards() {
		return Card{}, forbidden("You do not have permission to update Cards in this World.")
	}
	if !validateUUID(cardID) {
		return Card{}, badRequest("invalid_card_id", "Card ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card")
	if svcErr != nil {
		return Card{}, svcErr
	}
	if req.Empty() {
		return Card{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "request",
			Message: "At least one mutable Card field must be provided.",
		}})
	}

	current, svcErr := s.loadCard(ctx, auth.world.ID, cardID, true)
	if svcErr != nil {
		return Card{}, svcErr
	}
	if current.ParentDocumentID != nil {
		allowed, docErr := s.canReadDocument(ctx, actor, auth.world.ID, *current.ParentDocumentID)
		if docErr != nil {
			return Card{}, docErr
		}
		if !allowed {
			return Card{}, notFound("card_not_found", "Card was not found.")
		}
		allowed, docErr = s.canWriteDocument(ctx, actor, auth.world.ID, *current.ParentDocumentID)
		if docErr != nil {
			return Card{}, docErr
		}
		if !allowed {
			return Card{}, forbidden("You do not have permission to update Cards in this document.")
		}
	}
	if !expected.matches(current.Version) {
		return Card{}, preconditionFailed("Card", current.Version)
	}

	updated := cloneCard(current)
	changed := make([]string, 0, 7)
	fieldErrors := make([]FieldError, 0)

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if message := validateCardName(name); message != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
		} else if name != updated.Name {
			updated.Name = name
			changed = append(changed, "name")
		}
	}
	if req.AliasesSet {
		aliases, aliasErrors := normalizeAliases(req.Aliases)
		fieldErrors = append(fieldErrors, aliasErrors...)
		if len(aliasErrors) == 0 && !stringSlicesEqual(aliases, updated.Aliases) {
			updated.Aliases = aliases
			changed = append(changed, "aliases")
		}
	}
	if req.AliasesSet || req.Name != nil {
		fieldErrors = append(fieldErrors, validateAliasName(updated.Aliases, updated.Name)...)
	}
	if req.ParentDocumentIDSet {
		if req.ParentDocumentID == nil {
			if updated.ParentDocumentID != nil {
				updated.ParentDocumentID = nil
				changed = append(changed, "parentDocumentId")
			}
		} else {
			normalized := normalizeID(*req.ParentDocumentID)
			if !validateUUID(normalized) {
				fieldErrors = append(fieldErrors, FieldError{Field: "parentDocumentId", Message: "Parent document ID must be a valid UUID."})
			} else {
				allowed, docErr := s.canWriteDocument(ctx, actor, auth.world.ID, normalized)
				if docErr != nil {
					return Card{}, docErr
				}
				if !allowed {
					return Card{}, forbidden("You do not have permission to use this parent document.")
				}
				if updated.ParentDocumentID == nil || normalizeID(*updated.ParentDocumentID) != normalized {
					updated.ParentDocumentID = &normalized
					changed = append(changed, "parentDocumentId")
				}
			}
		}
	}

	convertingToUntyped := req.TypeIDSet && req.TypeID == nil && current.TypeID != nil
	var effectiveType CardType
	typeLoaded := false
	typeChanged := false
	subtypeChanged := false

	if convertingToUntyped {
		conflictFields := make([]FieldError, 0)
		if !req.SubtypeIDSet || req.SubtypeID != nil {
			conflictFields = append(conflictFields, FieldError{
				Field:   "subtypeId",
				Message: "Converting a typed Card to untyped requires subtypeId to be null in the same request.",
			})
		}
		if len(current.Properties) > 0 && (!req.PropertiesSet || len(req.Properties) != 0) {
			conflictFields = append(conflictFields, FieldError{
				Field:   "properties",
				Message: "Converting a typed Card to untyped requires explicitly clearing properties with {} in the same request.",
			})
		}
		if len(conflictFields) > 0 {
			return Card{}, conflictWithFields(
				"invalid_type_transition",
				"Converting a typed Card to untyped requires an explicit atomic update setting typeId to null, subtypeId to null, and properties to {} when typed properties exist.",
				conflictFields,
			)
		}
		updated.TypeID = nil
		changed = append(changed, "typeId")
		if updated.SubtypeID != nil {
			updated.SubtypeID = nil
			changed = append(changed, "subtypeId")
		}
		if len(updated.Properties) > 0 {
			updated.Properties = map[string]any{}
			changed = append(changed, "properties")
		}
	} else {
		if updated.TypeID != nil {
			loaded, typeErr := s.resolveCardType(ctx, auth.world.ID, *updated.TypeID)
			if typeErr != nil && !errors.Is(typeErr, ErrCardTypeNotFound) {
				return Card{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
			}
			if typeErr == nil {
				effectiveType = loaded
				typeLoaded = true
			}
		}

		if req.TypeIDSet && req.TypeID != nil {
			typeID := normalizeID(*req.TypeID)
			sameType := current.TypeID != nil && normalizeID(*current.TypeID) == typeID
			if !validateUUID(typeID) {
				fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Type ID must be a valid UUID."})
			} else if !sameType {
				loaded, err := s.resolveCardType(ctx, auth.world.ID, typeID)
				if err != nil {
					if errors.Is(err, ErrCardTypeNotFound) {
						fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Card type must exist in this World."})
					} else {
						return Card{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
					}
				} else if loaded.Status != CardTypeStatusActive {
					fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Card type must be active."})
				} else {
					value := typeID
					updated.TypeID = &value
					typeChanged = true
					changed = append(changed, "typeId")
					effectiveType = loaded
					typeLoaded = true
				}
			} else if !typeLoaded && !req.PropertiesSet && !req.SubtypeIDSet {
				// Keep the existing card usable even if its legacy type record is
				// missing from a dependency that is not being edited.
				effectiveType = CardType{ID: typeID, WorldID: &auth.world.ID}
			}
		} else if updated.TypeID != nil && !typeLoaded && !req.PropertiesSet && !req.SubtypeIDSet {
			effectiveType = CardType{ID: normalizeID(*updated.TypeID), WorldID: &auth.world.ID}
		}

		if req.SubtypeIDSet {
			if req.SubtypeID == nil {
				if updated.SubtypeID != nil {
					if updated.TypeID != nil && (!typeLoaded || effectiveType.Status != CardTypeStatusActive) {
						fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Card type must be active to change the subtype."})
					} else {
						updated.SubtypeID = nil
						changed = append(changed, "subtypeId")
						subtypeChanged = true
					}
				}
			} else {
				normalized := normalizeID(*req.SubtypeID)
				if !validateUUID(normalized) {
					fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype ID must be a valid UUID."})
				} else if updated.TypeID == nil {
					fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype ID must be null for an untyped Card."})
				} else {
					sameAsCurrent := !typeChanged && updated.SubtypeID != nil && normalizeID(*updated.SubtypeID) == normalized
					if sameAsCurrent {
						// Retaining an existing archived subtype is allowed on unrelated edits.
					} else if !typeLoaded || effectiveType.Status != CardTypeStatusActive || !activeSubtypeOf(effectiveType, normalized) {
						fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype must be an active subtype of the selected Card type."})
					} else if updated.SubtypeID == nil || normalizeID(*updated.SubtypeID) != normalized {
						updated.SubtypeID = &normalized
						changed = append(changed, "subtypeId")
						subtypeChanged = true
					}
				}
			}
		} else if typeChanged {
			if updated.SubtypeID != nil && (!typeLoaded || !activeSubtypeOf(effectiveType, *updated.SubtypeID)) {
				updated.SubtypeID = nil
				changed = append(changed, "subtypeId")
				subtypeChanged = true
			}
		}
	}

	if req.CoverImageSet {
		if req.CoverImage == nil {
			if updated.CoverImage != nil {
				updated.CoverImage = nil
				changed = append(changed, "coverImage")
			}
		} else {
			candidate := cloneCoverImage(req.CoverImage)
			coverErrors := validateCoverImage(candidate)
			if len(coverErrors) == 0 {
				existingMediaID := ""
				if updated.CoverImage != nil {
					existingMediaID = normalizeID(updated.CoverImage.MediaID)
				}
				if normalizeID(candidate.MediaID) != existingMediaID || existingMediaID == "" {
					if message, mediaErr := s.validateMediaReference(ctx, actor, auth.world.ID, candidate.MediaID); mediaErr != nil {
						return Card{}, mediaErr
					} else if message != "" {
						coverErrors = append(coverErrors, FieldError{Field: "coverImage.mediaId", Message: message})
					}
				}
			}
			if len(coverErrors) > 0 {
				fieldErrors = append(fieldErrors, coverErrors...)
			} else if !reflect.DeepEqual(candidate, updated.CoverImage) {
				updated.CoverImage = candidate
				changed = append(changed, "coverImage")
			}
		}
	}

	if updated.TypeID == nil {
		if req.PropertiesSet && len(req.Properties) > 0 {
			fieldErrors = append(fieldErrors, FieldError{Field: "properties", Message: "Properties must be empty for an untyped Card."})
		} else if req.PropertiesSet && len(updated.Properties) > 0 {
			updated.Properties = map[string]any{}
			changed = append(changed, "properties")
		}
	} else if req.PropertiesSet || typeChanged || subtypeChanged {
		values := cloneProperties(updated.Properties)
		checkKeys := make(map[string]bool, len(values))
		for key := range values {
			// Existing references to soft-deleted Cards stay valid on unrelated
			// edits. Type changes revalidate the complete destination state.
			checkKeys[key] = typeChanged
		}
		var retained map[string]any
		if !typeChanged {
			// Unchanged historical values whose definitions are no longer
			// present may be retained without rewriting them, but they are
			// never valid as new or modified input.
			retained = current.Properties
		}
		if req.PropertiesSet {
			values = cloneProperties(req.Properties)
			checkKeys = make(map[string]bool, len(values))
			for key, value := range values {
				checkKeys[key] = true
				if !typeChanged {
					if previous, existed := current.Properties[key]; existed && propertyValuesEqual(value, previous) {
						checkKeys[key] = false
					}
				}
			}
		}
		normalized, propertyErrors, propertySvcErr := s.validateProperties(
			ctx, actor, auth.world.ID, effectiveType.PropertyDefinitions, values, checkKeys, retained,
		)
		if propertySvcErr != nil {
			return Card{}, propertySvcErr
		}
		if len(propertyErrors) > 0 {
			fieldErrors = append(fieldErrors, propertyErrors...)
		} else if !reflect.DeepEqual(normalized, updated.Properties) {
			updated.Properties = normalized
			changed = append(changed, "properties")
		}
	}

	if len(fieldErrors) > 0 {
		return Card{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if len(changed) == 0 {
		return cloneCard(current), nil
	}

	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	updated.UpdatedAt = now
	updated.UpdatedBy = actorID
	updated.Version = current.Version + 1
	audit := s.newAudit(ctx, actorID, auth.world.ID, "card", updated.ID, EventCardUpdated, changed, now)
	if err := s.repo.UpdateCard(ctx, updated, current.Version, audit); err != nil {
		if errors.Is(err, ErrCardVersionConflict) {
			if latest, getErr := s.repo.GetCard(ctx, auth.world.ID, updated.ID); getErr == nil {
				return Card{}, preconditionFailed("Card", latest.Version)
			}
		}
		if errors.Is(err, ErrCardNotFound) {
			return Card{}, notFound("card_not_found", "Card was not found.")
		}
		if errors.Is(err, documents.ErrParentDocumentUnavailable) {
			return Card{}, forbidden("You do not have permission to update Cards in this document.")
		}
		return Card{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:          EventCardUpdated,
		WorldID:       auth.world.ID,
		ActorID:       actorID,
		CardID:        updated.ID,
		Version:       updated.Version,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	})
	return cloneCard(updated), nil
}

// DeleteCard soft-deletes a Card without cascading references.
func (s *Service) DeleteCard(ctx context.Context, actor accounts.Principal, worldID, cardID, ifMatch string) *ServiceError {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return svcErr
	}
	if !auth.canWriteCards() {
		return forbidden("You do not have permission to delete Cards in this World.")
	}
	if !validateUUID(cardID) {
		return badRequest("invalid_card_id", "Card ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card")
	if svcErr != nil {
		return svcErr
	}
	current, svcErr := s.loadCard(ctx, auth.world.ID, cardID, false)
	if svcErr != nil {
		return svcErr
	}
	if current.ParentDocumentID != nil {
		allowed, docErr := s.canReadDocument(ctx, actor, auth.world.ID, *current.ParentDocumentID)
		if docErr != nil {
			return docErr
		}
		if !allowed {
			return notFound("card_not_found", "Card was not found.")
		}
		allowed, docErr = s.canWriteDocument(ctx, actor, auth.world.ID, *current.ParentDocumentID)
		if docErr != nil {
			return docErr
		}
		if !allowed {
			return forbidden("You do not have permission to delete this parent-document Card.")
		}
	}
	if current.Status == CardStatusDeleted {
		return nil
	}
	if !expected.matches(current.Version) {
		return preconditionFailed("Card", current.Version)
	}

	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	updated := cloneCard(current)
	updated.Status = CardStatusDeleted
	updated.DeletedAt = &now
	updated.UpdatedAt = now
	updated.UpdatedBy = actorID
	updated.Version = current.Version + 1
	changed := []string{"status", "deletedAt"}
	audit := s.newAudit(ctx, actorID, auth.world.ID, "card", updated.ID, EventCardDeleted, changed, now)
	if err := s.repo.UpdateCard(ctx, updated, current.Version, audit); err != nil {
		if errors.Is(err, ErrCardNotFound) {
			return notFound("card_not_found", "Card was not found.")
		}
		if errors.Is(err, ErrCardVersionConflict) {
			if latest, getErr := s.repo.GetCard(ctx, auth.world.ID, updated.ID); getErr == nil {
				return preconditionFailed("Card", latest.Version)
			}
		}
		if errors.Is(err, documents.ErrParentDocumentUnavailable) {
			return forbidden("You do not have permission to delete Cards in this document.")
		}
		return unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:          EventCardDeleted,
		WorldID:       auth.world.ID,
		ActorID:       actorID,
		CardID:        updated.ID,
		Version:       updated.Version,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	})
	return nil
}

type precondition struct {
	wildcard bool
	versions []int
}

func (p precondition) matches(version int) bool {
	if p.wildcard {
		return true
	}
	for _, candidate := range p.versions {
		if candidate == version {
			return true
		}
	}
	return false
}

func parseRequiredIfMatch(raw, resource string) (precondition, *ServiceError) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return precondition{}, preconditionRequired(resource)
	}
	result := precondition{versions: make([]int, 0, 1)}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.TrimPrefix(part, "W/")
		part = strings.TrimSpace(part)
		part = strings.Trim(part, "\"")
		if part == "*" {
			result.wildcard = true
			continue
		}
		version, err := strconv.Atoi(part)
		if err != nil || version < 1 {
			return precondition{}, badRequest("invalid_if_match", "If-Match header must contain a valid "+resource+" version ETag.")
		}
		result.versions = append(result.versions, version)
	}
	if !result.wildcard && len(result.versions) == 0 {
		return precondition{}, badRequest("invalid_if_match", "If-Match header must contain a valid "+resource+" version ETag.")
	}
	return result, nil
}

func encodeCursor(card Card) string {
	raw := strconv.FormatInt(card.UpdatedAt.UTC().UnixNano(), 10) + "|" + card.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(cursor string) (int64, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 2 {
		return 0, "", errors.New("invalid cursor")
	}
	nanos, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || !validateUUID(parts[1]) {
		return 0, "", errors.New("invalid cursor")
	}
	return nanos, normalizeID(parts[1]), nil
}

func isAfterCursor(card Card, cursorNanos int64, cursorID string) bool {
	nanos := card.UpdatedAt.UTC().UnixNano()
	if nanos != cursorNanos {
		return nanos < cursorNanos
	}
	return normalizeID(card.ID) > cursorID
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

func min(left, right int) int {
	if left < right {
		return left
	}
	return right
}
