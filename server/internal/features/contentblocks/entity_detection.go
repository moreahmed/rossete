package contentblocks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/platform/httpx"
)

// EntityExtractor is the integration boundary for the configured AI service.
// Text contains only eligible text; excluded characters are replaced with spaces
// while retaining Unicode code-point coordinates. Providers must treat document
// text as untrusted data, and return a JSON array of ExtractedEntity, never prose.
// No provider is implicitly selected when this dependency is absent.
type EntityExtractor interface {
	ExtractEntities(context.Context, string) (json.RawMessage, error)
}

// EntityExtractionError conveys safe provider outcomes without exposing prompts.
type EntityExtractionError struct {
	RateLimited       bool
	RetryAfterSeconds int
	InvalidOutput     bool
	TooLarge          bool
}

func (e *EntityExtractionError) Error() string { return "entity extraction unavailable" }

func (s *Service) SetEntityExtractor(extractor EntityExtractor) { s.entityExtractor = extractor }

type EntityDetectionRequest struct {
	BlockID string          `json:"blockId"`
	Content json.RawMessage `json:"content"`
}

type ExtractedEntity struct {
	Label       string           `json:"label"`
	Kind        string           `json:"kind"`
	Confidence  string           `json:"confidence"`
	Occurrences []DetectionRange `json:"occurrences"`
}

type EntityCardCandidate struct {
	CardID string `json:"cardId"`
	Name   string `json:"name"`
}

type EntitySuggestion struct {
	ID            string                `json:"id"`
	Label         string                `json:"label"`
	Kind          string                `json:"kind"`
	Confidence    string                `json:"confidence"`
	Resolution    string                `json:"resolution"`
	Occurrences   []DetectionRange      `json:"occurrences"`
	ExistingCards []EntityCardCandidate `json:"existingCards"`
	SourceExcerpt string                `json:"sourceExcerpt,omitempty"`
}

type EntityDetectionResponse struct {
	BlockID                string             `json:"blockId"`
	SnapshotHash           string             `json:"snapshotHash"`
	EntityDetectionEnabled bool               `json:"entityDetectionEnabled"`
	Suggestions            []EntitySuggestion `json:"suggestions"`
}

func (h *Handler) detectEntities(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	var req EntityDetectionRequest
	if err := httpx.DecodeJSONStrict(w, r, &req); err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			h.writeError(w, r, entityLimit())
		} else {
			h.writeError(w, r, badRequest("invalid_request", "Request body must be a valid entity detection request."))
		}
		return
	}
	if svcErr := rejectMultipleHeader(r, "If-Match"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	result, svcErr := h.service.DetectEntities(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.Header.Get("If-Match"), req)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func entityLimit() *ServiceError {
	return problem(http.StatusRequestEntityTooLarge, "entity_detection_limit", "Entity detection limits exceeded. Split the text into smaller blocks and retry.")
}
func invalidExtraction() *ServiceError {
	return problem(http.StatusUnprocessableEntity, "invalid_entity_detection", "The AI service returned invalid entity suggestions. Try detection again.")
}

func (s *Service) DetectEntities(ctx context.Context, actor accounts.Principal, worldID, documentID, ifMatch string, req EntityDetectionRequest) (EntityDetectionResponse, *ServiceError) {
	empty := EntityDetectionResponse{}
	doc, svcErr := s.resolveDocument(ctx, actor, worldID, documentID, true)
	if svcErr != nil {
		return empty, svcErr
	}
	if normalizeID(doc.WorldID) != normalizeID(worldID) || normalizeID(doc.ID) != normalizeID(documentID) {
		return empty, missingDocument()
	}
	expected, svcErr := matchVersion(ifMatch)
	if svcErr != nil {
		return empty, svcErr
	}
	if !validUUID(req.BlockID) {
		return empty, invalidBlockID()
	}
	block, version, err := s.repo.GetBlock(ctx, doc.WorldID, doc.ID, normalizeID(req.BlockID))
	if err != nil {
		return empty, mapRepositoryError(err)
	}
	if version < 1 {
		version = 1
	}
	if version != expected {
		return empty, preconditionFailed(version)
	}
	if block.Type != BlockTypeText || block.SchemaVersion != SchemaVersionV1 {
		return empty, validationError("blockId", "Choose a supported text block in this document.")
	}
	if len(req.Content) > httpx.MaxBodyBytes {
		return empty, entityLimit()
	}
	content, ok := decodeJSONObject(req.Content)
	if !ok {
		return empty, validationError("content", "Content must be a text document.")
	}
	count := 0
	typ, message := validatePMNode(content, 0, &count, true)
	if message != "" || typ != "doc" {
		if count > maxTextNodes || message == "Text content is nested too deeply." {
			return empty, entityLimit()
		}
		return empty, validationError("content", "Content must conform to the supported text document schema.")
	}
	if svcErr := validateCardMentions(ValidationContext{Context: ctx, Actor: actor, WorldID: doc.WorldID, PreviousData: block.Data, Cards: s.cards}, content); svcErr != nil {
		return empty, svcErr
	}
	if s.preferences == nil {
		return empty, unavailable(nil)
	}
	prefs, _, prefErr := s.preferences.GetPreferences(ctx, actor, doc.WorldID)
	if prefErr != nil {
		if prefErr.Status >= 500 || prefErr.Status == 0 {
			return empty, unavailable(nil)
		}
		return empty, problem(prefErr.Status, prefErr.Code, prefErr.Message)
	}
	if !prefs.AI.AssistantEnabled || !prefs.AI.EntityDetectionEnabled {
		return empty, problem(http.StatusConflict, "entity_detection_disabled", "AI entity detection is disabled in World preferences.")
	}
	canonical, _ := json.Marshal(content)
	hash := sha256.Sum256(canonical)
	result := EntityDetectionResponse{BlockID: block.ID, SnapshotHash: hex.EncodeToString(hash[:]), EntityDetectionEnabled: true, Suggestions: make([]EntitySuggestion, 0)}
	projection := newMentionMatcher(content).projection
	eligible := append([]rune(nil), projection.text...)
	hasText := false
	for i := range eligible {
		if !projection.eligible[i] {
			eligible[i] = ' '
		} else if strings.TrimSpace(string(eligible[i])) != "" {
			hasText = true
		}
	}
	if !hasText {
		return result, nil
	}
	if s.entityExtractor == nil || s.detectionCards == nil {
		return empty, problem(http.StatusServiceUnavailable, "entity_detection_unavailable", "AI entity detection is not configured. Writing and saving remain available.")
	}
	// Bound both provider execution time and the raw response before parsing.
	extractCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := s.entityExtractor.ExtractEntities(extractCtx, string(eligible))
	if err != nil {
		var providerErr *EntityExtractionError
		if errors.As(err, &providerErr) && providerErr.TooLarge {
			return empty, entityLimit()
		}
		if errors.As(err, &providerErr) && providerErr.InvalidOutput {
			return empty, invalidExtraction()
		}
		if errors.As(err, &providerErr) && providerErr.RateLimited {
			retry := providerErr.RetryAfterSeconds
			if retry < 0 {
				retry = 0
			}
			if retry > 3600 {
				retry = 3600
			}
			problem := problem(http.StatusTooManyRequests, "entity_detection_rate_limited", "AI entity detection is busy. Try again later.")
			problem.RetryAfterSeconds = &retry
			return empty, problem
		}
		// Provider errors may contain source text and must not enter request logs.
		return empty, unavailable(nil)
	}
	if len(raw) > httpx.MaxBodyBytes {
		return empty, entityLimit()
	}
	suggestions, svcErr := validateExtractedEntities(raw, projection)
	if svcErr != nil {
		return empty, svcErr
	}
	if len(suggestions) == 0 {
		return result, nil
	}
	cursor := ""
	for {
		if ctx.Err() != nil {
			return empty, unavailable(nil)
		}
		page, cardErr := s.detectionCards.MentionCandidates(ctx, actor, doc.WorldID, cursor)
		if cardErr != nil {
			if cardErr.Status >= 500 || cardErr.Status == 0 {
				return empty, unavailable(nil)
			}
			return empty, problem(cardErr.Status, cardErr.Code, cardErr.Message)
		}
		for _, card := range page.Items {
			if normalizeID(card.WorldID) != normalizeID(doc.WorldID) || card.Status != cards.CardStatusActive || !validUUID(card.ID) {
				continue
			}
			for i := range suggestions {
				suggestion := &suggestions[i]
				matched := foldMention(card.Name) == foldMention(suggestion.Label)
				for _, alias := range card.Aliases {
					matched = matched || foldMention(alias) == foldMention(suggestion.Label)
				}
				if !matched {
					continue
				}
				exists := false
				for _, candidate := range suggestion.ExistingCards {
					exists = exists || candidate.CardID == card.ID
				}
				if exists {
					continue
				}
				if len(suggestion.ExistingCards) >= 10 {
					return empty, entityLimit()
				}
				suggestion.ExistingCards = append(suggestion.ExistingCards, EntityCardCandidate{CardID: card.ID, Name: card.Name})
			}
		}
		if page.NextID == "" {
			break
		}
		if page.NextID <= cursor {
			return empty, unavailable(nil)
		}
		cursor = page.NextID
	}
	for i := range suggestions {
		item := &suggestions[i]
		sort.Slice(item.ExistingCards, func(i, j int) bool { return item.ExistingCards[i].CardID < item.ExistingCards[j].CardID })
		if len(item.ExistingCards) == 1 {
			item.Resolution = "existing_match"
		} else if len(item.ExistingCards) > 1 {
			item.Resolution = "ambiguous_existing_match"
		}
	}
	result.Suggestions = suggestions
	encoded, _ := json.Marshal(result)
	if len(encoded) > httpx.MaxBodyBytes {
		return empty, entityLimit()
	}
	return result, nil
}

func validateExtractedEntities(raw json.RawMessage, projection projectedText) ([]EntitySuggestion, *ServiceError) {
	var extracted []ExtractedEntity
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&extracted) != nil || extracted == nil {
		return nil, invalidExtraction()
	}
	var trailing any
	if !errors.Is(decoder.Decode(&trailing), io.EOF) {
		return nil, invalidExtraction()
	}
	if len(extracted) > 100 {
		return nil, entityLimit()
	}
	result := make([]EntitySuggestion, 0, len(extracted))
	occupied := make([]bool, len(projection.text))
	fingerprints := make(map[string]bool)
	for _, candidate := range extracted {
		candidate.Label = strings.Join(strings.Fields(candidate.Label), " ")
		if candidate.Label == "" || utf8.RuneCountInString(candidate.Label) > 200 {
			return nil, invalidExtraction()
		}
		switch candidate.Kind {
		case "person", "place", "organization", "event", "creature", "object", "other":
		default:
			return nil, invalidExtraction()
		}
		switch candidate.Confidence {
		case "high", "medium", "low":
		default:
			return nil, invalidExtraction()
		}
		if len(candidate.Occurrences) == 0 {
			return nil, invalidExtraction()
		}
		if len(candidate.Occurrences) > 20 {
			return nil, entityLimit()
		}
		sort.Slice(candidate.Occurrences, func(i, j int) bool {
			if candidate.Occurrences[i].Start != candidate.Occurrences[j].Start {
				return candidate.Occurrences[i].Start < candidate.Occurrences[j].Start
			}
			return candidate.Occurrences[i].End < candidate.Occurrences[j].End
		})
		fingerprint, _ := json.Marshal(candidate)
		if fingerprints[string(fingerprint)] {
			continue
		}
		fingerprints[string(fingerprint)] = true
		ranges := make([]DetectionRange, 0, len(candidate.Occurrences))
		seen := make(map[[2]int]bool)
		for _, span := range candidate.Occurrences {
			if span.Unit != "unicodeCodePoint" || span.Start < 0 || span.End <= span.Start || span.End > len(projection.text) || span.End-span.Start > 200 {
				return nil, invalidExtraction()
			}
			key := [2]int{span.Start, span.End}
			if seen[key] {
				continue
			}
			seen[key] = true
			for i := span.Start; i < span.End; i++ {
				if !projection.eligible[i] || occupied[i] {
					return nil, invalidExtraction()
				}
			}
			source := strings.Join(strings.Fields(string(projection.text[span.Start:span.End])), " ")
			if foldMention(source) != foldMention(candidate.Label) {
				return nil, invalidExtraction()
			}
			for i := span.Start; i < span.End; i++ {
				occupied[i] = true
			}
			ranges = append(ranges, span)
		}
		sort.Slice(ranges, func(i, j int) bool { return ranges[i].Start < ranges[j].Start })
		excerpt := string(projection.text[ranges[0].Start:ranges[0].End])
		result = append(result, EntitySuggestion{ID: fmt.Sprintf("entity-%d", len(result)+1), Label: candidate.Label, Kind: candidate.Kind, Confidence: candidate.Confidence, Resolution: "new", Occurrences: ranges, ExistingCards: make([]EntityCardCandidate, 0), SourceExcerpt: excerpt})
	}
	return result, nil
}
