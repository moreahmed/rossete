package cards

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

// ListCardTypes returns active Card types available for Card editing.
func (s *Service) ListCardTypes(ctx context.Context, actor accounts.Principal, worldID string) ([]CardType, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return nil, svcErr
	}
	types, err := s.repo.ListCardTypes(ctx, auth.world.ID)
	if err != nil {
		return nil, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	active := make([]CardType, 0, len(types))
	for _, cardType := range types {
		if cardType.Status == CardTypeStatusActive {
			active = append(active, cloneCardType(cardType))
		}
	}
	return active, nil
}

// GetCardType retrieves one Card type in the World, including archived types.
func (s *Service) GetCardType(ctx context.Context, actor accounts.Principal, worldID, typeID string) (CardType, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardType{}, svcErr
	}
	if !validateUUID(typeID) {
		return CardType{}, badRequest("invalid_type_id", "Card type ID must be a valid UUID.")
	}
	cardType, err := s.repo.GetCardType(ctx, auth.world.ID, typeID)
	if err != nil {
		if errors.Is(err, ErrCardTypeNotFound) {
			return CardType{}, notFound("card_type_not_found", "Card type was not found.")
		}
		return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	return cloneCardType(cardType), nil
}

func (s *Service) normalizeSubtypeRequests(items []CardSubtypeRequest, existing []CardSubtype, allowExisting bool) ([]CardSubtype, []FieldError) {
	fields := make([]FieldError, 0)
	result := make([]CardSubtype, 0, len(items))
	if len(items) > maxSubtypes {
		fields = append(fields, FieldError{
			Field:   "subtypes",
			Message: "A Card type may define at most 100 subtypes.",
		})
		return result, fields
	}
	existingByID := make(map[string]CardSubtype, len(existing))
	for _, subtype := range existing {
		existingByID[normalizeID(subtype.ID)] = subtype
	}
	seenIDs := make(map[string]int, len(items))
	seenNames := make(map[string]int, len(items))
	for index, item := range items {
		prefix := "subtypes[" + itoa(index) + "]"
		name := strings.TrimSpace(item.Name)
		if name == "" {
			fields = append(fields, FieldError{Field: prefix + ".name", Message: "Subtype name is required."})
		} else if utf8.RuneCountInString(name) > maxSubtypeNameLength {
			fields = append(fields, FieldError{Field: prefix + ".name", Message: "Subtype name must be at most 120 characters."})
		} else {
			key := strings.ToLower(name)
			if previous, exists := seenNames[key]; exists {
				fields = append(fields, FieldError{Field: prefix + ".name", Message: "Subtype name duplicates subtypes[" + itoa(previous) + "]."})
			} else {
				seenNames[key] = index
			}
		}

		subtypeID := ""
		if item.ID != nil {
			if !allowExisting {
				fields = append(fields, FieldError{Field: prefix + ".id", Message: "Subtype IDs are assigned by the server."})
			} else {
				normalized := normalizeID(*item.ID)
				if !validateUUID(normalized) {
					fields = append(fields, FieldError{Field: prefix + ".id", Message: "Subtype ID must be a valid UUID."})
				} else if _, exists := existingByID[normalized]; !exists {
					fields = append(fields, FieldError{Field: prefix + ".id", Message: "Subtype does not exist on this Card type."})
				} else if previous, duplicate := seenIDs[normalized]; duplicate {
					fields = append(fields, FieldError{Field: prefix + ".id", Message: "Subtype ID duplicates subtypes[" + itoa(previous) + "].id."})
				} else {
					seenIDs[normalized] = index
					subtypeID = normalized
				}
			}
		} else if allowExisting {
			subtypeID = s.newID()
		}
		if subtypeID == "" {
			subtypeID = s.newID()
		}
		result = append(result, CardSubtype{ID: subtypeID, Name: name})
	}
	return result, fields
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}

// CreateCardType creates a World-scoped Card type with subtypes and property definitions.
func (s *Service) CreateCardType(ctx context.Context, actor accounts.Principal, worldID string, req CreateCardTypeRequest) (CardType, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardType{}, svcErr
	}
	if !auth.canManageTypes() {
		return CardType{}, forbidden("You do not have permission to manage Card types in this World.")
	}

	name := strings.TrimSpace(req.Name)
	fieldErrors := make([]FieldError, 0)
	if message := validateCardTypeName(name); message != "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
	}
	subtypes, subtypeErrors := s.normalizeSubtypeRequests(req.Subtypes, nil, false)
	fieldErrors = append(fieldErrors, subtypeErrors...)
	definitions, definitionErrors := validatePropertyDefinitions(req.PropertyDefinitions)
	fieldErrors = append(fieldErrors, definitionErrors...)
	if len(fieldErrors) > 0 {
		return CardType{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}

	cardType := CardType{
		ID:                  s.newID(),
		WorldID:             auth.world.ID,
		Name:                name,
		Subtypes:            subtypes,
		PropertyDefinitions: definitions,
		Status:              CardTypeStatusActive,
		Version:             1,
	}
	now := s.now().UTC()
	changed := []string{"name", "subtypes", "propertyDefinitions"}
	audit := s.newAudit(ctx, actor.AccountID, auth.world.ID, "card_type", cardType.ID, EventCardTypeCreated, changed, now)
	if err := s.repo.CreateCardType(ctx, cardType, audit); err != nil {
		if errors.Is(err, ErrCardTypeNameExists) {
			return CardType{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
				Field:   "name",
				Message: "A Card type with this name already exists in this World.",
			}})
		}
		return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:          EventCardTypeCreated,
		WorldID:       auth.world.ID,
		ActorID:       normalizeID(actor.AccountID),
		CardTypeID:    cardType.ID,
		Version:       cardType.Version,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	})
	return cloneCardType(cardType), nil
}

// UpdateCardType updates a Card type definition with optimistic concurrency.
func (s *Service) UpdateCardType(ctx context.Context, actor accounts.Principal, worldID, typeID string, req UpdateCardTypeRequest, ifMatch string) (CardType, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardType{}, svcErr
	}
	if !auth.canManageTypes() {
		return CardType{}, forbidden("You do not have permission to manage Card types in this World.")
	}
	if !validateUUID(typeID) {
		return CardType{}, badRequest("invalid_type_id", "Card type ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card type")
	if svcErr != nil {
		return CardType{}, svcErr
	}
	if req.Empty() {
		return CardType{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "request",
			Message: "At least one Card type field must be provided.",
		}})
	}

	current, err := s.repo.GetCardType(ctx, auth.world.ID, typeID)
	if err != nil {
		if errors.Is(err, ErrCardTypeNotFound) {
			return CardType{}, notFound("card_type_not_found", "Card type was not found.")
		}
		return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if current.Status == CardTypeStatusArchived {
		return CardType{}, conflict("invalid_state", "Archived Card types cannot be updated.")
	}
	if !expected.matches(current.Version) {
		return CardType{}, preconditionFailed("Card type", current.Version)
	}

	updated := cloneCardType(current)
	changed := make([]string, 0, 3)
	fieldErrors := make([]FieldError, 0)

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if message := validateCardTypeName(name); message != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
		} else if name != updated.Name {
			updated.Name = name
			changed = append(changed, "name")
		}
	}
	if req.SubtypesSet {
		subtypes, subtypeErrors := s.normalizeSubtypeRequests(req.Subtypes, current.Subtypes, true)
		if len(subtypeErrors) > 0 {
			fieldErrors = append(fieldErrors, subtypeErrors...)
		} else if !reflect.DeepEqual(subtypes, updated.Subtypes) {
			if conflictErr, err := s.validateSubtypeRemoval(ctx, auth.world.ID, typeID, current.Subtypes, subtypes); err != nil {
				return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
			} else if conflictErr != nil {
				return CardType{}, conflictErr
			}
			updated.Subtypes = subtypes
			changed = append(changed, "subtypes")
		}
	}
	if req.PropertyDefinitionsSet {
		definitions, definitionErrors := validatePropertyDefinitions(req.PropertyDefinitions)
		if len(definitionErrors) > 0 {
			fieldErrors = append(fieldErrors, definitionErrors...)
		} else {
			cards, listErr := s.repo.ListCardsByType(ctx, auth.world.ID, typeID)
			if listErr != nil {
				return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
			}
			affectedCards := make([]string, 0)
			affectedKeys := make(map[string]struct{})
			for _, card := range cards {
				_, propertyErrors, propertySvcErr := s.validateProperties(
					ctx, auth.world.ID, definitions, card.Properties, map[string]bool{},
				)
				if propertySvcErr != nil {
					return CardType{}, propertySvcErr
				}
				if len(propertyErrors) > 0 {
					affectedCards = append(affectedCards, card.ID)
					for _, propertyErr := range propertyErrors {
						key := strings.TrimPrefix(propertyErr.Field, "properties.")
						if key != "" {
							affectedKeys[key] = struct{}{}
						}
					}
				}
			}
			if len(affectedCards) > 0 {
				sort.Strings(affectedCards)
				keys := make([]string, 0, len(affectedKeys))
				for key := range affectedKeys {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				message := "Card type change would invalidate existing Cards. Affected Cards: " +
					strings.Join(affectedCards, ", ") + "; properties: " + strings.Join(keys, ", ") + "."
				return CardType{}, conflict("card_type_conflict", message)
			}
			if !reflect.DeepEqual(definitions, updated.PropertyDefinitions) {
				updated.PropertyDefinitions = definitions
				changed = append(changed, "propertyDefinitions")
			}
		}
	}
	if len(fieldErrors) > 0 {
		return CardType{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if len(changed) == 0 {
		return cloneCardType(current), nil
	}

	now := s.now().UTC()
	updated.Version = current.Version + 1
	audit := s.newAudit(ctx, actor.AccountID, auth.world.ID, "card_type", updated.ID, EventCardTypeUpdated, changed, now)
	if err := s.repo.UpdateCardType(ctx, updated, current.Version, audit); err != nil {
		switch {
		case errors.Is(err, ErrCardTypeNameExists):
			return CardType{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
				Field:   "name",
				Message: "A Card type with this name already exists in this World.",
			}})
		case errors.Is(err, ErrCardTypeVersionConflict):
			if latest, getErr := s.repo.GetCardType(ctx, auth.world.ID, updated.ID); getErr == nil {
				return CardType{}, preconditionFailed("Card type", latest.Version)
			}
		case errors.Is(err, ErrCardTypeNotFound):
			return CardType{}, notFound("card_type_not_found", "Card type was not found.")
		}
		return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:          EventCardTypeUpdated,
		WorldID:       auth.world.ID,
		ActorID:       normalizeID(actor.AccountID),
		CardTypeID:    updated.ID,
		Version:       updated.Version,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	})
	return cloneCardType(updated), nil
}

func (s *Service) validateSubtypeRemoval(ctx context.Context, worldID, typeID string, current, updated []CardSubtype) (*ServiceError, error) {
	retained := make(map[string]struct{}, len(updated))
	for _, subtype := range updated {
		retained[normalizeID(subtype.ID)] = struct{}{}
	}
	removed := make(map[string]struct{})
	removedIDs := make([]string, 0)
	for _, subtype := range current {
		id := normalizeID(subtype.ID)
		if _, exists := retained[id]; !exists {
			removed[id] = struct{}{}
			removedIDs = append(removedIDs, id)
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	cards, err := s.repo.ListCardsByType(ctx, worldID, typeID)
	if err != nil {
		return nil, err
	}
	affectedCards := make([]string, 0)
	for _, card := range cards {
		if card.SubtypeID == nil {
			continue
		}
		if _, exists := removed[normalizeID(*card.SubtypeID)]; exists {
			affectedCards = append(affectedCards, card.ID)
		}
	}
	if len(affectedCards) == 0 {
		return nil, nil
	}
	sort.Strings(affectedCards)
	sort.Strings(removedIDs)
	return conflict("card_type_conflict", "Card type change would invalidate existing Cards. Affected Cards: "+
		strings.Join(affectedCards, ", ")+"; subtypes: "+strings.Join(removedIDs, ", ")+"."), nil
}

// ArchiveCardType archives an unused Card type without rewriting existing Cards.
func (s *Service) ArchiveCardType(ctx context.Context, actor accounts.Principal, worldID, typeID, ifMatch string) *ServiceError {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return svcErr
	}
	if !auth.canManageTypes() {
		return forbidden("You do not have permission to manage Card types in this World.")
	}
	if !validateUUID(typeID) {
		return badRequest("invalid_type_id", "Card type ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card type")
	if svcErr != nil {
		return svcErr
	}
	current, err := s.repo.GetCardType(ctx, auth.world.ID, typeID)
	if err != nil {
		if errors.Is(err, ErrCardTypeNotFound) {
			return notFound("card_type_not_found", "Card type was not found.")
		}
		return unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if current.Status == CardTypeStatusArchived {
		return nil
	}
	if !expected.matches(current.Version) {
		return preconditionFailed("Card type", current.Version)
	}
	inUse, err := s.repo.ListCardsByType(ctx, auth.world.ID, typeID)
	if err != nil {
		return unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if len(inUse) > 0 {
		return conflict("card_type_in_use", "Card type cannot be archived while active Cards use it.")
	}

	now := s.now().UTC()
	updated := cloneCardType(current)
	updated.Status = CardTypeStatusArchived
	updated.Version = current.Version + 1
	changed := []string{"status"}
	audit := s.newAudit(ctx, actor.AccountID, auth.world.ID, "card_type", updated.ID, EventCardTypeArchived, changed, now)
	if err := s.repo.UpdateCardType(ctx, updated, current.Version, audit); err != nil {
		switch {
		case errors.Is(err, ErrCardTypeVersionConflict):
			if latest, getErr := s.repo.GetCardType(ctx, auth.world.ID, updated.ID); getErr == nil {
				return preconditionFailed("Card type", latest.Version)
			}
		case errors.Is(err, ErrCardTypeNotFound):
			return notFound("card_type_not_found", "Card type was not found.")
		}
		return unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:          EventCardTypeArchived,
		WorldID:       auth.world.ID,
		ActorID:       normalizeID(actor.AccountID),
		CardTypeID:    updated.ID,
		Version:       updated.Version,
		ChangedFields: changed,
		CorrelationID: httpx.CorrelationID(ctx),
		OccurredAt:    now,
	})
	return nil
}
