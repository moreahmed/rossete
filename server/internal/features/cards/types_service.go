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

// ListCardTypes returns active Card types and active subtypes available for
// new Card selection and filters. Archived definitions remain available from
// GetCardType for rendering existing Cards and administrative views.
func (s *Service) ListCardTypes(ctx context.Context, actor accounts.Principal, worldID string) ([]CardType, *ServiceError) {
	return s.listCardTypes(ctx, actor, worldID, false)
}

// ListCardTypesForManagement returns all active types and archived types for
// authorized type managers, including archived subtypes.
func (s *Service) ListCardTypesForManagement(ctx context.Context, actor accounts.Principal, worldID string) ([]CardType, *ServiceError) {
	return s.listCardTypes(ctx, actor, worldID, true)
}

func (s *Service) listCardTypes(ctx context.Context, actor accounts.Principal, worldID string, includeArchived bool) ([]CardType, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return nil, svcErr
	}
	includeArchived = includeArchived && auth.canManageTypes()
	types, err := s.repo.ListCardTypes(ctx, auth.world.ID)
	if err != nil {
		return nil, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	visible := make([]CardType, 0, len(types))
	for _, cardType := range types {
		if cardType.Status != CardTypeStatusActive && !includeArchived {
			continue
		}
		cloned := cloneCardType(cardType)
		if !includeArchived {
			activeSubtypes := make([]CardSubtype, 0, len(cloned.Subtypes))
			for _, subtype := range cloned.Subtypes {
				if normalizeSubtypeStatus(subtype.Status) == CardSubtypeStatusActive {
					activeSubtypes = append(activeSubtypes, subtype)
				}
			}
			cloned.Subtypes = activeSubtypes
		}
		visible = append(visible, cloned)
	}
	return visible, nil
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

// normalizeSubtypeRequests applies ROS-005 complete-active-set semantics.
// Listed entries become active (creating new IDs when omitted and reactivating
// archived IDs when supplied). Existing subtypes omitted from the list are
// archived and retained in the response; omitted archived subtypes stay
// archived. It returns validation errors (422) and duplicate active-name
// conflicts (409) separately so callers can report the right status.
func (s *Service) normalizeSubtypeRequests(items []CardSubtypeRequest, existing []CardSubtype, allowExisting bool) ([]CardSubtype, []FieldError, []FieldError) {
	validationFields := make([]FieldError, 0)
	conflictFields := make([]FieldError, 0)
	result := make([]CardSubtype, 0, len(items)+len(existing))
	if len(items) > maxSubtypes {
		validationFields = append(validationFields, FieldError{
			Field:   "subtypes",
			Message: "A Card type may define at most 100 subtypes.",
		})
		return result, validationFields, conflictFields
	}
	existingByID := make(map[string]CardSubtype, len(existing))
	for _, subtype := range existing {
		existingByID[normalizeID(subtype.ID)] = subtype
	}
	seenIDs := make(map[string]int, len(items))
	seenNames := make(map[string]int, len(items))
	usedExistingIDs := make(map[string]bool, len(items))
	for index, item := range items {
		prefix := "subtypes[" + itoa(index) + "]"
		name := strings.TrimSpace(item.Name)
		if name == "" {
			validationFields = append(validationFields, FieldError{Field: prefix + ".name", Message: "Subtype name is required."})
		} else if utf8.RuneCountInString(name) > maxSubtypeNameLength {
			validationFields = append(validationFields, FieldError{Field: prefix + ".name", Message: "Subtype name must be at most 120 characters."})
		} else {
			key := strings.ToLower(name)
			if previous, exists := seenNames[key]; exists {
				conflictFields = append(conflictFields, FieldError{
					Field:   prefix + ".name",
					Message: "Subtype name duplicates subtypes[" + itoa(previous) + "].name.",
				})
			} else {
				seenNames[key] = index
			}
		}

		subtypeID := ""
		if item.ID != nil {
			if !allowExisting {
				validationFields = append(validationFields, FieldError{Field: prefix + ".id", Message: "Subtype IDs are assigned by the server."})
			} else {
				normalized := normalizeID(*item.ID)
				if !validateUUID(normalized) {
					validationFields = append(validationFields, FieldError{Field: prefix + ".id", Message: "Subtype ID must be a valid UUID."})
				} else if _, exists := existingByID[normalized]; !exists {
					validationFields = append(validationFields, FieldError{Field: prefix + ".id", Message: "Subtype does not exist on this Card type."})
				} else if previous, duplicate := seenIDs[normalized]; duplicate {
					validationFields = append(validationFields, FieldError{Field: prefix + ".id", Message: "Subtype ID duplicates subtypes[" + itoa(previous) + "].id."})
				} else {
					seenIDs[normalized] = index
					usedExistingIDs[normalized] = true
					subtypeID = normalized
				}
			}
		} else {
			subtypeID = s.newID()
		}
		if subtypeID == "" {
			subtypeID = s.newID()
		}
		result = append(result, CardSubtype{
			ID:     subtypeID,
			Name:   name,
			Status: CardSubtypeStatusActive,
		})
	}
	if allowExisting {
		for _, subtype := range existing {
			id := normalizeID(subtype.ID)
			if usedExistingIDs[id] {
				continue
			}
			// Omitted active subtypes are archived; omitted archived subtypes
			// remain archived. Both stay in the aggregate with their stable ID.
			result = append(result, CardSubtype{
				ID:     id,
				Name:   subtype.Name,
				Status: CardSubtypeStatusArchived,
			})
		}
	}
	return result, validationFields, conflictFields
}

func subtypeSetsEqual(left, right []CardSubtype) bool {
	if len(left) != len(right) {
		return false
	}
	rightByID := make(map[string]CardSubtype, len(right))
	for _, subtype := range right {
		rightByID[normalizeID(subtype.ID)] = subtype
	}
	for _, subtype := range left {
		other, exists := rightByID[normalizeID(subtype.ID)]
		if !exists {
			return false
		}
		if subtype.Name != other.Name {
			return false
		}
		if normalizeSubtypeStatus(subtype.Status) != normalizeSubtypeStatus(other.Status) {
			return false
		}
	}
	return true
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
	subtypes, subtypeValidation, subtypeConflicts := s.normalizeSubtypeRequests(req.Subtypes, nil, false)
	fieldErrors = append(fieldErrors, subtypeValidation...)
	definitions, definitionErrors := validatePropertyDefinitions(req.PropertyDefinitions)
	fieldErrors = append(fieldErrors, definitionErrors...)
	if len(fieldErrors) > 0 {
		return CardType{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if len(subtypeConflicts) > 0 {
		return CardType{}, conflictWithFields("card_type_conflict", "Subtype names must be unique among active subtypes.", subtypeConflicts)
	}

	cardType := CardType{
		ID:                  s.newID(),
		WorldID:             &auth.world.ID,
		Scope:               CardTypeScopeWorld,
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
			return CardType{}, conflictWithFields("card_type_conflict", "A Card type with this name already exists in this World.", []FieldError{{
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
	if current.Scope == CardTypeScopeSystem {
		return CardType{}, systemCardTypeReadOnly()
	}
	if !expected.matches(current.Version) {
		return CardType{}, preconditionFailed("Card type", current.Version)
	}

	fieldErrors := make([]FieldError, 0)
	conflictFields := make([]FieldError, 0)

	candidateName := current.Name
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if message := validateCardTypeName(name); message != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
		} else {
			candidateName = name
		}
	}

	candidateStatus := current.Status
	statusReactivated := false
	if req.Status != nil {
		status := CardTypeStatus(strings.ToLower(strings.TrimSpace(string(*req.Status))))
		if status != CardTypeStatusActive {
			fieldErrors = append(fieldErrors, FieldError{Field: "status", Message: "Card type status can only be reactivated to active."})
		} else {
			candidateStatus = CardTypeStatusActive
			statusReactivated = current.Status == CardTypeStatusArchived
		}
	}

	candidateSubtypes := current.Subtypes
	if req.SubtypesSet {
		subtypes, subtypeValidation, subtypeConflicts := s.normalizeSubtypeRequests(req.Subtypes, current.Subtypes, true)
		fieldErrors = append(fieldErrors, subtypeValidation...)
		conflictFields = append(conflictFields, subtypeConflicts...)
		if len(subtypeValidation) == 0 && len(subtypeConflicts) == 0 {
			candidateSubtypes = subtypes
		}
	}

	candidateDefinitions := current.PropertyDefinitions
	if req.PropertyDefinitionsSet {
		definitions, definitionErrors := validatePropertyDefinitions(req.PropertyDefinitions)
		fieldErrors = append(fieldErrors, definitionErrors...)
		if len(definitionErrors) == 0 {
			candidateDefinitions = definitions
		}
	}

	if len(fieldErrors) > 0 {
		return CardType{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if len(conflictFields) > 0 {
		return CardType{}, conflictWithFields("card_type_conflict", "Subtype names must be unique among active subtypes.", conflictFields)
	}
	if current.Status == CardTypeStatusArchived && !statusReactivated {
		return CardType{}, conflict("invalid_state", "Archived Card types must be reactivated before editing.")
	}

	if req.PropertyDefinitionsSet {
		cards, listErr := s.repo.ListCardsByType(ctx, auth.world.ID, typeID)
		if listErr != nil {
			return CardType{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
		}
		knownKeys := make(map[string]struct{}, len(current.PropertyDefinitions))
		for _, definition := range current.PropertyDefinitions {
			knownKeys[definition.Key] = struct{}{}
		}
		affectedKeys := make(map[string]struct{})
		for _, card := range cards {
			// Historical unknown keys already persisted on a Card are retained
			// as archival data; only a definition update that newly invalidates
			// a stored value conflicts.
			retained := make(map[string]any)
			for key, value := range card.Properties {
				if _, known := knownKeys[key]; !known {
					retained[key] = value
				}
			}
			_, propertyErrors, propertySvcErr := s.validateProperties(
				ctx, actor, auth.world.ID, candidateDefinitions, card.Properties, map[string]bool{}, retained,
			)
			if propertySvcErr != nil {
				return CardType{}, propertySvcErr
			}
			for _, propertyErr := range propertyErrors {
				key := strings.TrimPrefix(propertyErr.Field, "properties.")
				if key != "" {
					affectedKeys[key] = struct{}{}
				}
			}
		}
		if len(affectedKeys) > 0 {
			keys := make([]string, 0, len(affectedKeys))
			for key := range affectedKeys {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			return CardType{}, conflict(
				"card_type_conflict",
				"Card type change would invalidate existing Card values for properties: "+strings.Join(keys, ", ")+".",
			)
		}
	}

	updated := cloneCardType(current)
	changed := make([]string, 0, 4)
	if candidateName != current.Name {
		updated.Name = candidateName
		changed = append(changed, "name")
	}
	if candidateStatus != current.Status {
		updated.Status = candidateStatus
		changed = append(changed, "status")
	}
	if req.SubtypesSet && !subtypeSetsEqual(candidateSubtypes, current.Subtypes) {
		updated.Subtypes = candidateSubtypes
		changed = append(changed, "subtypes")
	}
	if req.PropertyDefinitionsSet && !reflect.DeepEqual(candidateDefinitions, current.PropertyDefinitions) {
		updated.PropertyDefinitions = candidateDefinitions
		changed = append(changed, "propertyDefinitions")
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
			return CardType{}, conflictWithFields("card_type_conflict", "A Card type with this name already exists in this World.", []FieldError{{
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

// ArchiveCardType archives a Card type without rewriting existing Cards.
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
	if current.Scope == CardTypeScopeSystem {
		return systemCardTypeReadOnly()
	}
	if current.Status == CardTypeStatusArchived {
		return nil
	}
	if !expected.matches(current.Version) {
		return preconditionFailed("Card type", current.Version)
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
