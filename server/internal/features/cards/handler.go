package cards

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

type Handler struct {
	service *Service
	auth    accounts.Authenticator
	logger  *log.Logger
}

func NewHandler(service *Service, auth accounts.Authenticator, logger *log.Logger) *Handler {
	if logger == nil {
		logger = log.Default()
	}
	return &Handler{service: service, auth: auth, logger: logger}
}

// Register wires all Card and Card-type endpoints onto mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/cards", h.withAuthenticated(h.listCards))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/cards", h.withAuthenticated(h.createCard))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/cards/{cardId}", h.withAuthenticated(h.getCard))
	mux.HandleFunc("PATCH /api/v1/worlds/{worldId}/cards/{cardId}", h.withAuthenticated(h.updateCard))
	mux.HandleFunc("DELETE /api/v1/worlds/{worldId}/cards/{cardId}", h.withAuthenticated(h.deleteCard))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/cards/{cardId}/content-blocks", h.withAuthenticated(h.mutateContentBlock))
	mux.HandleFunc("PATCH /api/v1/worlds/{worldId}/cards/{cardId}/content-blocks/{blockId}", h.withAuthenticated(h.mutateContentBlock))
	mux.HandleFunc("DELETE /api/v1/worlds/{worldId}/cards/{cardId}/content-blocks/{blockId}", h.withAuthenticated(h.mutateContentBlock))
	mux.HandleFunc("PUT /api/v1/worlds/{worldId}/cards/{cardId}/content-block-order", h.withAuthenticated(h.mutateContentBlock))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/card-types", h.withAuthenticated(h.listCardTypes))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/card-types", h.withAuthenticated(h.createCardType))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/card-types/{typeId}", h.withAuthenticated(h.getCardType))
	mux.HandleFunc("PATCH /api/v1/worlds/{worldId}/card-types/{typeId}", h.withAuthenticated(h.updateCardType))
	mux.HandleFunc("DELETE /api/v1/worlds/{worldId}/card-types/{typeId}", h.withAuthenticated(h.archiveCardType))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/card-templates", h.withAuthenticated(h.listCardTemplates))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/card-templates", h.withAuthenticated(h.createCardTemplate))
	mux.HandleFunc("GET /api/v1/worlds/{worldId}/card-templates/{templateId}", h.withAuthenticated(h.getCardTemplate))
	mux.HandleFunc("PATCH /api/v1/worlds/{worldId}/card-templates/{templateId}", h.withAuthenticated(h.updateCardTemplate))
	mux.HandleFunc("DELETE /api/v1/worlds/{worldId}/card-templates/{templateId}", h.withAuthenticated(h.archiveCardTemplate))
	mux.HandleFunc("POST /api/v1/worlds/{worldId}/card-templates/{templateId}/apply", h.withAuthenticated(h.applyCardTemplate))
	mux.HandleFunc("GET /api/v1/system/card-templates", h.withAuthenticated(h.listSystemCardTemplates))
	mux.HandleFunc("POST /api/v1/system/card-templates/{templateId}/apply", h.withAuthenticated(h.applySystemCardTemplate))
}

type actorHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Principal)

func (h *Handler) authenticateRequest(w http.ResponseWriter, r *http.Request) (accounts.Principal, bool) {
	token, ok := bearerToken(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required."))
		return accounts.Principal{}, false
	}
	actor, err := h.auth.Authenticate(r.Context(), token)
	if err != nil {
		if errors.Is(err, accounts.ErrUnauthenticated) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
			return accounts.Principal{}, false
		}
		writeServiceError(w, r, h.logger, unavailable("Authentication service is temporarily unavailable."))
		return accounts.Principal{}, false
	}
	if actor.AccountID == "" || (actor.Status != "" && actor.Status != accounts.StatusActive) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeServiceError(w, r, h.logger, unauthorized("Authentication required or account is inactive."))
		return accounts.Principal{}, false
	}
	return actor, true
}

func (h *Handler) withAuthenticated(next actorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.authenticateRequest(w, r)
		if !ok {
			return
		}
		next(w, r, actor)
	}
}

func (h *Handler) setCapabilityHeaders(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	capabilities, svcErr := h.service.Capabilities(r.Context(), actor, r.PathValue("worldId"))
	if svcErr != nil {
		return
	}
	w.Header().Set("X-Rossete-Can-Create-Cards", strconv.FormatBool(capabilities.CanCreate))
	w.Header().Set("X-Rossete-Can-Update-Cards", strconv.FormatBool(capabilities.CanUpdate))
	w.Header().Set("X-Rossete-Can-Delete-Cards", strconv.FormatBool(capabilities.CanDelete))
	w.Header().Set("X-Rossete-Can-Manage-Card-Types", strconv.FormatBool(capabilities.CanManageTypes))
}

func bearerToken(r *http.Request) (string, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", false
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}

func (h *Handler) listCards(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	values := r.URL.Query()
	req := ListCardsRequest{
		Query:            values.Get("query"),
		TypeID:           values.Get("typeId"),
		ParentDocumentID: values.Get("parentDocumentId"),
		Cursor:           values.Get("cursor"),
	}
	if values.Has("limit") && values.Get("limit") != "" {
		limit, err := strconv.Atoi(values.Get("limit"))
		if err != nil || limit < 1 || limit > pageMaximumLimit {
			writeServiceError(w, r, h.logger, validationError(http.StatusBadRequest, []FieldError{{
				Field:   "limit",
				Message: "Limit must be an integer between 1 and 100.",
			}}))
			return
		}
		req.Limit = limit
	}
	page, svcErr := h.service.ListCards(r.Context(), actor, r.PathValue("worldId"), req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) readObject(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if err := httpx.DecodeJSONStrict(w, r, &object); err != nil || object == nil {
		writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body must be a valid JSON object with no unknown fields."))
		return nil, false
	}
	return object, true
}

func (h *Handler) rejectUnknownKeys(w http.ResponseWriter, r *http.Request, object map[string]json.RawMessage, allowed ...string) bool {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = struct{}{}
	}
	unknown := make([]string, 0)
	for key := range object {
		if _, ok := allowedSet[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return true
	}
	sort.Strings(unknown)
	writeServiceError(w, r, h.logger, badRequest("invalid_request", "Request body contains an unknown field: "+unknown[0]+"."))
	return false
}

func (h *Handler) createCard(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	object, ok := h.readObject(w, r)
	if !ok {
		return
	}
	if !h.rejectUnknownKeys(w, r, object, "name", "aliases", "typeId", "subtypeId", "parentDocumentId", "coverImage", "properties", "contentBlocks") {
		return
	}
	req := CreateCardRequest{
		Aliases:       []string{},
		Properties:    map[string]any{},
		ContentBlocks: []ContentBlock{},
	}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		if value, ok := parseStringField(raw, "name", &fieldErrors); ok {
			req.Name = value
		}
	}
	if raw, exists := object["aliases"]; exists {
		if value, ok := parseStringArrayField(raw, "aliases", &fieldErrors); ok {
			req.Aliases = value
		}
	}
	if raw, exists := object["typeId"]; exists {
		if value, ok := parseNullableStringField(raw, "typeId", &fieldErrors); ok {
			req.TypeID = value
		}
	}
	if raw, exists := object["subtypeId"]; exists {
		if value, ok := parseNullableStringField(raw, "subtypeId", &fieldErrors); ok {
			req.SubtypeID = value
		}
	}
	if raw, exists := object["parentDocumentId"]; exists {
		if value, ok := parseNullableStringField(raw, "parentDocumentId", &fieldErrors); ok {
			req.ParentDocumentID = value
		}
	}
	if raw, exists := object["coverImage"]; exists {
		if value, ok := parseCoverImageField(raw, "coverImage", &fieldErrors); ok {
			req.CoverImage = value
		}
	}
	if raw, exists := object["properties"]; exists {
		if value, ok := parsePropertiesField(raw, &fieldErrors); ok {
			req.Properties = value
		}
	}
	if raw, exists := object["contentBlocks"]; exists {
		if value, ok := parseContentBlocksField(raw, &fieldErrors); ok {
			req.ContentBlocks = value
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	card, svcErr := h.service.CreateCard(
		r.Context(), actor, r.PathValue("worldId"), req, r.Header.Get("Idempotency-Key"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(card.Version))
	w.Header().Set("Location", "/api/v1/worlds/"+card.WorldID+"/cards/"+card.ID)
	httpx.WriteJSON(w, http.StatusCreated, card)
}

func (h *Handler) getCard(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	card, svcErr := h.service.GetCard(r.Context(), actor, r.PathValue("worldId"), r.PathValue("cardId"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	// A World editor can still have read-only access to this Card's document.
	// Resolve the existing hint against the actual Card and fail closed when
	// document authorization is unavailable.
	_, writeErr := h.service.AuthorizeRelationshipCard(r.Context(), actor, card.WorldID, card.ID, true)
	w.Header().Set("X-Rossete-Can-Update-Cards", strconv.FormatBool(writeErr == nil))
	w.Header().Set("ETag", etag(card.Version))
	httpx.WriteJSON(w, http.StatusOK, card)
}

func (h *Handler) updateCard(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	object, ok := h.readObject(w, r)
	if !ok {
		return
	}
	if !h.rejectUnknownKeys(w, r, object, "name", "aliases", "typeId", "subtypeId", "parentDocumentId", "coverImage", "properties") {
		return
	}
	req := UpdateCardRequest{}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		if value, ok := parseStringField(raw, "name", &fieldErrors); ok {
			req.Name = &value
		}
	}
	if raw, exists := object["aliases"]; exists {
		if value, ok := parseStringArrayField(raw, "aliases", &fieldErrors); ok {
			req.Aliases = value
			req.AliasesSet = true
		} else {
			req.AliasesSet = true
		}
	}
	if raw, exists := object["typeId"]; exists {
		req.TypeIDSet = true
		if value, ok := parseNullableStringField(raw, "typeId", &fieldErrors); ok {
			req.TypeID = value
		}
	}
	if raw, exists := object["subtypeId"]; exists {
		req.SubtypeIDSet = true
		if value, ok := parseNullableStringField(raw, "subtypeId", &fieldErrors); ok {
			req.SubtypeID = value
		}
	}
	if raw, exists := object["parentDocumentId"]; exists {
		req.ParentDocumentIDSet = true
		if value, ok := parseNullableStringField(raw, "parentDocumentId", &fieldErrors); ok {
			req.ParentDocumentID = value
		}
	}
	if raw, exists := object["coverImage"]; exists {
		req.CoverImageSet = true
		if value, ok := parseCoverImageField(raw, "coverImage", &fieldErrors); ok {
			req.CoverImage = value
		}
	}
	if raw, exists := object["properties"]; exists {
		req.PropertiesSet = true
		if value, ok := parsePropertiesField(raw, &fieldErrors); ok {
			req.Properties = value
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	card, svcErr := h.service.UpdateCard(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("cardId"), req, r.Header.Get("If-Match"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(card.Version))
	httpx.WriteJSON(w, http.StatusOK, card)
}

func (h *Handler) deleteCard(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := h.service.DeleteCard(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("cardId"), r.Header.Get("If-Match"),
	); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.WriteHeader(http.StatusNoContent)
}

type cardTypeListResponse struct {
	Items []CardType `json:"items"`
}

func (h *Handler) listCardTypes(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	var items []CardType
	var svcErr *ServiceError
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("includeArchived")), "true") {
		items, svcErr = h.service.ListCardTypesForManagement(r.Context(), actor, r.PathValue("worldId"))
	} else {
		items, svcErr = h.service.ListCardTypes(r.Context(), actor, r.PathValue("worldId"))
	}
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	if items == nil {
		items = []CardType{}
	}
	h.setCapabilityHeaders(w, r, actor)
	httpx.WriteJSON(w, http.StatusOK, cardTypeListResponse{Items: items})
}

func (h *Handler) createCardType(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	object, ok := h.readObject(w, r)
	if !ok {
		return
	}
	if !h.rejectUnknownKeys(w, r, object, "name", "subtypes", "propertyDefinitions") {
		return
	}
	req := CreateCardTypeRequest{
		Subtypes:            []CardSubtypeRequest{},
		PropertyDefinitions: []CardPropertyDefinition{},
	}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		if value, ok := parseStringField(raw, "name", &fieldErrors); ok {
			req.Name = value
		}
	}
	if raw, exists := object["subtypes"]; exists {
		if value, ok := parseSubtypeRequests(raw, "subtypes", &fieldErrors); ok {
			req.Subtypes = value
		}
	}
	if raw, exists := object["propertyDefinitions"]; exists {
		if value, ok := parsePropertyDefinitionList(raw, "propertyDefinitions", &fieldErrors); ok {
			req.PropertyDefinitions = value
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	cardType, svcErr := h.service.CreateCardType(r.Context(), actor, r.PathValue("worldId"), req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(cardType.Version))
	w.Header().Set("Location", "/api/v1/worlds/"+*cardType.WorldID+"/card-types/"+cardType.ID)
	httpx.WriteJSON(w, http.StatusCreated, cardType)
}

func (h *Handler) getCardType(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	cardType, svcErr := h.service.GetCardType(r.Context(), actor, r.PathValue("worldId"), r.PathValue("typeId"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(cardType.Version))
	httpx.WriteJSON(w, http.StatusOK, cardType)
}

func (h *Handler) updateCardType(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	object, ok := h.readObject(w, r)
	if !ok {
		return
	}
	if !h.rejectUnknownKeys(w, r, object, "name", "status", "subtypes", "propertyDefinitions") {
		return
	}
	req := UpdateCardTypeRequest{}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		if value, ok := parseStringField(raw, "name", &fieldErrors); ok {
			req.Name = &value
		}
	}
	if raw, exists := object["status"]; exists {
		if value, ok := parseStringField(raw, "status", &fieldErrors); ok {
			status := CardTypeStatus(value)
			req.Status = &status
		}
	}
	if raw, exists := object["subtypes"]; exists {
		req.SubtypesSet = true
		if value, ok := parseSubtypeRequests(raw, "subtypes", &fieldErrors); ok {
			req.Subtypes = value
		}
	}
	if raw, exists := object["propertyDefinitions"]; exists {
		req.PropertyDefinitionsSet = true
		if value, ok := parsePropertyDefinitionList(raw, "propertyDefinitions", &fieldErrors); ok {
			req.PropertyDefinitions = value
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	cardType, svcErr := h.service.UpdateCardType(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("typeId"), req, r.Header.Get("If-Match"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(cardType.Version))
	httpx.WriteJSON(w, http.StatusOK, cardType)
}

func (h *Handler) archiveCardType(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := h.service.ArchiveCardType(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("typeId"), r.Header.Get("If-Match"),
	); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.WriteHeader(http.StatusNoContent)
}

type cardTemplateListResponse struct {
	Items []CardTemplate `json:"items"`
}

func (h *Handler) listCardTemplates(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	includeArchived := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("includeArchived")), "true")
	items, svcErr := h.service.ListCardTemplates(
		r.Context(), actor, r.PathValue("worldId"), r.URL.Query().Get("typeId"), includeArchived,
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	if items == nil {
		items = []CardTemplate{}
	}
	h.setCapabilityHeaders(w, r, actor)
	httpx.WriteJSON(w, http.StatusOK, cardTemplateListResponse{Items: items})
}

func (h *Handler) createCardTemplate(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	object, ok := h.readObject(w, r)
	if !ok {
		return
	}
	if !h.rejectUnknownKeys(w, r, object, "name", "typeId", "subtypeId", "sourceSystemTemplateId", "propertyValues", "contentBlocks") {
		return
	}
	req := CreateCardTemplateRequest{
		PropertyValues: map[string]any{},
		ContentBlocks:  []ContentBlock{},
	}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		if value, ok := parseStringField(raw, "name", &fieldErrors); ok {
			req.Name = value
		}
	}
	if raw, exists := object["typeId"]; exists {
		req.TypeIDSet = true
		if value, ok := parseNullableStringField(raw, "typeId", &fieldErrors); ok {
			req.TypeID = value
		}
	}
	if raw, exists := object["subtypeId"]; exists {
		req.SubtypeIDSet = true
		if value, ok := parseNullableStringField(raw, "subtypeId", &fieldErrors); ok {
			req.SubtypeID = value
		}
	}
	if raw, exists := object["sourceSystemTemplateId"]; exists {
		if value, ok := parseStringField(raw, "sourceSystemTemplateId", &fieldErrors); ok {
			req.SourceSystemTemplateID = &value
		}
	}
	if raw, exists := object["propertyValues"]; exists {
		req.PropertyValuesSet = true
		if value, ok := parsePropertiesObjectField(raw, "propertyValues", "Property values", &fieldErrors); ok {
			req.PropertyValues = value
		}
	}
	if raw, exists := object["contentBlocks"]; exists {
		req.ContentBlocksSet = true
		if value, ok := parseContentBlocksField(raw, &fieldErrors); ok {
			req.ContentBlocks = value
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	template, svcErr := h.service.CreateCardTemplate(r.Context(), actor, r.PathValue("worldId"), req)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(template.Version))
	w.Header().Set("Location", "/api/v1/worlds/"+template.WorldID+"/card-templates/"+template.ID)
	httpx.WriteJSON(w, http.StatusCreated, template)
}

func (h *Handler) getCardTemplate(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	template, svcErr := h.service.GetCardTemplate(r.Context(), actor, r.PathValue("worldId"), r.PathValue("templateId"))
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(template.Version))
	httpx.WriteJSON(w, http.StatusOK, template)
}

func (h *Handler) updateCardTemplate(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	object, ok := h.readObject(w, r)
	if !ok {
		return
	}
	if !h.rejectUnknownKeys(w, r, object, "name", "status", "subtypeId", "propertyValues", "contentBlocks") {
		return
	}
	req := UpdateCardTemplateRequest{}
	fieldErrors := make([]FieldError, 0)
	if raw, exists := object["name"]; exists {
		if value, ok := parseStringField(raw, "name", &fieldErrors); ok {
			req.Name = &value
		}
	}
	if raw, exists := object["status"]; exists {
		if value, ok := parseStringField(raw, "status", &fieldErrors); ok {
			status := CardTemplateStatus(value)
			req.Status = &status
		}
	}
	if raw, exists := object["subtypeId"]; exists {
		req.SubtypeIDSet = true
		if value, ok := parseNullableStringField(raw, "subtypeId", &fieldErrors); ok {
			req.SubtypeID = value
		}
	}
	if raw, exists := object["propertyValues"]; exists {
		req.PropertyValuesSet = true
		if value, ok := parsePropertiesObjectField(raw, "propertyValues", "Property values", &fieldErrors); ok {
			req.PropertyValues = value
		}
	}
	if raw, exists := object["contentBlocks"]; exists {
		req.ContentBlocksSet = true
		if value, ok := parseContentBlocksField(raw, &fieldErrors); ok {
			req.ContentBlocks = value
		}
	}
	if len(fieldErrors) > 0 {
		writeServiceError(w, r, h.logger, validationError(http.StatusUnprocessableEntity, fieldErrors))
		return
	}

	template, svcErr := h.service.UpdateCardTemplate(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("templateId"), req, r.Header.Get("If-Match"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(template.Version))
	httpx.WriteJSON(w, http.StatusOK, template)
}

func (h *Handler) archiveCardTemplate(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	if svcErr := h.service.ArchiveCardTemplate(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("templateId"), r.Header.Get("If-Match"),
	); svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) applyCardTemplate(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	result, svcErr := h.service.ApplyCardTemplate(
		r.Context(), actor, r.PathValue("worldId"), r.PathValue("templateId"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	h.setCapabilityHeaders(w, r, actor)
	w.Header().Set("ETag", etag(result.TemplateVersion))
	httpx.WriteJSON(w, http.StatusOK, result)
}

type systemCardTemplateListResponse struct {
	Items []SystemCardTemplate `json:"items"`
}

func (h *Handler) listSystemCardTemplates(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	values := r.URL.Query()
	typeKey := ""
	if values.Has("typeKey") {
		typeKey = strings.TrimSpace(values.Get("typeKey"))
		if len(typeKey) < 1 || len(typeKey) > 120 {
			writeServiceError(w, r, h.logger, validationError(http.StatusBadRequest, []FieldError{{
				Field:   "typeKey",
				Message: "Type key must be between 1 and 120 characters.",
			}}))
			return
		}
	}
	items, svcErr := h.service.ListSystemCardTemplates(r.Context(), actor, typeKey)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	if items == nil {
		items = []SystemCardTemplate{}
	}
	httpx.WriteJSON(w, http.StatusOK, systemCardTemplateListResponse{Items: items})
}

func (h *Handler) applySystemCardTemplate(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	worldID := strings.TrimSpace(r.URL.Query().Get("worldId"))
	if worldID == "" {
		writeServiceError(w, r, h.logger, badRequest("invalid_world_id", "World ID query parameter is required."))
		return
	}
	result, svcErr := h.service.ApplySystemCardTemplate(
		r.Context(), actor, worldID, r.PathValue("templateId"),
	)
	if svcErr != nil {
		writeServiceError(w, r, h.logger, svcErr)
		return
	}
	w.Header().Set("ETag", etag(result.TemplateVersion))
	httpx.WriteJSON(w, http.StatusOK, result)
}

func parseStringField(raw json.RawMessage, field string, fieldErrors *[]FieldError) (string, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value cannot be null."})
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value must be a string."})
		return "", false
	}
	return value, true
}

func parseNullableStringField(raw json.RawMessage, field string, fieldErrors *[]FieldError) (*string, bool) {
	if isJSONNull(raw) {
		return nil, true
	}
	value, ok := parseStringField(raw, field, fieldErrors)
	if !ok {
		return nil, false
	}
	return &value, true
}

func parseBoolField(raw json.RawMessage, field string, fieldErrors *[]FieldError) (bool, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value cannot be null."})
		return false, false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value must be a boolean."})
		return false, false
	}
	return value, true
}

func parseNumberField(raw json.RawMessage, field string, fieldErrors *[]FieldError) (*float64, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value cannot be null."})
		return nil, false
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value must be a number."})
		return nil, false
	}
	return &value, true
}

func parseIntField(raw json.RawMessage, field string, fieldErrors *[]FieldError) (int, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value cannot be null."})
		return 0, false
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value must be an integer."})
		return 0, false
	}
	return value, true
}

func parseStringArrayField(raw json.RawMessage, field string, fieldErrors *[]FieldError) ([]string, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value must be an array of strings."})
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Value must be an array of strings."})
		return nil, false
	}
	result := make([]string, 0, len(items))
	ok := true
	for index, item := range items {
		itemField := field + "[" + strconv.Itoa(index) + "]"
		if isJSONNull(item) {
			*fieldErrors = append(*fieldErrors, FieldError{Field: itemField, Message: "Value must be a string."})
			ok = false
			continue
		}
		var value string
		if err := json.Unmarshal(item, &value); err != nil {
			*fieldErrors = append(*fieldErrors, FieldError{Field: itemField, Message: "Value must be a string."})
			ok = false
			continue
		}
		result = append(result, value)
	}
	return result, ok
}

func parsePropertiesField(raw json.RawMessage, fieldErrors *[]FieldError) (map[string]any, bool) {
	return parsePropertiesObjectField(raw, "properties", "Properties", fieldErrors)
}

func parsePropertiesObjectField(raw json.RawMessage, field, label string, fieldErrors *[]FieldError) (map[string]any, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: label + " must be an object."})
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil || value == nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: label + " must be an object."})
		return nil, false
	}
	return value, true
}

func parseCoverImageField(raw json.RawMessage, field string, fieldErrors *[]FieldError) (*CoverImage, bool) {
	if isJSONNull(raw) {
		return nil, true
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Cover image must be an object or null."})
		return nil, false
	}
	cover := &CoverImage{}
	ok := true
	allowed := map[string]struct{}{"mediaId": {}, "crop": {}, "rotation": {}}
	for key := range object {
		if _, exists := allowed[key]; !exists {
			*fieldErrors = append(*fieldErrors, FieldError{Field: field + "." + key, Message: "Unknown field."})
			ok = false
		}
	}
	if rawMedia, exists := object["mediaId"]; exists {
		if value, parsed := parseStringField(rawMedia, field+".mediaId", fieldErrors); parsed {
			cover.MediaID = value
		} else {
			ok = false
		}
	}
	if rawCrop, exists := object["crop"]; exists {
		if isJSONNull(rawCrop) {
			*fieldErrors = append(*fieldErrors, FieldError{Field: field + ".crop", Message: "Crop must be an object."})
			ok = false
		} else {
			var cropObject map[string]json.RawMessage
			if err := json.Unmarshal(rawCrop, &cropObject); err != nil || cropObject == nil {
				*fieldErrors = append(*fieldErrors, FieldError{Field: field + ".crop", Message: "Crop must be an object."})
				ok = false
			} else {
				crop := &Crop{}
				allowedCrop := map[string]struct{}{"x": {}, "y": {}, "width": {}, "height": {}}
				for key := range cropObject {
					if _, exists := allowedCrop[key]; !exists {
						*fieldErrors = append(*fieldErrors, FieldError{Field: field + ".crop." + key, Message: "Unknown field."})
						ok = false
					}
				}
				for _, entry := range []struct {
					name string
					set  func(*float64)
				}{
					{"x", func(v *float64) { crop.X = v }},
					{"y", func(v *float64) { crop.Y = v }},
					{"width", func(v *float64) { crop.Width = v }},
					{"height", func(v *float64) { crop.Height = v }},
				} {
					if rawValue, exists := cropObject[entry.name]; exists {
						if value, parsed := parseNumberField(rawValue, field+".crop."+entry.name, fieldErrors); parsed {
							entry.set(value)
						} else {
							ok = false
						}
					}
				}
				cover.Crop = crop
			}
		}
	}
	if rawRotation, exists := object["rotation"]; exists {
		if value, parsed := parseIntField(rawRotation, field+".rotation", fieldErrors); parsed {
			cover.Rotation = value
		} else {
			ok = false
		}
	}
	if !ok {
		return nil, false
	}
	return cover, true
}

func parseContentBlocksField(raw json.RawMessage, fieldErrors *[]FieldError) ([]ContentBlock, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: "contentBlocks", Message: "Content blocks must be an array."})
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: "contentBlocks", Message: "Content blocks must be an array."})
		return nil, false
	}
	result := make([]ContentBlock, 0, len(items))
	ok := true
	for index, item := range items {
		prefix := "contentBlocks[" + strconv.Itoa(index) + "]"
		var object map[string]json.RawMessage
		if err := json.Unmarshal(item, &object); err != nil || object == nil {
			*fieldErrors = append(*fieldErrors, FieldError{Field: prefix, Message: "Content block must be an object."})
			ok = false
			continue
		}
		allowed := map[string]struct{}{"id": {}, "type": {}, "schemaVersion": {}, "data": {}}
		for key := range object {
			if _, exists := allowed[key]; !exists {
				*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + "." + key, Message: "Unknown field."})
				ok = false
			}
		}
		block := ContentBlock{SchemaVersion: 1}
		if rawVersion, exists := object["schemaVersion"]; exists {
			if value, parsed := parseIntField(rawVersion, prefix+".schemaVersion", fieldErrors); parsed {
				block.SchemaVersion = value
			} else {
				ok = false
			}
			if block.SchemaVersion < 1 {
				*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + ".schemaVersion", Message: "Schema version must be positive."})
				ok = false
			}
		}
		if rawID, exists := object["id"]; exists {
			if value, parsed := parseStringField(rawID, prefix+".id", fieldErrors); parsed {
				block.ID = value
			} else {
				ok = false
			}
		}
		if rawType, exists := object["type"]; exists {
			if value, parsed := parseStringField(rawType, prefix+".type", fieldErrors); parsed {
				block.Type = value
			} else {
				ok = false
			}
		}
		if rawData, exists := object["data"]; exists {
			if isJSONNull(rawData) {
				*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + ".data", Message: "Content block data must be an object."})
				ok = false
			} else {
				var data map[string]any
				if err := json.Unmarshal(rawData, &data); err != nil || data == nil {
					*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + ".data", Message: "Content block data must be an object."})
					ok = false
				} else {
					block.Data = data
				}
			}
		}
		result = append(result, block)
	}
	return result, ok
}

func parseSubtypeRequests(raw json.RawMessage, field string, fieldErrors *[]FieldError) ([]CardSubtypeRequest, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Subtypes must be an array."})
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Subtypes must be an array."})
		return nil, false
	}
	result := make([]CardSubtypeRequest, 0, len(items))
	ok := true
	for index, item := range items {
		prefix := field + "[" + strconv.Itoa(index) + "]"
		var object map[string]json.RawMessage
		if err := json.Unmarshal(item, &object); err != nil || object == nil {
			*fieldErrors = append(*fieldErrors, FieldError{Field: prefix, Message: "Subtype must be an object."})
			ok = false
			continue
		}
		allowed := map[string]struct{}{"id": {}, "name": {}}
		for key := range object {
			if _, exists := allowed[key]; !exists {
				*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + "." + key, Message: "Unknown field."})
				ok = false
			}
		}
		subtype := CardSubtypeRequest{}
		if rawID, exists := object["id"]; exists {
			if isJSONNull(rawID) {
				*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + ".id", Message: "Subtype ID must be a string."})
				ok = false
			} else {
				var value string
				if err := json.Unmarshal(rawID, &value); err != nil {
					*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + ".id", Message: "Subtype ID must be a string."})
					ok = false
				} else {
					subtype.ID = &value
				}
			}
		}
		if rawName, exists := object["name"]; exists {
			if value, parsed := parseStringField(rawName, prefix+".name", fieldErrors); parsed {
				subtype.Name = value
			} else {
				ok = false
			}
		}
		result = append(result, subtype)
	}
	return result, ok
}

func parsePropertyDefinitionList(raw json.RawMessage, field string, fieldErrors *[]FieldError) ([]CardPropertyDefinition, bool) {
	if isJSONNull(raw) {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Property definitions must be an array."})
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		*fieldErrors = append(*fieldErrors, FieldError{Field: field, Message: "Property definitions must be an array."})
		return nil, false
	}
	result := make([]CardPropertyDefinition, 0, len(items))
	ok := true
	for index, item := range items {
		prefix := field + "[" + strconv.Itoa(index) + "]"
		var object map[string]json.RawMessage
		if err := json.Unmarshal(item, &object); err != nil || object == nil {
			*fieldErrors = append(*fieldErrors, FieldError{Field: prefix, Message: "Property definition must be an object."})
			ok = false
			continue
		}
		allowed := map[string]struct{}{"key": {}, "label": {}, "kind": {}, "required": {}, "options": {}}
		for key := range object {
			if _, exists := allowed[key]; !exists {
				*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + "." + key, Message: "Unknown field."})
				ok = false
			}
		}
		definition := CardPropertyDefinition{}
		if rawKey, exists := object["key"]; exists {
			if value, parsed := parseStringField(rawKey, prefix+".key", fieldErrors); parsed {
				definition.Key = value
			} else {
				ok = false
			}
		}
		if rawLabel, exists := object["label"]; exists {
			if value, parsed := parseStringField(rawLabel, prefix+".label", fieldErrors); parsed {
				definition.Label = value
			} else {
				ok = false
			}
		}
		if rawKind, exists := object["kind"]; exists {
			if value, parsed := parseStringField(rawKind, prefix+".kind", fieldErrors); parsed {
				definition.Kind = PropertyKind(value)
			} else {
				ok = false
			}
		}
		if rawRequired, exists := object["required"]; exists {
			if value, parsed := parseBoolField(rawRequired, prefix+".required", fieldErrors); parsed {
				definition.Required = value
			} else {
				ok = false
			}
		} else {
			*fieldErrors = append(*fieldErrors, FieldError{Field: prefix + ".required", Message: "Required flag is required."})
			ok = false
		}
		if rawOptions, exists := object["options"]; exists {
			if value, parsed := parseStringArrayField(rawOptions, prefix+".options", fieldErrors); parsed {
				definition.Options = value
			} else {
				ok = false
			}
		}
		result = append(result, definition)
	}
	return result, ok
}

func rawPresent(raw json.RawMessage) bool {
	return len(raw) > 0
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func etag(version int) string {
	return fmt.Sprintf("\"%d\"", version)
}

func writeServiceError(w http.ResponseWriter, r *http.Request, logger *log.Logger, svcErr *ServiceError) {
	if svcErr == nil {
		return
	}
	if svcErr.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if svcErr.CurrentVersion != nil {
		w.Header().Set("ETag", etag(*svcErr.CurrentVersion))
	}
	if svcErr.RetryAfterSeconds != nil {
		w.Header().Set("Retry-After", strconv.Itoa(*svcErr.RetryAfterSeconds))
	}
	if svcErr.Status >= 500 {
		if logger == nil {
			logger = log.Default()
		}
		logger.Printf("card request failed method=%s path=%s code=%s request_id=%s", r.Method, r.URL.Path, svcErr.Code, httpx.CorrelationID(r.Context()))
	}
	httpx.WriteJSON(w, svcErr.Status, ErrorResponse{
		Code:              svcErr.Code,
		Message:           svcErr.Message,
		FieldErrors:       svcErr.FieldErrors,
		RetryAfterSeconds: svcErr.RetryAfterSeconds,
	})
}
