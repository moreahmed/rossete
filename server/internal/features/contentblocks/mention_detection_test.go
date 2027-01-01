package contentblocks

import (
	"context"
	"encoding/json"
	"fmt"

	"reflect"
	"strings"
	"testing"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
)

func detectionContent(text string) json.RawMessage {
	object, _ := decodeJSONObject(textData(text))
	data, _ := json.Marshal(object["content"])
	return data
}
func matcherFor(text string) *mentionMatcher {
	content, _ := decodeJSONObject(detectionContent(text))
	return newMentionMatcher(content)
}
func matchCard(id int, name string, aliases ...string) cards.Card {
	return cards.Card{ID: testUUID(id), WorldID: testUUID(1), Status: cards.CardStatusActive, Name: name, Aliases: aliases}
}

func TestMentionMatcherUnicodeAndBoundaries(t *testing.T) {
	m := matcherFor("😀 CAFE\u0301 met STRASSE and Straße; Cafeteria, xCafé, Café_ and Café.")
	m.addCard(matchCard(200, "Café", "CAFÉ", "cafe\u0301"))
	m.addCard(matchCard(201, "Straße"))
	matches := m.matches()
	if len(matches) != 4 {
		t.Fatalf("matches=%+v", matches)
	}
	if matches[0].Range.Start != 2 || matches[0].Range.End != 7 || matches[0].MatchedText != "CAFE\u0301" {
		t.Fatalf("original Unicode offsets=%+v", matches[0])
	}
	if len(matches[0].Candidates) != 1 || matches[0].Candidates[0].MatchKind != "name" {
		t.Fatalf("dedup=%+v", matches[0])
	}
	partial := matcherFor("ß")
	partial.addCard(matchCard(202, "s"))
	if len(partial.matches()) != 0 {
		t.Fatal("matched half of a folded character")
	}
}

func TestMentionMatcherAmbiguityAndOverlaps(t *testing.T) {
	m := matcherFor("Queen Alys visits North Tower")
	m.addCard(matchCard(201, "Alys"))
	m.addCard(matchCard(202, "Queen Alys"))
	m.addCard(matchCard(203, "Queen Alys"))
	m.addCard(matchCard(204, "Tower"))
	m.addCard(matchCard(205, "North Tower"))
	matches := m.matches()
	if len(matches) != 3 || matches[0].Resolution != "ambiguous" || matches[1].MatchedText != "Alys" || matches[2].MatchedText != "North Tower" {
		t.Fatalf("matches=%+v", matches)
	}
	reverse := matcherFor("Queen Alys visits North Tower")
	for _, card := range []cards.Card{matchCard(205, "North Tower"), matchCard(204, "Tower"), matchCard(203, "Queen Alys"), matchCard(202, "Queen Alys"), matchCard(201, "Alys")} {
		reverse.addCard(card)
	}
	if !reflect.DeepEqual(matches, reverse.matches()) {
		t.Fatal("result depended on Card order")
	}
}

func TestMentionMatcherProjectionAndExclusions(t *testing.T) {
	content := map[string]any{"type": "doc", "content": []any{
		map[string]any{"type": "paragraph", "content": []any{
			map[string]any{"type": "text", "text": "Queen "}, map[string]any{"type": "text", "text": "Alys", "marks": []any{map[string]any{"type": "bold"}}},
			map[string]any{"type": "hardBreak"}, map[string]any{"type": "cardMention", "attrs": map[string]any{"cardId": testUUID(300), "label": "Alys"}},
			map[string]any{"type": "text", "text": " Alys", "marks": []any{map[string]any{"type": "code"}}},
			map[string]any{"type": "text", "text": " Alys", "marks": []any{map[string]any{"type": "link", "attrs": map[string]any{"href": "https://example.com"}}}},
			map[string]any{"type": "text", "text": " https://example.com/Alys www.Alys.com Alys@example.com Alys.org"},
		}},
		map[string]any{"type": "codeBlock", "content": []any{map[string]any{"type": "text", "text": "Alys"}}},
		map[string]any{"type": "horizontalRule"},
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Alys"}}},
	}}
	m := newMentionMatcher(content)
	m.addCard(matchCard(201, "Queen Alys"))
	m.addCard(matchCard(202, "Alys"))
	matches := m.matches()
	if len(matches) != 2 || matches[0].MatchedText != "Queen Alys" {
		t.Fatalf("matches=%+v", matches)
	}
	text := string(m.projection.text)
	if !strings.HasSuffix(text, "\nAlys\n\nAlys\n") {
		t.Fatalf("projection=%q", text)
	}
	last := matches[1]
	if string(m.projection.text[last.Range.Start:last.Range.End]) != "Alys" {
		t.Fatal("projection did not round-trip")
	}
}

func TestMentionMatcherLimits(t *testing.T) {
	m := matcherFor("Alys")
	for i := 0; i < 20; i++ {
		if !m.addCard(matchCard(300+i, "Alys")) {
			t.Fatal("early limit")
		}
	}
	if m.addCard(matchCard(400, "Alys")) {
		t.Fatal("candidate overflow accepted")
	}
	m = matcherFor(strings.Repeat("Alys ", 501))
	if m.addCard(matchCard(300, "Alys")) {
		t.Fatal("range overflow accepted")
	}
}

type fakeDetectionAccess struct {
	enabled bool
	pages   map[string]cards.MentionCandidatePage
	err     bool
	calls   int
}

func (f *fakeDetectionAccess) GetPreferences(_ context.Context, _ accounts.Principal, worldID string) (worlds.WorldPreferences, bool, *worlds.ServiceError) {
	if f.err {
		return worlds.WorldPreferences{}, false, &worlds.ServiceError{Status: 503, Code: "service_unavailable"}
	}
	return worlds.WorldPreferences{WorldID: worldID, AI: worlds.AIPreferences{AutoLinkingEnabled: f.enabled}}, false, nil
}
func (f *fakeDetectionAccess) MentionCandidates(_ context.Context, _ accounts.Principal, _, cursor string) (cards.MentionCandidatePage, *cards.ServiceError) {
	f.calls++
	return f.pages[cursor], nil
}

func TestMentionDetectionHTTPContractAndPersistence(t *testing.T) {
	f := newHandlerFixture()
	created := mustCreate(t, f.testFixture, f.owner, `"1"`, "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("draft")})
	access := &fakeDetectionAccess{enabled: true, pages: map[string]cards.MentionCandidatePage{
		"":            {Items: []cards.Card{matchCard(201, "Queen Alys"), {ID: testUUID(210), WorldID: f.otherWorldID, Status: cards.CardStatusActive, Name: "Queen Alys"}, {ID: testUUID(211), WorldID: f.worldID, Status: cards.CardStatusDeleted, Name: "Queen Alys"}}, NextID: testUUID(201)},
		testUUID(201): {Items: []cards.Card{matchCard(202, "Alys", "Queen Alys")}},
	}}
	f.service.SetMentionDetection(access, access)
	path := strings.TrimSuffix(f.base, "/content-blocks") + "/card-mention-detections"
	body := func(mode string, content json.RawMessage) string {
		raw, _ := json.Marshal(DetectionRequest{BlockID: created.Block.ID, Mode: mode, Content: content})
		return string(raw)
	}
	before := mustList(t, f.testFixture, f.owner, f.worldID, f.docID)
	auditCount := len(f.repo.Audits())
	rec := f.request(t, "POST", path, body("automatic", detectionContent("Queen Alys")), map[string]string{"If-Match": `"2"`})
	if rec.Code != 200 || rec.Header().Get("ETag") != "" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var detected DetectionResponse
	decodeBody(t, rec, &detected)
	if len(detected.Matches) != 2 || detected.Matches[0].Resolution != "ambiguous" || len(detected.Matches[0].Candidates) != 2 || access.calls != 2 {
		t.Fatalf("detected=%+v calls=%d", detected, access.calls)
	}
	if after := mustList(t, f.testFixture, f.owner, f.worldID, f.docID); !reflect.DeepEqual(before, after) || len(f.repo.Audits()) != auditCount {
		t.Fatal("preview mutated content or audit")
	}
	firstHash := detected.SnapshotHash
	rec = f.request(t, "POST", path, body("review", detectionContent("Queen Alys")), map[string]string{"If-Match": `"2"`})
	decodeBody(t, rec, &detected)
	if firstHash != detected.SnapshotHash {
		t.Fatal("unstable snapshot hash")
	}
	for _, tc := range []struct {
		name, mode, tag, content, auth string
		status                         int
	}{
		{"no auth", "review", `"2"`, string(detectionContent("Alys")), "\x00remove", 401},
		{"missing ETag", "review", "", string(detectionContent("Alys")), "Bearer valid-token", 428},
		{"stale", "review", `"1"`, string(detectionContent("Alys")), "Bearer valid-token", 412},
		{"invalid mode", "other", `"2"`, string(detectionContent("Alys")), "Bearer valid-token", 400},
		{"invalid schema", "review", `"2"`, `{"type":"doc","content":[{"type":"script"}]}`, "Bearer valid-token", 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(t, "POST", path, body(tc.mode, json.RawMessage(tc.content)), map[string]string{"If-Match": tc.tag, "Authorization": tc.auth})
			if rec.Code != tc.status {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
	access.enabled = false
	rec = f.request(t, "POST", path, body("automatic", detectionContent("Alys")), map[string]string{"If-Match": `"2"`})
	if rec.Code != 409 {
		t.Fatalf("disabled=%d %s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, "POST", path, body("review", detectionContent("")), map[string]string{"If-Match": `"2"`})
	decodeBody(t, rec, &detected)
	if rec.Code != 200 || detected.Matches == nil || len(detected.Matches) != 0 || detected.AutoLinkingEnabled {
		t.Fatalf("empty review=%d %s", rec.Code, rec.Body.String())
	}
	access.err = true
	rec = f.request(t, "POST", path, body("review", detectionContent("Alys")), map[string]string{"If-Match": `"2"`})
	if rec.Code != 503 {
		t.Fatalf("outage=%d", rec.Code)
	}
	access.err = false
	for _, actor := range []accounts.Principal{f.viewer, f.outsider} {
		_, err := f.service.DetectMentions(f.ctx, actor, f.worldID, f.docID, `"2"`, DetectionRequest{BlockID: created.Block.ID, Mode: "review", Content: detectionContent("Alys")})
		if err == nil || (err.Status != 403 && err.Status != 404) {
			t.Fatalf("authorization actor=%s err=%+v", actor.AccountID, err)
		}
	}
	rec = f.request(t, "POST", path, fmt.Sprintf(`{"blockId":%q,"mode":"review","content":%s}`, created.Block.ID, detectionContent(strings.Repeat("x", (1<<20)+1))), map[string]string{"If-Match": `"2"`})
	if rec.Code != 413 {
		t.Fatalf("size=%d %s", rec.Code, rec.Body.String())
	}
}

func TestDetectedMentionSaveRevalidatesAndRescanIsEmpty(t *testing.T) {
	f := newTestFixture()
	created := mustCreate(t, f, f.owner, `"1"`, "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("Alys")})
	card := matchCard(201, "Alys")
	access := &fakeDetectionAccess{enabled: true, pages: map[string]cards.MentionCandidatePage{"": {Items: []cards.Card{card}}}}
	f.service.SetMentionDetection(access, access)
	request := DetectionRequest{BlockID: created.Block.ID, Mode: "automatic", Content: detectionContent("Alys")}
	result, svcErr := f.service.DetectMentions(f.ctx, f.owner, f.worldID, f.docID, `"2"`, request)
	if svcErr != nil || len(result.Matches) != 1 {
		t.Fatalf("detection=%+v err=%+v", result, svcErr)
	}
	available := true
	f.service.SetCardAccess(cardAccessFunc(func(_ context.Context, _ accounts.Principal, worldID, cardID string) (cards.Card, *cards.ServiceError) {
		if !available {
			return cards.Card{}, &cards.ServiceError{Status: 404, Code: "card_not_found"}
		}
		return card, nil
	}))
	accepted := mentionData(mentionNode(result.Matches[0].Candidates[0].CardID, result.Matches[0].MatchedText))
	available = false
	_, svcErr = f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, `"2"`, UpdateRequest{Data: accepted})
	if svcErr == nil || svcErr.Status != 422 {
		t.Fatalf("stale candidate accepted: %+v", svcErr)
	}
	available = true
	saved, svcErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, `"2"`, UpdateRequest{Data: accepted})
	if svcErr != nil || saved.Version != 3 {
		t.Fatalf("save=%+v err=%+v", saved, svcErr)
	}
	object, _ := decodeJSONObject(saved.Block.Data)
	request.Content, _ = json.Marshal(object["content"])
	// The persisted historical mention remains valid after target access is lost.
	available = false
	result, svcErr = f.service.DetectMentions(f.ctx, f.owner, f.worldID, f.docID, `"3"`, request)
	if svcErr != nil || len(result.Matches) != 0 {
		t.Fatalf("repeat detection=%+v err=%+v", result, svcErr)
	}
	request.BlockID = testUUID(999)
	_, svcErr = f.service.DetectMentions(f.ctx, f.owner, f.worldID, f.docID, `"3"`, request)
	if svcErr == nil || svcErr.Status != 404 {
		t.Fatalf("unknown block=%+v", svcErr)
	}
}
