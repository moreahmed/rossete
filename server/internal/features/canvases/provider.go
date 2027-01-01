package canvases

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"rossete/internal/features/accounts"
	"rossete/internal/features/contentblocks"
)

type BlockProvider struct {
	service *Service
}

func NewBlockProvider(service *Service) *BlockProvider { return &BlockProvider{service: service} }
func (*BlockProvider) Type() string                    { return "tool.canvas" }
func (*BlockProvider) SupportsVersion(version int) bool {
	return version == 1
}

func (p *BlockProvider) Validate(vc contentblocks.ValidationContext, version int, raw json.RawMessage) *contentblocks.ServiceError {
	fail := func(field, message string, status int) *contentblocks.ServiceError {
		return &contentblocks.ServiceError{
			Status: status, Code: "validation_error", Message: message,
			FieldErrors: map[string][]string{field: {message}},
		}
	}
	if version != 1 {
		return fail("schemaVersion", "Unsupported Canvas block schema version.", 422)
	}
	var payload map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || payload == nil {
		return fail("data", "Provide a Canvas reference and supported presentation options.", 422)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return fail("data", "Provide a Canvas reference and supported presentation options.", 422)
	}
	for key := range payload {
		if key != "canvasId" && key != "viewMode" && key != "showTitle" && key != "initialViewport" {
			return fail("data."+key, "Unknown Canvas presentation option.", 422)
		}
	}
	var canvasID string
	if json.Unmarshal(payload["canvasId"], &canvasID) != nil || !validUUID(canvasID) {
		return fail("canvasId", "Choose a Canvas in this World.", 422)
	}
	var viewMode string
	if raw, ok := payload["viewMode"]; ok && (json.Unmarshal(raw, &viewMode) != nil || (viewMode != "interactive" && viewMode != "preview")) {
		return fail("viewMode", "Choose interactive or preview view mode.", 422)
	}
	if raw, ok := payload["showTitle"]; ok {
		var showTitle bool
		if json.Unmarshal(raw, &showTitle) != nil {
			return fail("showTitle", "showTitle must be a boolean.", 422)
		}
	}
	if raw, ok := payload["initialViewport"]; ok {
		if _, api := validateViewport(raw); api != nil {
			return fail("initialViewport", "Provide a valid bounded viewport.", 422)
		}
	}
	if p.service == nil {
		return &contentblocks.ServiceError{Status: 503, Code: "service_unavailable", Message: "Canvas service is unavailable."}
	}
	if api := p.service.CanReadEmbeddedCanvas(vc.Context, vc.Actor, vc.WorldID, canvasID); api != nil {
		if api.Status >= 500 {
			return &contentblocks.ServiceError{Status: 503, Code: api.Code, Message: api.Message}
		}
		return fail("canvasId", "Choose an accessible Canvas in this World.", 422)
	}
	return nil
}

func (s *Service) CanReadEmbeddedCanvas(ctx context.Context, actor accounts.Principal, worldID, canvasID string) *APIError {
	if api := s.authorize(ctx, actor, worldID, false, false); api != nil {
		return api
	}
	if !validUUID(canvasID) {
		return problem(400, "invalid_id", "Canvas ID must be a UUID.")
	}
	if _, err := s.repo.get(ctx, normalizeID(worldID), normalizeID(canvasID), false); err != nil {
		return mapRepositoryError(err)
	}
	return nil
}
