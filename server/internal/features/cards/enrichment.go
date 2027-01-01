package cards

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
	"rossete/internal/platform/httpx"
)

// MutateContentBlock changes only the addressed block or collection order. Other
// blocks, including future schemas this server cannot edit, remain untouched.
func (s *Service) MutateContentBlock(ctx context.Context, actor accounts.Principal, worldID, cardID, blockID, method, ifMatch string, input ContentBlock, order []string) (Card, *ServiceError) {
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
	if blockID != "" && !validateUUID(blockID) {
		return Card{}, badRequest("invalid_block_id", "Block ID must be a valid UUID.")
	}
	expected, svcErr := parseRequiredIfMatch(ifMatch, "Card")
	if svcErr != nil {
		return Card{}, svcErr
	}
	current, svcErr := s.loadCard(ctx, auth.world.ID, cardID, true)
	if svcErr != nil {
		return Card{}, svcErr
	}
	if current.ParentDocumentID != nil {
		allowed, err := s.canReadDocument(ctx, actor, auth.world.ID, *current.ParentDocumentID)
		if err != nil {
			return Card{}, err
		}
		if !allowed {
			return Card{}, notFound("card_not_found", "Card was not found.")
		}
		allowed, err = s.canWriteDocument(ctx, actor, auth.world.ID, *current.ParentDocumentID)
		if err != nil {
			return Card{}, err
		}
		if !allowed {
			return Card{}, forbidden("You do not have permission to update Cards in this document.")
		}
	}
	if !expected.matches(current.Version) {
		return Card{}, preconditionFailed("Card", current.Version)
	}
	updated := cloneCard(current)
	index := -1
	for i, block := range updated.ContentBlocks {
		if block.ID == normalizeID(blockID) {
			index = i
			break
		}
	}
	switch method {
	case http.MethodPost, http.MethodPatch:
		if method == http.MethodPatch && index < 0 {
			return Card{}, notFound("block_not_found", "Content block was not found.")
		}
		if input.SchemaVersion != 1 {
			return Card{}, &ServiceError{Status: 422, Code: "unsupported_block_schema", Message: "Content block schema version is not supported.", FieldErrors: []FieldError{{Field: "schemaVersion", Message: "Only schema version 1 is supported."}}}
		}
		if _, ok := defaultBlockTypes[input.Type]; !ok {
			return Card{}, &ServiceError{Status: 422, Code: "unsupported_block_type", Message: "Content block type is not registered.", FieldErrors: []FieldError{{Field: "type", Message: "Content block type is not registered."}}}
		}
		existing := map[string]struct{}{}
		if index >= 0 {
			if updated.ContentBlocks[index].SchemaVersion != 1 {
				return Card{}, conflict("unsupported_block_schema", "This block uses an unsupported schema and cannot be overwritten.")
			}
			input.ID = updated.ContentBlocks[index].ID
			existing = collectContentBlockMediaIDs([]ContentBlock{updated.ContentBlocks[index]})
		} else {
			input.ID = s.newID()
		}
		validated, fields, err := s.validateContentBlocks(ctx, actor, auth.world.ID, []ContentBlock{input}, existing)
		if err != nil {
			return Card{}, err
		}
		if len(fields) > 0 {
			for i := range fields {
				fields[i].Field = strings.TrimPrefix(fields[i].Field, "contentBlocks[0].")
				if strings.Contains(fields[i].Message, "not available in this World") || strings.Contains(fields[i].Message, "active Card visible") {
					return Card{}, notFound("reference_not_found", "Referenced resource was not found.")
				}
			}
			err := validationError(422, fields)
			err.Code = "invalid_block_data"
			return Card{}, err
		}
		if index >= 0 {
			updated.ContentBlocks[index] = validated[0]
		} else {
			updated.ContentBlocks = append(updated.ContentBlocks, validated[0])
		}
	case http.MethodDelete:
		if index < 0 {
			return cloneCard(current), nil
		}
		updated.ContentBlocks = append(updated.ContentBlocks[:index], updated.ContentBlocks[index+1:]...)
	case http.MethodPut:
		invalid := func() (Card, *ServiceError) {
			return Card{}, &ServiceError{Status: 422, Code: "invalid_block_order", Message: "Order must contain every current block ID exactly once.", FieldErrors: []FieldError{{Field: "blockIds", Message: "Include every existing block ID exactly once."}}}
		}
		if len(order) != len(updated.ContentBlocks) {
			return invalid()
		}
		byID := make(map[string]ContentBlock, len(updated.ContentBlocks))
		for _, block := range updated.ContentBlocks {
			byID[block.ID] = block
		}
		reordered := make([]ContentBlock, 0, len(order))
		for _, id := range order {
			block, ok := byID[normalizeID(id)]
			if !ok {
				return invalid()
			}
			reordered = append(reordered, block)
			delete(byID, normalizeID(id))
		}
		updated.ContentBlocks = reordered
	}
	payload, err := json.Marshal(updated.ContentBlocks)
	if err != nil || len(payload) > 256*1024 || len(updated.ContentBlocks) > maxContentBlocks {
		return Card{}, validationError(422, []FieldError{{Field: "contentBlocks", Message: "A Card supports at most 100 blocks and 256 KiB of block data."}})
	}
	now := s.now().UTC()
	actorID := normalizeID(actor.AccountID)
	updated.Version++
	updated.UpdatedAt = now
	updated.UpdatedBy = actorID
	changed := []string{"contentBlocks"}
	if input.ID != "" {
		changed = append(changed, "contentBlocks."+input.ID)
	} else if blockID != "" {
		changed = append(changed, "contentBlocks."+normalizeID(blockID))
	}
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
	s.publish(ctx, Event{Type: EventCardUpdated, WorldID: auth.world.ID, ActorID: actorID, CardID: updated.ID, Version: updated.Version, ChangedFields: changed, CorrelationID: httpx.CorrelationID(ctx), OccurredAt: now})
	return cloneCard(updated), nil
}

func (h *Handler) mutateContentBlock(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	var input ContentBlock
	var order []string
	if r.Method != http.MethodDelete {
		object, ok := h.readObject(w, r)
		if !ok {
			return
		}
		fields := []FieldError{}
		if r.Method == http.MethodPut {
			if !h.rejectUnknownKeys(w, r, object, "blockIds") {
				return
			}
			raw, exists := object["blockIds"]
			if !exists {
				fields = append(fields, FieldError{Field: "blockIds", Message: "Block order is required."})
			} else {
				order, _ = parseStringArrayField(raw, "blockIds", &fields)
			}
		} else {
			if !h.rejectUnknownKeys(w, r, object, "type", "schemaVersion", "data") {
				return
			}
			for _, key := range []string{"type", "schemaVersion", "data"} {
				if _, exists := object[key]; !exists {
					fields = append(fields, FieldError{Field: key, Message: "Field is required."})
				}
			}
			if raw, exists := object["type"]; exists {
				input.Type, _ = parseStringField(raw, "type", &fields)
			}
			if raw, exists := object["schemaVersion"]; exists {
				input.SchemaVersion, _ = parseIntField(raw, "schemaVersion", &fields)
			}
			if raw, exists := object["data"]; exists {
				input.Data, _ = parsePropertiesObjectField(raw, "data", "Block data", &fields)
			}
		}
		if len(fields) > 0 {
			writeServiceError(w, r, h.logger, validationError(422, fields))
			return
		}
	}
	card, err := h.service.MutateContentBlock(r.Context(), actor, r.PathValue("worldId"), r.PathValue("cardId"), r.PathValue("blockId"), r.Method, r.Header.Get("If-Match"), input, order)
	if err != nil {
		writeServiceError(w, r, h.logger, err)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(card.Version))
	if r.Method == http.MethodDelete {
		w.WriteHeader(204)
		return
	}
	status := 200
	if r.Method == http.MethodPost {
		status = 201
	}
	httpx.WriteJSON(w, status, card)
}
