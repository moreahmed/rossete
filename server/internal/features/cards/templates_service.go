package cards

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

// ListCardTemplates returns active World-scoped templates with optional type
// filtering. Archived templates are included only for authorized managers.
func (s *Service) ListCardTemplates(
	ctx context.Context,
	actor accounts.Principal,
	worldID, typeID string,
	includeArchived bool,
) ([]CardTemplate, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return nil, svcErr
	}
	filterTypeID := normalizeID(typeID)
	if typeID != "" && !validateUUID(filterTypeID) {
		return nil, badRequest("invalid_type_id", "Type ID must be a valid UUID.")
	}
	includeArchived = includeArchived && auth.canManageTypes()
	templates, err := s.repo.ListCardTemplates(ctx, CardTemplateListFilter{
		WorldID:         auth.world.ID,
		TypeID:          filterTypeID,
		IncludeArchived: includeArchived,
	})
	if err != nil {
		return nil, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	result := make([]CardTemplate, 0, len(templates))
	for _, template := range templates {
		result = append(result, cloneCardTemplate(template))
	}
	return result, nil
}

// GetCardTemplate returns one World-scoped template. Archived templates are
// visible only to authorized template managers.
func (s *Service) GetCardTemplate(ctx context.Context, actor accounts.Principal, worldID, templateID string) (CardTemplate, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardTemplate{}, svcErr
	}
	if !validateUUID(templateID) {
		return CardTemplate{}, badRequest("invalid_template_id", "Card template ID must be a valid UUID.")
	}
	template, err := s.repo.GetCardTemplate(ctx, auth.world.ID, normalizeID(templateID))
	if err != nil {
		if errors.Is(err, ErrCardTemplateNotFound) {
			return CardTemplate{}, notFound("card_template_not_found", "Card template was not found.")
		}
		return CardTemplate{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if template.Status != CardTemplateStatusActive && !auth.canManageTypes() {
		return CardTemplate{}, notFound("card_template_not_found", "Card template was not found.")
	}
	return cloneCardTemplate(template), nil
}

// CreateCardTemplate creates a reusable template scoped to one active Card type.
func (s *Service) CreateCardTemplate(
	ctx context.Context,
	actor accounts.Principal,
	worldID string,
	req CreateCardTemplateRequest,
) (CardTemplate, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardTemplate{}, svcErr
	}
	if !auth.canManageTypes() {
		return CardTemplate{}, forbidden("You do not have permission to manage Card templates in this World.")
	}

	fieldErrors := make([]FieldError, 0)
	name := strings.TrimSpace(req.Name)
	if message := validateCardTemplateName(name); message != "" {
		fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
	}

	typeID := normalizeID(req.TypeID)
	var cardType CardType
	typeLoaded := false
	if !validateUUID(typeID) {
		fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Type ID must be a valid UUID."})
	} else {
		loaded, err := s.resolveCardType(ctx, auth.world.ID, typeID)
		if err != nil {
			if errors.Is(err, ErrCardTypeNotFound) {
				fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Card type must exist in this World."})
			} else {
				return CardTemplate{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
			}
		} else if loaded.Status != CardTypeStatusActive {
			fieldErrors = append(fieldErrors, FieldError{Field: "typeId", Message: "Card type must be active."})
		} else {
			cardType = loaded
			typeLoaded = true
		}
	}

	var subtypeID *string
	if req.SubtypeID != nil {
		normalized := normalizeID(*req.SubtypeID)
		if !validateUUID(normalized) {
			fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype ID must be a valid UUID."})
		} else if typeLoaded && !activeSubtypeOf(cardType, normalized) {
			fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype must be an active subtype of the selected Card type."})
		} else {
			subtypeID = &normalized
		}
	}

	properties := map[string]any{}
	if req.PropertyValues != nil {
		properties = req.PropertyValues
	}
	if typeLoaded {
		normalized, propertyErrors, propertySvcErr := s.validateProperties(
			ctx, actor, auth.world.ID, cardType.PropertyDefinitions, properties, nil, nil,
		)
		if propertySvcErr != nil {
			return CardTemplate{}, propertySvcErr
		}
		fieldErrors = append(fieldErrors, templatePropertyFieldErrors(propertyErrors, "propertyValues")...)
		if len(propertyErrors) == 0 {
			properties = normalized
		}
	}

	blocks, blockErrors, blockSvcErr := s.validateContentBlocks(ctx, actor, auth.world.ID, req.ContentBlocks)
	if blockSvcErr != nil {
		return CardTemplate{}, blockSvcErr
	}
	fieldErrors = append(fieldErrors, blockErrors...)

	if len(fieldErrors) > 0 {
		return CardTemplate{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}

	now := s.now().UTC()
	template := CardTemplate{
		ID:             s.newID(),
		WorldID:        auth.world.ID,
		Name:           name,
		TypeID:         typeID,
		SubtypeID:      subtypeID,
		PropertyValues: properties,
		ContentBlocks:  blocks,
		Status:         CardTemplateStatusActive,
		CreatedAt:      now,
		UpdatedAt:      now,
		Version:        1,
	}
	changed := []string{"name", "typeId", "propertyValues", "contentBlocks"}
	if subtypeID != nil {
		changed = append(changed, "subtypeId")
	}
	audit := s.newAudit(ctx, actor.AccountID, auth.world.ID, "card_template", template.ID, EventCardTemplateCreated, changed, now)
	if err := s.repo.CreateCardTemplate(ctx, template, audit); err != nil {
		if errors.Is(err, ErrCardTemplateNameExists) {
			return CardTemplate{}, conflictWithFields("card_template_conflict", "A Card template with this name already exists for this Card type.", []FieldError{{
				Field:   "name",
				Message: "A Card template with this name already exists for this Card type.",
			}})
		}
		if errors.Is(err, ErrCardTypeNotFound) {
			return CardTemplate{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
				Field:   "typeId",
				Message: "Card type must exist in this World.",
			}})
		}
		return CardTemplate{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:           EventCardTemplateCreated,
		WorldID:        auth.world.ID,
		ActorID:        normalizeID(actor.AccountID),
		CardTemplateID: template.ID,
		Version:        template.Version,
		ChangedFields:  changed,
		CorrelationID:  httpx.CorrelationID(ctx),
		OccurredAt:     now,
	})
	return cloneCardTemplate(template), nil
}

func comparableStringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return normalizeID(*value)
}

// UpdateCardTemplate applies a merge-patch update with optimistic concurrency.
func (s *Service) UpdateCardTemplate(
	ctx context.Context,
	actor accounts.Principal,
	worldID, templateID string,
	req UpdateCardTemplateRequest,
	ifMatch string,
) (CardTemplate, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardTemplate{}, svcErr
	}
	if !auth.canManageTypes() {
		return CardTemplate{}, forbidden("You do not have permission to manage Card templates in this World.")
	}
	if !validateUUID(templateID) {
		return CardTemplate{}, badRequest("invalid_template_id", "Card template ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card template")
	if svcErr != nil {
		return CardTemplate{}, svcErr
	}
	if req.Empty() {
		return CardTemplate{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "request",
			Message: "At least one Card template field must be provided.",
		}})
	}

	current, err := s.repo.GetCardTemplate(ctx, auth.world.ID, normalizeID(templateID))
	if err != nil {
		if errors.Is(err, ErrCardTemplateNotFound) {
			return CardTemplate{}, notFound("card_template_not_found", "Card template was not found.")
		}
		return CardTemplate{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if !expected.matches(current.Version) {
		return CardTemplate{}, preconditionFailed("Card template", current.Version)
	}

	cardType, err := s.resolveCardType(ctx, auth.world.ID, current.TypeID)
	if err != nil {
		if errors.Is(err, ErrCardTypeNotFound) {
			return CardTemplate{}, conflict("invalid_state", "The Card type for this template is unavailable.")
		}
		return CardTemplate{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}

	fieldErrors := make([]FieldError, 0)

	candidateName := current.Name
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if message := validateCardTemplateName(name); message != "" {
			fieldErrors = append(fieldErrors, FieldError{Field: "name", Message: message})
		} else {
			candidateName = name
		}
	}

	candidateStatus := current.Status
	statusReactivated := false
	if req.Status != nil {
		status := CardTemplateStatus(strings.ToLower(strings.TrimSpace(string(*req.Status))))
		if status != CardTemplateStatusActive {
			fieldErrors = append(fieldErrors, FieldError{Field: "status", Message: "Card template status can only be reactivated to active."})
		} else {
			candidateStatus = CardTemplateStatusActive
			statusReactivated = current.Status == CardTemplateStatusArchived
		}
	}

	candidateSubtype := current.SubtypeID
	if req.SubtypeIDSet {
		if req.SubtypeID == nil {
			candidateSubtype = nil
		} else {
			normalized := normalizeID(*req.SubtypeID)
			if !validateUUID(normalized) {
				fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype ID must be a valid UUID."})
			} else if !activeSubtypeOf(cardType, normalized) {
				fieldErrors = append(fieldErrors, FieldError{Field: "subtypeId", Message: "Subtype must be an active subtype of the selected Card type."})
			} else {
				value := normalized
				candidateSubtype = &value
			}
		}
	}
	// Reactivation is allowed even when the retained subtype is archived so the
	// template can be managed and repaired; apply blocks archived subtypes.

	candidateProperties := current.PropertyValues
	if req.PropertyValuesSet {
		values := req.PropertyValues
		if values == nil {
			values = map[string]any{}
		}
		normalized, propertyErrors, propertySvcErr := s.validateProperties(
			ctx, actor, auth.world.ID, cardType.PropertyDefinitions, values, nil, nil,
		)
		if propertySvcErr != nil {
			return CardTemplate{}, propertySvcErr
		}
		fieldErrors = append(fieldErrors, templatePropertyFieldErrors(propertyErrors, "propertyValues")...)
		if len(propertyErrors) == 0 {
			candidateProperties = normalized
		}
	}

	candidateBlocks := current.ContentBlocks
	if req.ContentBlocksSet {
		normalized, blockErrors, blockSvcErr := s.validateContentBlocks(ctx, actor, auth.world.ID, req.ContentBlocks)
		if blockSvcErr != nil {
			return CardTemplate{}, blockSvcErr
		}
		fieldErrors = append(fieldErrors, blockErrors...)
		if len(blockErrors) == 0 {
			candidateBlocks = normalized
		}
	}

	if len(fieldErrors) > 0 {
		return CardTemplate{}, validationError(http.StatusUnprocessableEntity, fieldErrors)
	}
	if current.Status == CardTemplateStatusArchived && !statusReactivated {
		return CardTemplate{}, conflict("invalid_state", "Archived Card templates must be reactivated before editing.")
	}
	if statusReactivated && cardType.Status != CardTypeStatusActive {
		return CardTemplate{}, conflict("invalid_state", "Archived Card types must be reactivated before reactivating their templates.")
	}

	updated := cloneCardTemplate(current)
	changed := make([]string, 0, 5)
	if candidateName != current.Name {
		updated.Name = candidateName
		changed = append(changed, "name")
	}
	if candidateStatus != current.Status {
		updated.Status = candidateStatus
		changed = append(changed, "status")
	}
	if comparableStringPtrValue(candidateSubtype) != comparableStringPtrValue(current.SubtypeID) {
		updated.SubtypeID = cloneStringPtr(candidateSubtype)
		changed = append(changed, "subtypeId")
	} else if req.SubtypeIDSet {
		updated.SubtypeID = cloneStringPtr(candidateSubtype)
	}
	if req.PropertyValuesSet && !propertyValuesEqual(candidateProperties, current.PropertyValues) {
		updated.PropertyValues = candidateProperties
		changed = append(changed, "propertyValues")
	} else if req.PropertyValuesSet {
		updated.PropertyValues = cloneProperties(candidateProperties)
	}
	if req.ContentBlocksSet && !reflect.DeepEqual(candidateBlocks, current.ContentBlocks) {
		updated.ContentBlocks = cloneContentBlocks(candidateBlocks)
		changed = append(changed, "contentBlocks")
	} else if req.ContentBlocksSet {
		updated.ContentBlocks = cloneContentBlocks(candidateBlocks)
	}
	if len(changed) == 0 {
		return cloneCardTemplate(current), nil
	}

	now := s.now().UTC()
	updated.UpdatedAt = now
	updated.Version = current.Version + 1
	audit := s.newAudit(ctx, actor.AccountID, auth.world.ID, "card_template", updated.ID, EventCardTemplateUpdated, changed, now)
	if err := s.repo.UpdateCardTemplate(ctx, updated, current.Version, audit); err != nil {
		switch {
		case errors.Is(err, ErrCardTemplateNameExists):
			return CardTemplate{}, conflictWithFields("card_template_conflict", "A Card template with this name already exists for this Card type.", []FieldError{{
				Field:   "name",
				Message: "A Card template with this name already exists for this Card type.",
			}})
		case errors.Is(err, ErrCardTemplateVersionConflict):
			if latest, getErr := s.repo.GetCardTemplate(ctx, auth.world.ID, updated.ID); getErr == nil {
				return CardTemplate{}, preconditionFailed("Card template", latest.Version)
			}
		case errors.Is(err, ErrCardTemplateNotFound):
			return CardTemplate{}, notFound("card_template_not_found", "Card template was not found.")
		}
		return CardTemplate{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:           EventCardTemplateUpdated,
		WorldID:        auth.world.ID,
		ActorID:        normalizeID(actor.AccountID),
		CardTemplateID: updated.ID,
		Version:        updated.Version,
		ChangedFields:  changed,
		CorrelationID:  httpx.CorrelationID(ctx),
		OccurredAt:     now,
	})
	return cloneCardTemplate(updated), nil
}

// ArchiveCardTemplate archives a template while retaining its stable identity.
// Repeated archives are idempotent and do not create new audit entries.
func (s *Service) ArchiveCardTemplate(
	ctx context.Context,
	actor accounts.Principal,
	worldID, templateID, ifMatch string,
) *ServiceError {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return svcErr
	}
	if !auth.canManageTypes() {
		return forbidden("You do not have permission to manage Card templates in this World.")
	}
	if !validateUUID(templateID) {
		return badRequest("invalid_template_id", "Card template ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card template")
	if svcErr != nil {
		return svcErr
	}
	current, err := s.repo.GetCardTemplate(ctx, auth.world.ID, normalizeID(templateID))
	if err != nil {
		if errors.Is(err, ErrCardTemplateNotFound) {
			return notFound("card_template_not_found", "Card template was not found.")
		}
		return unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if current.Status == CardTemplateStatusArchived {
		return nil
	}
	if !expected.matches(current.Version) {
		return preconditionFailed("Card template", current.Version)
	}

	now := s.now().UTC()
	updated := cloneCardTemplate(current)
	updated.Status = CardTemplateStatusArchived
	updated.UpdatedAt = now
	updated.Version = current.Version + 1
	changed := []string{"status"}
	audit := s.newAudit(ctx, actor.AccountID, auth.world.ID, "card_template", updated.ID, EventCardTemplateArchived, changed, now)
	if err := s.repo.UpdateCardTemplate(ctx, updated, current.Version, audit); err != nil {
		switch {
		case errors.Is(err, ErrCardTemplateVersionConflict):
			if latest, getErr := s.repo.GetCardTemplate(ctx, auth.world.ID, updated.ID); getErr == nil {
				return preconditionFailed("Card template", latest.Version)
			}
		case errors.Is(err, ErrCardTemplateNotFound):
			return notFound("card_template_not_found", "Card template was not found.")
		}
		return unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	s.publish(ctx, Event{
		Type:           EventCardTemplateArchived,
		WorldID:        auth.world.ID,
		ActorID:        normalizeID(actor.AccountID),
		CardTemplateID: updated.ID,
		Version:        updated.Version,
		ChangedFields:  changed,
		CorrelationID:  httpx.CorrelationID(ctx),
		OccurredAt:     now,
	})
	return nil
}

// ApplyCardTemplate revalidates a template against current server state and
// returns a normalized draft seed. It never creates a Card.
func (s *Service) ApplyCardTemplate(
	ctx context.Context,
	actor accounts.Principal,
	worldID, templateID string,
) (CardTemplateApplyResult, *ServiceError) {
	auth, svcErr := s.authorizeWorld(ctx, actor, worldID)
	if svcErr != nil {
		return CardTemplateApplyResult{}, svcErr
	}
	if !auth.canWriteCards() {
		return CardTemplateApplyResult{}, forbidden("You do not have permission to apply Card templates in this World.")
	}
	if !validateUUID(templateID) {
		return CardTemplateApplyResult{}, badRequest("invalid_template_id", "Card template ID must be a valid UUID.")
	}
	template, err := s.repo.GetCardTemplate(ctx, auth.world.ID, normalizeID(templateID))
	if err != nil {
		if errors.Is(err, ErrCardTemplateNotFound) {
			return CardTemplateApplyResult{}, notFound("card_template_not_found", "Card template was not found.")
		}
		return CardTemplateApplyResult{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if template.Status != CardTemplateStatusActive {
		return CardTemplateApplyResult{}, conflict("invalid_state", "Archived Card templates cannot be applied. Reactivate the template first.")
	}
	cardType, err := s.resolveCardType(ctx, auth.world.ID, template.TypeID)
	if err != nil {
		if errors.Is(err, ErrCardTypeNotFound) {
			return CardTemplateApplyResult{}, conflict("invalid_state", "The Card type for this template is unavailable.")
		}
		return CardTemplateApplyResult{}, unavailable("Card service is temporarily unavailable. Try again shortly.")
	}
	if cardType.Status != CardTypeStatusActive {
		return CardTemplateApplyResult{}, conflict("invalid_state", "Card templates for archived Card types cannot be applied.")
	}
	if template.SubtypeID != nil && !activeSubtypeOf(cardType, *template.SubtypeID) {
		return CardTemplateApplyResult{}, conflict("invalid_state", "Card template subtype is archived or unavailable. Choose another subtype or update the template.")
	}

	values := template.PropertyValues
	if values == nil {
		values = map[string]any{}
	}
	properties, propertyErrors, propertySvcErr := s.validateProperties(
		ctx, actor, auth.world.ID, cardType.PropertyDefinitions, values, nil, nil,
	)
	if propertySvcErr != nil {
		return CardTemplateApplyResult{}, propertySvcErr
	}
	if len(propertyErrors) > 0 {
		return CardTemplateApplyResult{}, validationError(
			http.StatusUnprocessableEntity,
			templatePropertyFieldErrors(propertyErrors, "propertyValues"),
		)
	}
	blocks, blockErrors, blockSvcErr := s.validateContentBlocks(ctx, actor, auth.world.ID, template.ContentBlocks)
	if blockSvcErr != nil {
		return CardTemplateApplyResult{}, blockSvcErr
	}
	if len(blockErrors) > 0 {
		return CardTemplateApplyResult{}, validationError(http.StatusUnprocessableEntity, blockErrors)
	}
	return CardTemplateApplyResult{
		TemplateID:      template.ID,
		TemplateVersion: template.Version,
		TypeID:          normalizeID(template.TypeID),
		SubtypeID:       cloneStringPtr(template.SubtypeID),
		Properties:      properties,
		ContentBlocks:   blocks,
	}, nil
}

func templatePropertyFieldErrors(fields []FieldError, prefix string) []FieldError {
	if len(fields) == 0 {
		return fields
	}
	result := make([]FieldError, len(fields))
	for index, field := range fields {
		switch {
		case field.Field == "properties":
			field.Field = prefix
		case strings.HasPrefix(field.Field, "properties."):
			field.Field = prefix + strings.TrimPrefix(field.Field, "properties")
		}
		result[index] = field
	}
	return result
}
