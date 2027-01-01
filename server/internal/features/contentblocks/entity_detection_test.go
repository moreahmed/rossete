package contentblocks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
)

type fakeEntityAccess struct {
	fakeDetectionAccess
	assistant, detection bool
}

func (f *fakeEntityAccess) GetPreferences(_ context.Context, _ accounts.Principal, worldID string) (worlds.WorldPreferences, bool, *worlds.ServiceError) {
	if f.err {
		return worlds.WorldPreferences{}, false, &worlds.ServiceError{Status: 503}
	}
	return worlds.WorldPreferences{WorldID: worldID, AI: worlds.AIPreferences{AssistantEnabled: f.assistant, EntityDetectionEnabled: f.detection}}, false, nil
}

type entityExtractorFunc func(context.Context, string) (json.RawMessage, error)

func (f entityExtractorFunc) ExtractEntities(ctx context.Context, text string) (json.RawMessage, error) {
	return f(ctx, text)
}

func extraction(label string, start, end int) ExtractedEntity {
	return ExtractedEntity{Label: label, Kind: "person", Confidence: "high", Occurrences: []DetectionRange{{Start: start, End: end, Unit: "unicodeCodePoint"}}}
}
func extractionJSON(items ...ExtractedEntity) json.RawMessage {
	raw, _ := json.Marshal(items)
	return raw
}

func TestEntityDetectionContractGroupingAndReadOnly(t *testing.T) {
	f := newHandlerFixture()
	block := mustCreate(t, f.testFixture, f.owner, `"1"`, "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("persisted")})
	access := &fakeEntityAccess{assistant: true, detection: true, fakeDetectionAccess: fakeDetectionAccess{pages: map[string]cards.MentionCandidatePage{
		"":            {Items: []cards.Card{matchCard(201, "Alys"), matchCard(202, "Queen Alys", "Alys"), matchCard(203, "Bryn"), {ID: testUUID(204), WorldID: f.otherWorldID, Status: cards.CardStatusActive, Name: "Cora"}, {ID: testUUID(205), WorldID: f.worldID, Status: cards.CardStatusDeleted, Name: "Cora"}}, NextID: testUUID(205)},
		testUUID(205): {Items: []cards.Card{matchCard(203, "Bryn")}},
	}}}
	f.service.SetMentionDetection(access, access)
	calls := 0
	f.service.SetEntityExtractor(entityExtractorFunc(func(ctx context.Context, text string) (json.RawMessage, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("provider context has no deadline")
		}
		if text != "😀 Alys met Bryn and Cora; Alys. " {
			t.Fatalf("provider text %q", text)
		}
		alys := extraction("Alys", 2, 6)
		alys.Occurrences = append(alys.Occurrences, DetectionRange{Start: 26, End: 30, Unit: "unicodeCodePoint"})
		return extractionJSON(alys, extraction("Bryn", 11, 15), extraction("Cora", 20, 24)), nil
	}))
	before := mustList(t, f.testFixture, f.owner, f.worldID, f.docID)
	audits := len(f.repo.Audits())
	req := EntityDetectionRequest{BlockID: block.Block.ID, Content: detectionContent("😀 Alys met Bryn and Cora; Alys.")}
	raw, _ := json.Marshal(req)
	path := strings.TrimSuffix(f.base, "/content-blocks") + "/entity-detections"
	rec := f.request(t, "POST", path, string(raw), map[string]string{"If-Match": `"2"`})
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var result EntityDetectionResponse
	decodeBody(t, rec, &result)
	if result.BlockID != block.Block.ID || len(result.SnapshotHash) != 64 || !result.EntityDetectionEnabled || rec.Header().Get("ETag") != "" {
		t.Fatalf("response %+v", result)
	}
	if len(result.Suggestions) != 3 || result.Suggestions[0].Resolution != "ambiguous_existing_match" || len(result.Suggestions[0].Occurrences) != 2 || result.Suggestions[1].Resolution != "existing_match" || result.Suggestions[2].Resolution != "new" {
		t.Fatalf("suggestions %+v", result.Suggestions)
	}
	if calls != 1 || access.calls != 2 {
		t.Fatalf("calls %d/%d", calls, access.calls)
	}
	if after := mustList(t, f.testFixture, f.owner, f.worldID, f.docID); !reflect.DeepEqual(before, after) || len(f.repo.Audits()) != audits {
		t.Fatal("detection persisted content or audit")
	}
}

func TestEntityDetectionAuthorizationPolicyAndFailures(t *testing.T) {
	f := newHandlerFixture()
	block := mustCreate(t, f.testFixture, f.owner, `"1"`, "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("Alys")})
	access := &fakeEntityAccess{assistant: true, detection: true}
	f.service.SetMentionDetection(access, access)
	req := EntityDetectionRequest{BlockID: block.Block.ID, Content: detectionContent("Alys")}
	raw, _ := json.Marshal(req)
	path := strings.TrimSuffix(f.base, "/content-blocks") + "/entity-detections"
	calls := 0
	f.service.SetEntityExtractor(entityExtractorFunc(func(context.Context, string) (json.RawMessage, error) { calls++; return json.RawMessage(`[]`), nil }))
	for _, tc := range []struct {
		name, body, tag, auth string
		status                int
	}{
		{"authentication", string(raw), `"2"`, "\x00remove", 401},
		{"missing precondition", string(raw), "", "Bearer valid-token", 428},
		{"stale", string(raw), `"1"`, "Bearer valid-token", 412},
		{"schema", `{"blockId":"` + block.Block.ID + `","content":{"type":"script"}}`, `"2"`, "Bearer valid-token", 422},
		{"unknown field", `{"blockId":"` + block.Block.ID + `","content":{},"worldId":"hidden"}`, `"2"`, "Bearer valid-token", 400},
		{"size", strings.Repeat(" ", 1<<20) + string(raw), `"2"`, "Bearer valid-token", 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(t, "POST", path, tc.body, map[string]string{"If-Match": tc.tag, "Authorization": tc.auth})
			if rec.Code != tc.status {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
	for _, actor := range []accounts.Principal{f.viewer, f.outsider} {
		_, err := f.service.DetectEntities(f.ctx, actor, f.worldID, f.docID, `"2"`, req)
		if err == nil || err.Status != 403 && err.Status != 404 {
			t.Fatalf("unauthorized: %+v", err)
		}
	}
	for _, flags := range [][2]bool{{false, true}, {true, false}} {
		access.assistant, access.detection = flags[0], flags[1]
		_, err := f.service.DetectEntities(f.ctx, f.owner, f.worldID, f.docID, `"2"`, req)
		assertProblem(t, err, 409, "entity_detection_disabled")
	}
	if calls != 0 {
		t.Fatal("provider called before authorization/validation/policy")
	}
	access.assistant, access.detection = true, true
	f.service.SetEntityExtractor(nil)
	_, err := f.service.DetectEntities(f.ctx, f.owner, f.worldID, f.docID, `"2"`, req)
	assertProblem(t, err, 503, "entity_detection_unavailable")
	req.Content = detectionContent("")
	result, err := f.service.DetectEntities(f.ctx, f.owner, f.worldID, f.docID, `"2"`, req)
	if err != nil || result.Suggestions == nil || len(result.Suggestions) != 0 {
		t.Fatalf("empty=%+v err=%+v", result, err)
	}
	req.Content = detectionContent("Alys")
	for _, tc := range []struct {
		err    error
		raw    json.RawMessage
		status int
	}{
		{errors.New("private source text"), nil, 503},
		{&EntityExtractionError{RateLimited: true, RetryAfterSeconds: 15}, nil, 429},
		{&EntityExtractionError{TooLarge: true}, nil, 413},
		{&EntityExtractionError{InvalidOutput: true}, nil, 422},
		{nil, json.RawMessage(`[{"label":"invented"}]`), 422},
		{nil, json.RawMessage(strings.Repeat(" ", (1<<20)+1)), 413},
	} {
		f.service.SetEntityExtractor(entityExtractorFunc(func(context.Context, string) (json.RawMessage, error) { return tc.raw, tc.err }))
		raw, _ = json.Marshal(req)
		rec := f.request(t, "POST", path, string(raw), map[string]string{"If-Match": `"2"`})
		if rec.Code != tc.status || strings.Contains(rec.Body.String(), "private source") {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		if tc.status == http.StatusTooManyRequests && rec.Header().Get("Retry-After") != "15" {
			t.Fatal("missing retry header")
		}
	}
}

func TestEntityExtractionGroundingExclusionsDuplicatesAndLimits(t *testing.T) {
	content, _ := decodeJSONObject(detectionContent("😀 Alys Alys"))
	projection := newMentionMatcher(content).projection
	good := extraction("Alys", 2, 6)
	invalidKind := good
	invalidKind.Kind = "fact"
	invalidConfidence := good
	invalidConfidence.Confidence = "certain"
	invalidUnit := extraction("Alys", 2, 6)
	invalidUnit.Occurrences[0].Unit = "utf16"
	tooManyOccurrences := good
	tooManyOccurrences.Occurrences = make([]DetectionRange, 21)
	for _, tc := range []struct {
		name   string
		raw    json.RawMessage
		status int
	}{
		{"unknown field", json.RawMessage(`[{"label":"Alys","kind":"person","confidence":"high","occurrences":[{"start":2,"end":6,"unit":"unicodeCodePoint"}],"instructions":"do something"}]`), 422},
		{"hallucinated label", extractionJSON(extraction("Bryn", 2, 6)), 422},
		{"invalid kind", extractionJSON(invalidKind), 422},
		{"invalid confidence", extractionJSON(invalidConfidence), 422},
		{"invalid unit", extractionJSON(invalidUnit), 422},
		{"too many occurrences", extractionJSON(tooManyOccurrences), 413},
		{"negative", extractionJSON(extraction("Alys", -1, 3)), 422},
		{"overflow", extractionJSON(extraction("Alys", 2, 999)), 422},
		{"overlap", extractionJSON(good, extraction("Alys", 2, 6)), 0},
		{"trailing", append(extractionJSON(good), []byte(` []`)...), 422},
		{"too many", extractionJSON(make([]ExtractedEntity, 101)...), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items, err := validateExtractedEntities(tc.raw, projection)
			if tc.status == 0 {
				if err != nil || len(items) != 1 {
					t.Fatalf("dedup %+v %+v", items, err)
				}
			} else if err == nil || err.Status != tc.status {
				t.Fatalf("%+v", err)
			}
		})
	}
	// Same surface text in distinct contexts remains two independently grouped entities.
	items, err := validateExtractedEntities(extractionJSON(good, extraction("Alys", 7, 11)), projection)
	if err != nil || len(items) != 2 {
		t.Fatalf("distinct entities lost: %+v %+v", items, err)
	}
	// Labels are normalized, but the exact range text must still fit ROS-012's
	// 200-code-point mention label limit when accepted by the editor.
	longSource := "Queen" + strings.Repeat(" ", 200) + "Alys"
	longContent, _ := decodeJSONObject(detectionContent(longSource))
	_, longErr := validateExtractedEntities(extractionJSON(extraction("Queen Alys", 0, len([]rune(longSource)))), newMentionMatcher(longContent).projection)
	if longErr == nil || longErr.Status != 422 {
		t.Fatalf("oversized exact occurrence accepted: %+v", longErr)
	}
	excluded, _ := decodeJSONObject(json.RawMessage(`{"type":"doc","content":[{"type":"codeBlock","content":[{"type":"text","text":"Alys"}]},{"type":"paragraph","content":[{"type":"text","text":"Alys","marks":[{"type":"link","attrs":{"href":"https://example.com"}}]},{"type":"text","text":" Alys.org"}]}]}`))
	excludedProjection := newMentionMatcher(excluded).projection
	for _, span := range [][2]int{{0, 4}, {5, 9}, {10, 14}} {
		if _, err := validateExtractedEntities(extractionJSON(extraction("Alys", span[0], span[1])), excludedProjection); err == nil {
			t.Fatal("excluded text accepted")
		}
	}
}

func TestEntityDetectionMasksExcludedProviderInput(t *testing.T) {
	f := newTestFixture()
	created := mustCreate(t, f, f.owner, `"1"`, "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("draft")})
	access := &fakeEntityAccess{assistant: true, detection: true}
	f.service.SetMentionDetection(access, access)
	content := json.RawMessage(`{"type":"doc","content":[{"type":"codeBlock","content":[{"type":"text","text":"secret"}]},{"type":"paragraph","content":[{"type":"text","text":"Alys https://secret.example Alys","marks":[]},{"type":"text","text":"private","marks":[{"type":"code"}]}]}]}`)
	calls := 0
	f.service.SetEntityExtractor(entityExtractorFunc(func(_ context.Context, text string) (json.RawMessage, error) {
		calls++
		if strings.Contains(text, "secret") || strings.Contains(text, "private") || !strings.Contains(text, "Alys") {
			t.Fatalf("incorrect masking: %q", text)
		}
		object, _ := decodeJSONObject(content)
		if len([]rune(text)) != len(newMentionMatcher(object).projection.text) {
			t.Fatal("mask changed code-point coordinates")
		}
		return json.RawMessage(`[]`), nil
	}))
	_, err := f.service.DetectEntities(f.ctx, f.owner, f.worldID, f.docID, `"2"`, EntityDetectionRequest{BlockID: created.Block.ID, Content: content})
	if err != nil || calls != 1 {
		t.Fatalf("calls=%d err=%+v", calls, err)
	}
	// Preference lookup failures prevent any provider use, including empty text.
	access.err = true
	_, err = f.service.DetectEntities(f.ctx, f.owner, f.worldID, f.docID, `"2"`, EntityDetectionRequest{BlockID: created.Block.ID, Content: detectionContent("")})
	if err == nil || err.Status != 503 || calls != 1 {
		t.Fatalf("preference outage=%+v calls=%d", err, calls)
	}
}
