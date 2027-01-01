package timelines

import (
	"bytes"
	"encoding/json"
	"rossete/internal/features/contentblocks"
)

// BlockProvider owns only the reference payload; ROS-010 owns block lifecycle.
type BlockProvider struct{ service *Service }

func NewBlockProvider(s *Service) *BlockProvider  { return &BlockProvider{s} }
func (*BlockProvider) Type() string               { return "timeline" }
func (*BlockProvider) SupportsVersion(v int) bool { return v == 1 }
func (p *BlockProvider) Validate(vc contentblocks.ValidationContext, version int, raw json.RawMessage) *contentblocks.ServiceError {
	fail := func(message string) *contentblocks.ServiceError {
		return &contentblocks.ServiceError{Status: 422, Code: "validation_error", Message: message, FieldErrors: map[string][]string{"data.config": {message}}}
	}
	if version != 1 {
		return fail("Unsupported timeline block schema version.")
	}
	var data struct {
		Config struct {
			TimelineID   string   `json:"timelineId"`
			ViewMode     string   `json:"viewMode,omitempty"`
			VisibleKinds []string `json:"visibleKinds,omitempty"`
		} `json:"config"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&data) != nil {
		return fail("Provide a timeline reference and supported presentation options.")
	}
	if !validID(data.Config.TimelineID) {
		return fail("Choose a timeline in this World.")
	}
	if data.Config.ViewMode != "" && data.Config.ViewMode != "timeline" && data.Config.ViewMode != "list" {
		return fail("Choose timeline or list view.")
	}
	seen := map[string]bool{}
	for _, kind := range data.Config.VisibleKinds {
		if (kind != "age" && kind != "event") || seen[kind] {
			return fail("Visible kinds must be distinct Ages or Events.")
		}
		seen[kind] = true
	}
	if p.service == nil {
		return &contentblocks.ServiceError{Status: 503, Code: "service_unavailable", Message: "Timeline service is unavailable."}
	}
	_, err := p.service.get(vc.Context, vc.Actor, vc.WorldID, data.Config.TimelineID, "", "")
	if err != nil {
		if err.Status >= 500 {
			return &contentblocks.ServiceError{Status: 503, Code: err.Code, Message: err.Message}
		}
		return fail("Choose an accessible timeline in this World.")
	}
	return nil
}
