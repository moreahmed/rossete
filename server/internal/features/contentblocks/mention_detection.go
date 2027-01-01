package contentblocks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
	"rossete/internal/platform/httpx"
)

type MentionCandidateAccess interface {
	MentionCandidates(context.Context, accounts.Principal, string, string) (cards.MentionCandidatePage, *cards.ServiceError)
}
type PreferenceAccess interface {
	GetPreferences(context.Context, accounts.Principal, string) (worlds.WorldPreferences, bool, *worlds.ServiceError)
}

func (s *Service) SetMentionDetection(cards MentionCandidateAccess, preferences PreferenceAccess) {
	s.detectionCards, s.preferences = cards, preferences
}

type DetectionRequest struct {
	BlockID string          `json:"blockId"`
	Mode    string          `json:"mode"`
	Content json.RawMessage `json:"content"`
}
type DetectionRange struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Unit  string `json:"unit"`
}
type DetectionCandidate struct {
	CardID    string `json:"cardId"`
	Label     string `json:"label"`
	MatchKind string `json:"matchKind"`
}
type DetectionMatch struct {
	Range       DetectionRange       `json:"range"`
	MatchedText string               `json:"matchedText"`
	Resolution  string               `json:"resolution"`
	Candidates  []DetectionCandidate `json:"candidates"`
}
type DetectionResponse struct {
	BlockID            string           `json:"blockId"`
	SnapshotHash       string           `json:"snapshotHash"`
	AutoLinkingEnabled bool             `json:"autoLinkingEnabled"`
	Matches            []DetectionMatch `json:"matches"`
}

func (h *Handler) detectMentions(w http.ResponseWriter, r *http.Request, actor accounts.Principal) {
	var req DetectionRequest
	if err := httpx.DecodeJSONStrict(w, r, &req); err != nil {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			h.writeError(w, r, problem(http.StatusRequestEntityTooLarge, "content_too_large", "Text snapshot exceeds the 1 MiB request limit."))
		} else {
			h.writeError(w, r, badRequest("invalid_request", "Request body must be a valid detection request."))
		}
		return
	}
	if svcErr := rejectMultipleHeader(r, "If-Match"); svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	result, svcErr := h.service.DetectMentions(r.Context(), actor, r.PathValue("worldId"), r.PathValue("documentId"), r.Header.Get("If-Match"), req)
	if svcErr != nil {
		h.writeError(w, r, svcErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (s *Service) DetectMentions(ctx context.Context, actor accounts.Principal, worldID, documentID, ifMatch string, req DetectionRequest) (DetectionResponse, *ServiceError) {
	empty := DetectionResponse{}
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
	if req.Mode != "automatic" && req.Mode != "review" {
		return empty, badRequest("invalid_mode", "Mode must be automatic or review.")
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
		return empty, problem(http.StatusRequestEntityTooLarge, "content_too_large", "Text snapshot exceeds the 1 MiB request limit.")
	}
	content, ok := decodeJSONObject(req.Content)
	if !ok {
		return empty, validationError("content", "Content must be a text document.")
	}
	count := 0
	typ, message := validatePMNode(content, 0, &count, true)
	if message != "" || typ != "doc" {
		if message == "" {
			message = "Content must be a text document."
		}
		return empty, validationError("content", message)
	}
	// Validate references against the persisted block, preserving historical mentions.
	if svcErr := validateCardMentions(ValidationContext{Context: ctx, Actor: actor, WorldID: doc.WorldID, PreviousData: block.Data, Cards: s.cards}, content); svcErr != nil {
		return empty, svcErr
	}
	if s.preferences == nil || s.detectionCards == nil {
		return empty, unavailable(errors.New("mention detection dependencies unavailable"))
	}
	prefs, _, prefErr := s.preferences.GetPreferences(ctx, actor, doc.WorldID)
	if prefErr != nil {
		if prefErr.Status >= 500 || prefErr.Status == 0 {
			return empty, unavailable(prefErr)
		}
		return empty, problem(prefErr.Status, prefErr.Code, prefErr.Message)
	}
	if req.Mode == "automatic" && !prefs.AI.AutoLinkingEnabled {
		return empty, problem(http.StatusConflict, "auto_linking_disabled", "Automatic Card linking is disabled. Review Card mentions to select links explicitly.")
	}
	canonical, _ := json.Marshal(content)
	hash := sha256.Sum256(canonical)
	result := DetectionResponse{BlockID: block.ID, SnapshotHash: hex.EncodeToString(hash[:]), AutoLinkingEnabled: prefs.AI.AutoLinkingEnabled, Matches: make([]DetectionMatch, 0)}
	matcher := newMentionMatcher(content)
	cursor := ""
	for {
		if err := ctx.Err(); err != nil {
			return empty, unavailable(err)
		}
		page, cardErr := s.detectionCards.MentionCandidates(ctx, actor, doc.WorldID, cursor)
		if cardErr != nil {
			if cardErr.Status >= 500 || cardErr.Status == 0 {
				return empty, unavailable(cardErr)
			}
			return empty, problem(cardErr.Status, cardErr.Code, cardErr.Message)
		}
		for _, card := range page.Items {
			if normalizeID(card.WorldID) != normalizeID(doc.WorldID) || card.Status != cards.CardStatusActive {
				continue
			}
			if !matcher.addCard(card) {
				return empty, problem(http.StatusRequestEntityTooLarge, "too_many_matches", "This block has too many Card matches. Split it into smaller text blocks and retry.")
			}
		}
		if page.NextID == "" {
			break
		}
		if page.NextID <= cursor {
			return empty, unavailable(errors.New("invalid Card pagination"))
		}
		cursor = page.NextID
	}
	result.Matches = matcher.matches()
	return result, nil
}

type projectedText struct {
	text     []rune
	eligible []bool
}

func (p *projectedText) append(text string, eligible bool) {
	for _, r := range text {
		p.text = append(p.text, r)
		p.eligible = append(p.eligible, eligible && r != '\n' && r != '\r')
	}
}
func (p *projectedText) visit(value any, excluded bool) {
	node, _ := value.(map[string]any)
	typ, _ := node["type"].(string)
	if typ == "codeBlock" {
		excluded = true
	}
	if marks, ok := node["marks"].([]any); ok {
		for _, raw := range marks {
			mark, _ := raw.(map[string]any)
			if mark["type"] == "code" || mark["type"] == "link" {
				excluded = true
			}
		}
	}
	switch typ {
	case "text":
		text, _ := node["text"].(string)
		p.append(text, !excluded)
	case "cardMention":
		p.append("\ufffc", false)
	case "hardBreak", "horizontalRule":
		p.append("\n", false)
	default:
		children, _ := node["content"].([]any)
		for _, child := range children {
			p.visit(child, excluded)
		}
		if typ == "paragraph" || typ == "heading" || typ == "codeBlock" {
			p.append("\n", false)
		}
	}
}

type detectionRun struct {
	normalized string
	boundaries map[int]int
}
type mentionMatcher struct {
	projection projectedText
	runs       []detectionRun
	found      map[[2]int]*DetectionMatch
}

func foldMention(value string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(value)))
}
func newMentionMatcher(content any) *mentionMatcher {
	m := &mentionMatcher{found: make(map[[2]int]*DetectionMatch)}
	m.projection.visit(content, false)
	p := &m.projection
	// Exclude entire URL-like whitespace-delimited tokens, even across marks.
	for start := 0; start < len(p.text); {
		if unicode.IsSpace(p.text[start]) || p.text[start] == '\ufffc' {
			start++
			continue
		}
		end := start
		for end < len(p.text) && !unicode.IsSpace(p.text[end]) && p.text[end] != '\ufffc' {
			end++
		}
		token := strings.ToLower(string(p.text[start:end]))
		if strings.Contains(token, "://") || strings.Contains(token, "www.") || strings.HasPrefix(token, "mailto:") || strings.Contains(token, "@") || looksLikeDomain(token) {
			for i := start; i < end; i++ {
				p.eligible[i] = false
			}
		}
		start = end
	}
	for start := 0; start < len(p.text); {
		if !p.eligible[start] {
			start++
			continue
		}
		end := start
		for end < len(p.text) && p.eligible[end] {
			end++
		}
		original := string(p.text[start:end])
		var iter norm.Iter
		iter.InitString(norm.NFC, original)
		run := detectionRun{boundaries: map[int]int{0: start}}
		var normalized strings.Builder
		offset := start
		for !iter.Done() {
			before := iter.Pos()
			segment := iter.Next()
			after := iter.Pos()
			normalized.WriteString(foldMention(string(segment)))
			offset += utf8.RuneCountInString(original[before:after])
			run.boundaries[normalized.Len()] = offset
		}
		run.normalized = normalized.String()
		m.runs = append(m.runs, run)
		start = end
	}
	return m
}
func looksLikeDomain(token string) bool {
	token = strings.Trim(token, "()[]{}<>,;!?")
	dot := strings.LastIndexByte(token, '.')
	if dot <= 0 || dot == len(token)-1 {
		return false
	}
	suffix := token[dot+1:]
	if slash := strings.IndexAny(suffix, "/:?#"); slash >= 0 {
		suffix = suffix[:slash]
	}
	if len(suffix) < 2 {
		return false
	}
	for _, r := range suffix {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}
func tokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
}
func (m *mentionMatcher) addCard(card cards.Card) bool {
	keys := make(map[string]string)
	for _, alias := range card.Aliases {
		keys[foldMention(alias)] = "alias"
	}
	keys[foldMention(card.Name)] = "name"
	for key, kind := range keys {
		if key == "" {
			continue
		}
		for _, run := range m.runs {
			for from := 0; from < len(run.normalized); {
				relative := strings.Index(run.normalized[from:], key)
				if relative < 0 {
					break
				}
				index := from + relative
				limit := index + len(key)
				from = index + 1
				start, okStart := run.boundaries[index]
				end, okEnd := run.boundaries[limit]
				if !okStart || !okEnd || end <= start || end-start > 500 {
					continue
				}
				p := m.projection.text
				if start > 0 && tokenRune(p[start-1]) && tokenRune(p[start]) || end < len(p) && tokenRune(p[end-1]) && tokenRune(p[end]) {
					continue
				}
				span := [2]int{start, end}
				match := m.found[span]
				if match == nil {
					if len(m.found) >= 500 {
						return false
					}
					match = &DetectionMatch{Range: DetectionRange{start, end, "unicodeCodePoint"}, MatchedText: string(p[start:end]), Candidates: make([]DetectionCandidate, 0)}
					m.found[span] = match
				}
				exists := false
				for i, c := range match.Candidates {
					if c.CardID == card.ID {
						exists = true
						if kind == "name" {
							match.Candidates[i].MatchKind = "name"
						}
						break
					}
				}
				if !exists && len(match.Candidates) == 20 {
					return false
				}
				if !exists {
					match.Candidates = append(match.Candidates, DetectionCandidate{card.ID, card.Name, kind})
				}
			}
		}
	}
	return true
}
func (m *mentionMatcher) matches() []DetectionMatch {
	all := make([]DetectionMatch, 0, len(m.found))
	for _, match := range m.found {
		if len(match.Candidates) > 20 {
			continue
		}
		match.Resolution = "unique"
		if len(match.Candidates) > 1 {
			match.Resolution = "ambiguous"
		}
		sort.Slice(match.Candidates, func(i, j int) bool { return match.Candidates[i].CardID < match.Candidates[j].CardID })
		all = append(all, *match)
	}
	result := make([]DetectionMatch, 0, len(all))
	for i, match := range all {
		suppressed := false
		for j, other := range all {
			if i != j && other.Resolution == "unique" && other.Range.Start <= match.Range.Start && other.Range.End >= match.Range.End && (other.Range.End-other.Range.Start) > (match.Range.End-match.Range.Start) {
				suppressed = true
				break
			}
		}
		if !suppressed {
			result = append(result, match)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Range.Start != result[j].Range.Start {
			return result[i].Range.Start < result[j].Range.Start
		}
		return result[i].Range.End > result[j].Range.End
	})
	return result
}
