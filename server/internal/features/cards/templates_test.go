package cards

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards/catalogseed"
	"rossete/internal/features/worlds"
)

func decodeCardTemplate(t *testing.T, rec *httptest.ResponseRecorder) CardTemplate {
	t.Helper()
	var template CardTemplate
	if err := json.Unmarshal(rec.Body.Bytes(), &template); err != nil {
		t.Fatalf("decode card template: %v body=%s", err, rec.Body.String())
	}
	return template
}

func decodeCardTemplateList(t *testing.T, rec *httptest.ResponseRecorder) []CardTemplate {
	t.Helper()
	var payload struct {
		Items []CardTemplate `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode card template list: %v body=%s", err, rec.Body.String())
	}
	if payload.Items == nil {
		t.Fatalf("card template list items must be a JSON array: %s", rec.Body.String())
	}
	return payload.Items
}

func decodeCardTemplateApply(t *testing.T, rec *httptest.ResponseRecorder) CardTemplateApplyResult {
	t.Helper()
	var result CardTemplateApplyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode template apply: %v body=%s", err, rec.Body.String())
	}
	return result
}

func TestHTTPCardTemplateValidationAndAuthorization(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	hero := cardType.Subtypes[0]
	otherType := f.createType("admin", `{"name":"Other"}`)
	archivedType := f.createType("admin", `{"name":"Archived Type"}`)
	rec := f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+archivedType.ID, "admin", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive type for template validation status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardOtherWorldID+"/card-types", "owner",
		`{"name":"Character"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create other-world type status = %d body=%s", rec.Code, rec.Body.String())
	}
	otherWorldType := decodeCardType(t, rec)

	base := "/api/v1/worlds/" + cardWorldID + "/card-templates"
	validBody := fmt.Sprintf(`{"name":"Template","typeId":%q,"propertyValues":{"title":"Title"}}`, cardType.ID)

	rec = f.request(http.MethodPost, base, "", validBody, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated template create status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, base, "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated template list status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, role := range []string{"editor", "viewer"} {
		rec = f.request(http.MethodPost, base, role, validBody, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s template create status = %d body=%s", role, rec.Code, rec.Body.String())
		}
	}
	outsiderActual := f.request(http.MethodGet, base, "outsider", "", nil)
	outsiderMissing := f.request(http.MethodGet, "/api/v1/worlds/"+cardMissingWorldID+"/card-templates", "outsider", "", nil)
	if outsiderActual.Code != http.StatusNotFound || outsiderMissing.Code != http.StatusNotFound ||
		outsiderActual.Body.String() != outsiderMissing.Body.String() {
		t.Fatalf("outsider template responses differ: actual=%d/%s missing=%d/%s",
			outsiderActual.Code, outsiderActual.Body.String(), outsiderMissing.Code, outsiderMissing.Body.String())
	}
	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	if rec.Code != http.StatusOK || len(decodeCardTemplateList(t, rec)) != 0 {
		t.Fatalf("empty template list status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "false" ||
		rec.Header().Get("X-Rossete-Can-Create-Cards") != "false" {
		t.Fatalf("viewer template capability headers = %v", rec.Header())
	}

	for _, tc := range []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"malformed", `{"name":`, http.StatusBadRequest, ""},
		{"null body", `null`, http.StatusBadRequest, ""},
		{"unknown field", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"unknown":true}`, cardType.ID), http.StatusBadRequest, ""},
		{"immutable id", fmt.Sprintf(`{"id":%q,"name":"X","typeId":%q,"propertyValues":{"title":"T"}}`, cardMissingCardID, cardType.ID), http.StatusBadRequest, ""},
		{"immutable world", fmt.Sprintf(`{"worldId":%q,"name":"X","typeId":%q,"propertyValues":{"title":"T"}}`, cardWorldID, cardType.ID), http.StatusBadRequest, ""},
		{"status on create", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"status":"active"}`, cardType.ID), http.StatusBadRequest, ""},
		{"version on create", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"version":1}`, cardType.ID), http.StatusBadRequest, ""},
		{"missing name", fmt.Sprintf(`{"typeId":%q,"propertyValues":{"title":"T"}}`, cardType.ID), http.StatusUnprocessableEntity, "name"},
		{"null name", fmt.Sprintf(`{"name":null,"typeId":%q,"propertyValues":{"title":"T"}}`, cardType.ID), http.StatusUnprocessableEntity, "name"},
		{"blank name", fmt.Sprintf(`{"name":"  ","typeId":%q,"propertyValues":{"title":"T"}}`, cardType.ID), http.StatusUnprocessableEntity, "name"},
		{"long name", fmt.Sprintf(`{"name":%q,"typeId":%q,"propertyValues":{"title":"T"}}`, strings.Repeat("a", 121), cardType.ID), http.StatusUnprocessableEntity, "name"},
		{"missing type", `{"name":"X","propertyValues":{}}`, http.StatusUnprocessableEntity, "typeId"},
		{"invalid type", `{"name":"X","typeId":"not-a-uuid","propertyValues":{}}`, http.StatusUnprocessableEntity, "typeId"},
		{"unknown type", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{}}`, cardMissingCardID), http.StatusUnprocessableEntity, "typeId"},
		{"cross-world type", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{}}`, otherWorldType.ID), http.StatusUnprocessableEntity, "typeId"},
		{"archived type", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{}}`, archivedType.ID), http.StatusUnprocessableEntity, "typeId"},
		{"invalid subtype", fmt.Sprintf(`{"name":"X","typeId":%q,"subtypeId":"not-a-uuid","propertyValues":{"title":"T"}}`, cardType.ID), http.StatusUnprocessableEntity, "subtypeId"},
		{"unknown subtype", fmt.Sprintf(`{"name":"X","typeId":%q,"subtypeId":%q,"propertyValues":{"title":"T"}}`, cardType.ID, cardMissingCardID), http.StatusUnprocessableEntity, "subtypeId"},
		{"wrong type subtype", fmt.Sprintf(`{"name":"X","typeId":%q,"subtypeId":%q,"propertyValues":{}}`, otherType.ID, hero.ID), http.StatusUnprocessableEntity, "subtypeId"},
		{"null property values", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":null}`, cardType.ID), http.StatusUnprocessableEntity, "propertyValues"},
		{"missing required property", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{}}`, cardType.ID), http.StatusUnprocessableEntity, "propertyValues.title"},
		{"unknown property", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T","extra":"x"}}`, cardType.ID), http.StatusUnprocessableEntity, "propertyValues.extra"},
		{"wrong property type", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T","power":"high"}}`, cardType.ID), http.StatusUnprocessableEntity, "propertyValues.power"},
		{"null content blocks", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"contentBlocks":null}`, cardType.ID), http.StatusUnprocessableEntity, "contentBlocks"},
		{"invalid block id", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"contentBlocks":[{"id":"bad","type":"text","data":{"text":"Hi"}}]}`, cardType.ID), http.StatusUnprocessableEntity, "contentBlocks[0].id"},
		{"unregistered block type", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"contentBlocks":[{"id":%q,"type":"bogus","data":{}}]}`, cardType.ID, cardBlockID1), http.StatusUnprocessableEntity, "contentBlocks[0].type"},
		{"invalid block data", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"contentBlocks":[{"id":%q,"type":"text","data":{}}]}`, cardType.ID, cardBlockID1), http.StatusUnprocessableEntity, "contentBlocks[0].data.text"},
		{"unknown block field", fmt.Sprintf(`{"name":"X","typeId":%q,"propertyValues":{"title":"T"},"contentBlocks":[{"id":%q,"type":"text","data":{"text":"Hi"},"extra":true}]}`, cardType.ID, cardBlockID1), http.StatusUnprocessableEntity, "contentBlocks[0].extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPost, base, "admin", tc.body, nil)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.field != "" {
				payload := decodeCardError(t, rec)
				if !hasCardFieldError(payload, tc.field) {
					t.Fatalf("missing field error %q: %+v", tc.field, payload.FieldErrors)
				}
			}
		})
	}

	rec = f.request(http.MethodGet, base, "admin", "", nil)
	if rec.Code != http.StatusOK || len(decodeCardTemplateList(t, rec)) != 0 {
		t.Fatalf("invalid creates persisted templates: %d %s", rec.Code, rec.Body.String())
	}
	// Platform administrators do not bypass World membership.
	platformActual := f.request(http.MethodGet, base, "platform", "", nil)
	platformMissing := f.request(http.MethodGet, "/api/v1/worlds/"+cardMissingWorldID+"/card-templates", "platform", "", nil)
	if platformActual.Code != http.StatusNotFound || platformMissing.Code != http.StatusNotFound ||
		platformActual.Body.String() != platformMissing.Body.String() {
		t.Fatalf("platform admin template access was not non-disclosing: actual=%d/%s missing=%d/%s",
			platformActual.Code, platformActual.Body.String(), platformMissing.Code, platformMissing.Body.String())
	}
	rec = f.request(http.MethodPost, base, "platform", validBody, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("platform admin template create status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Super-admin World access follows the existing ROS-002 behavior.
	rec = f.request(http.MethodGet, base, "super", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("super admin template list status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardTemplateCRUDApplyAndArchive(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	hero := cardType.Subtypes[0]
	villain := cardType.Subtypes[1]
	otherType := f.createType("admin", `{"name":"Other"}`)
	target := f.createCard("editor", fmt.Sprintf(
		`{"name":"Mentor Target","typeId":%q,"properties":{"title":"Target"}}`, cardType.ID,
	), nil)

	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardOtherWorldID+"/card-types", "owner",
		`{"name":"Character"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create other-world type status = %d body=%s", rec.Code, rec.Body.String())
	}
	otherWorldType := decodeCardType(t, rec)

	base := "/api/v1/worlds/" + cardWorldID + "/card-templates"
	createBody := fmt.Sprintf(`{
		"name":"  Investigator  ",
		"typeId":%q,
		"subtypeId":%q,
		"propertyValues":{
			"title":"Template Title",
			"power":7,
			"born":"2026-01-02T03:04:05Z",
			"alive":true,
			"tier":"S",
			"mentor":{"cardId":%q}
		},
		"contentBlocks":[{"id":%q,"type":"text","data":{"text":"Notes"}}]
	}`, cardType.ID, hero.ID, target.ID, cardBlockID1)
	rec = f.request(http.MethodPost, base, "admin", createBody,
		map[string]string{"X-Request-ID": "req-template-create"})
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	template := decodeCardTemplate(t, rec)
	if template.ID == "" || rec.Header().Get("Location") != "/api/v1/worlds/"+cardWorldID+"/card-templates/"+template.ID {
		t.Fatalf("template identity/Location mismatch: id=%q headers=%v", template.ID, rec.Header())
	}
	if rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "true" ||
		rec.Header().Get("X-Rossete-Can-Create-Cards") != "true" {
		t.Fatalf("admin template capability headers = %v", rec.Header())
	}
	if template.WorldID != cardWorldID || template.Name != "Investigator" || template.TypeID != cardType.ID ||
		template.SubtypeID == nil || *template.SubtypeID != hero.ID ||
		template.Status != CardTemplateStatusActive || template.Version != 1 ||
		template.CreatedAt.IsZero() || !template.CreatedAt.Equal(template.UpdatedAt) {
		t.Fatalf("unexpected created template: %+v", template)
	}
	if template.PropertyValues["title"] != "Template Title" || template.PropertyValues["power"] != float64(7) ||
		template.PropertyValues["alive"] != true || template.PropertyValues["tier"] != "S" {
		t.Fatalf("unexpected template properties: %+v", template.PropertyValues)
	}
	mentor, ok := template.PropertyValues["mentor"].(map[string]any)
	if !ok || mentor["cardId"] != strings.ToLower(target.ID) {
		t.Fatalf("unexpected template reference: %+v", template.PropertyValues["mentor"])
	}
	if len(template.ContentBlocks) != 1 || template.ContentBlocks[0].ID != cardBlockID1 ||
		template.ContentBlocks[0].Type != "text" || template.ContentBlocks[0].Data["text"] != "Notes" {
		t.Fatalf("unexpected template content blocks: %+v", template.ContentBlocks)
	}
	audits := f.repo.AuditEntries()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != EventCardTemplateCreated || lastAudit.ResourceType != "card_template" ||
		lastAudit.ResourceID != template.ID || lastAudit.ActorID != cardAdminID ||
		lastAudit.WorldID != cardWorldID || lastAudit.CorrelationID != "req-template-create" {
		t.Fatalf("unexpected template create audit: %+v", lastAudit)
	}
	changed := map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		changed[field] = true
	}
	for _, field := range []string{"name", "typeId", "subtypeId", "propertyValues", "contentBlocks"} {
		if !changed[field] {
			t.Fatalf("template create audit missing %q: %+v", field, lastAudit.ChangedFields)
		}
	}
	lastEvent := f.events.Events[len(f.events.Events)-1]
	if lastEvent.Type != EventCardTemplateCreated || lastEvent.CardTemplateID != template.ID ||
		lastEvent.Version != 1 || lastEvent.WorldID != cardWorldID {
		t.Fatalf("unexpected template create event: %+v", lastEvent)
	}

	// Active template names are unique per World and Card type, case-insensitively.
	rec = f.request(http.MethodPost, base, "admin", fmt.Sprintf(
		`{"name":"investigator","typeId":%q,"propertyValues":{"title":"Dup"}}`, cardType.ID,
	), nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "card_template_conflict" ||
		!hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("duplicate template status = %d body=%s", rec.Code, rec.Body.String())
	}
	// The same name is allowed under another type or another World.
	rec = f.request(http.MethodPost, base, "admin", fmt.Sprintf(`{"name":"Investigator","typeId":%q}`, otherType.ID), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("same template name under another type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardOtherWorldID+"/card-templates", "owner",
		fmt.Sprintf(`{"name":"Investigator","typeId":%q}`, otherWorldType.ID), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("same template name in another world status = %d body=%s", rec.Code, rec.Body.String())
	}
	otherWorldTemplate := decodeCardTemplate(t, rec)
	rec = f.request(http.MethodGet, base+"/"+otherWorldTemplate.ID, "admin", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-world template get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, base, "admin", fmt.Sprintf(
		`{"name":"Rival","typeId":%q,"propertyValues":{"title":"Rival"}}`, cardType.ID,
	), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create rival template status = %d body=%s", rec.Code, rec.Body.String())
	}
	rival := decodeCardTemplate(t, rec)

	// Listing is World-scoped, sorted, filterable, and hides archived templates from non-managers.
	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list templates status = %d body=%s", rec.Code, rec.Body.String())
	}
	listed := decodeCardTemplateList(t, rec)
	if len(listed) != 3 {
		t.Fatalf("template list = %+v", listed)
	}
	for _, item := range listed {
		if item.WorldID != cardWorldID || item.Status != CardTemplateStatusActive || item.Version != 1 {
			t.Fatalf("unexpected listed template: %+v", item)
		}
	}
	rec = f.request(http.MethodGet, base+"?typeId="+cardType.ID, "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 2 {
		t.Fatalf("type-filtered templates = %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?typeId="+otherType.ID, "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 1 || items[0].TypeID != otherType.ID {
		t.Fatalf("other type templates = %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?typeId=not-a-uuid", "viewer", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid type filter status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, base+"/"+template.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` ||
		decodeCardTemplate(t, rec).ID != template.ID {
		t.Fatalf("viewer get template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodGet, base+"/not-a-uuid", "viewer", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid template id get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, base+"/"+cardMissingCardID, "viewer", "", nil)
	if rec.Code != http.StatusNotFound || decodeCardError(t, rec).Code != "card_template_not_found" {
		t.Fatalf("missing template get status = %d body=%s", rec.Code, rec.Body.String())
	}

	// PATCH is a strict merge-patch with optimistic concurrency.
	templatePath := base + "/" + template.ID
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"No Match"}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing template If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"Stale"}`,
		map[string]string{"If-Match": `"9"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` ||
		decodeCardError(t, rec).Code != "precondition_failed" {
		t.Fatalf("stale template patch status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "admin", `{}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty template patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{
		`{"id":"` + template.ID + `"}`,
		`{"worldId":"` + cardWorldID + `"}`,
		`{"typeId":"` + otherType.ID + `"}`,
		`{"version":2}`,
		`{"unknown":true}`,
	} {
		rec = f.request(http.MethodPatch, templatePath, "admin", body, map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("immutable/unknown template patch %s status = %d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct {
		body   string
		status int
		field  string
	}{
		{`{"name":null}`, http.StatusUnprocessableEntity, "name"},
		{`{"name":"  "}`, http.StatusUnprocessableEntity, "name"},
		{`{"status":"archived"}`, http.StatusUnprocessableEntity, "status"},
		{`{"status":"deleted"}`, http.StatusUnprocessableEntity, "status"},
		{`{"subtypeId":"` + cardMissingCardID + `"}`, http.StatusUnprocessableEntity, "subtypeId"},
		{`{"propertyValues":{"power":"bad"}}`, http.StatusUnprocessableEntity, "propertyValues.power"},
		{`{"propertyValues":null}`, http.StatusUnprocessableEntity, "propertyValues"},
		{`{"contentBlocks":[{"id":"` + cardBlockID1 + `","type":"text","data":{}}]}`, http.StatusUnprocessableEntity, "contentBlocks[0].data.text"},
	} {
		rec = f.request(http.MethodPatch, templatePath, "admin", tc.body, map[string]string{"If-Match": `"1"`})
		if rec.Code != tc.status || !hasCardFieldError(decodeCardError(t, rec), tc.field) {
			t.Fatalf("template patch %s status = %d want=%d field=%s body=%s",
				tc.body, rec.Code, tc.status, tc.field, rec.Body.String())
		}
	}
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"rival"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusConflict || !hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("duplicate template rename status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "editor", `{"name":"Nope"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor template patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, templatePath, "viewer", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer template archive status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, templatePath, "admin", "", nil)
	if got := decodeCardTemplate(t, rec); got.Version != 1 || got.Name != "Investigator" {
		t.Fatalf("failed template patches mutated template: %+v", got)
	}

	updateBody := fmt.Sprintf(`{
		"name":"  Hero Archetype  ",
		"subtypeId":%q,
		"propertyValues":{"title":"Updated Template Title","alive":false},
		"contentBlocks":[]
	}`, villain.ID)
	rec = f.request(http.MethodPatch, templatePath, "admin", updateBody,
		map[string]string{"If-Match": `"1"`, "X-Request-ID": "req-template-update"})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("template update status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	updated := decodeCardTemplate(t, rec)
	if updated.Name != "Hero Archetype" || updated.SubtypeID == nil || *updated.SubtypeID != villain.ID ||
		updated.Version != 2 || len(updated.PropertyValues) != 2 ||
		updated.PropertyValues["title"] != "Updated Template Title" || updated.PropertyValues["alive"] != false ||
		len(updated.ContentBlocks) != 0 || updated.ContentBlocks == nil ||
		!updated.CreatedAt.Equal(template.CreatedAt) || !updated.UpdatedAt.After(template.UpdatedAt) ||
		updated.TypeID != cardType.ID {
		t.Fatalf("unexpected updated template: %+v", updated)
	}
	audits = f.repo.AuditEntries()
	lastAudit = audits[len(audits)-1]
	if lastAudit.Action != EventCardTemplateUpdated || lastAudit.ResourceType != "card_template" ||
		lastAudit.ResourceID != template.ID || lastAudit.CorrelationID != "req-template-update" {
		t.Fatalf("unexpected template update audit: %+v", lastAudit)
	}
	changed = map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		changed[field] = true
	}
	if !changed["name"] || !changed["subtypeId"] || !changed["propertyValues"] ||
		!changed["contentBlocks"] || changed["typeId"] {
		t.Fatalf("unexpected template update changed fields: %+v", lastAudit.ChangedFields)
	}
	lastEvent = f.events.Events[len(f.events.Events)-1]
	if lastEvent.Type != EventCardTemplateUpdated || lastEvent.CardTemplateID != template.ID ||
		lastEvent.Version != 2 {
		t.Fatalf("unexpected template update event: %+v", lastEvent)
	}

	// A self-equivalent merge patch does not bump the version or emit an audit/event.
	auditCount := len(f.repo.AuditEntries())
	eventCount := len(f.events.Events)
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"Hero Archetype"}`,
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("no-op template patch status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if len(f.repo.AuditEntries()) != auditCount || len(f.events.Events) != eventCount {
		t.Fatalf("no-op template patch emitted audit/event")
	}

	// Apply returns a normalized draft and never creates a Card or emits a mutation event.
	cardsBefore, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cardsBefore) != 1 {
		t.Fatalf("cards before apply = %d err=%v", len(cardsBefore), err)
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "viewer", "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer template apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	eventsBeforeApply := len(f.events.Events)
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("template apply status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != template.ID || applied.TemplateVersion != 2 ||
		applied.TypeID != cardType.ID || applied.SubtypeID == nil || *applied.SubtypeID != villain.ID ||
		len(applied.Properties) != 2 || applied.Properties["title"] != "Updated Template Title" ||
		applied.Properties["alive"] != false || len(applied.ContentBlocks) != 0 || applied.ContentBlocks == nil {
		t.Fatalf("unexpected apply result: %+v", applied)
	}
	cardsAfter, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cardsAfter) != 1 || len(f.events.Events) != eventsBeforeApply {
		t.Fatalf("apply created a card or event: cards=%d events=%d err=%v",
			len(cardsAfter), len(f.events.Events)-eventsBeforeApply, err)
	}
	created := f.createCard("editor", fmt.Sprintf(
		`{"name":"Applied Hero","typeId":%q,"subtypeId":%q,"properties":{"title":"Updated Template Title","alive":false}}`,
		applied.TypeID, *applied.SubtypeID,
	), nil)
	if created.SubtypeID == nil || *created.SubtypeID != villain.ID || created.Properties["title"] != "Updated Template Title" {
		t.Fatalf("card created from template draft = %+v", created)
	}

	// Later template changes do not mutate existing Cards.
	rec = f.request(http.MethodPatch, templatePath, "admin",
		`{"propertyValues":{"title":"Later Template Title"}}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("template later update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+created.ID, "viewer", "", nil)
	if got := decodeCard(t, rec); got.Properties["title"] != "Updated Template Title" || got.Version != 1 {
		t.Fatalf("template update mutated existing card: %+v", got)
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` ||
		decodeCardTemplateApply(t, rec).Properties["title"] != "Later Template Title" {
		t.Fatalf("apply after template update status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Archive is idempotent, hides the template from non-managers, and retains it historically.
	rec = f.request(http.MethodDelete, templatePath, "admin", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("stale template archive status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodDelete, templatePath, "admin", "", nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing template archive If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, templatePath, "editor", "", map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor template archive status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, templatePath, "admin", "",
		map[string]string{"If-Match": `"3"`, "X-Request-ID": "req-template-archive"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("template archive status = %d body=%s", rec.Code, rec.Body.String())
	}
	audits = f.repo.AuditEntries()
	lastAudit = audits[len(audits)-1]
	if lastAudit.Action != EventCardTemplateArchived || lastAudit.ResourceType != "card_template" ||
		lastAudit.ResourceID != template.ID || lastAudit.CorrelationID != "req-template-archive" ||
		len(lastAudit.ChangedFields) != 1 || lastAudit.ChangedFields[0] != "status" {
		t.Fatalf("unexpected template archive audit: %+v", lastAudit)
	}
	lastEvent = f.events.Events[len(f.events.Events)-1]
	if lastEvent.Type != EventCardTemplateArchived || lastEvent.CardTemplateID != template.ID ||
		lastEvent.Version != 4 {
		t.Fatalf("unexpected template archive event: %+v", lastEvent)
	}
	auditCount = len(f.repo.AuditEntries())
	eventCount = len(f.events.Events)
	rec = f.request(http.MethodDelete, templatePath, "admin", "", map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusNoContent || len(f.repo.AuditEntries()) != auditCount || len(f.events.Events) != eventCount {
		t.Fatalf("repeated template archive status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, templatePath, "viewer", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("viewer archived template get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, templatePath, "admin", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("manager archived template get status = %d body=%s", rec.Code, rec.Body.String())
	}
	archived := decodeCardTemplate(t, rec)
	if archived.Status != CardTemplateStatusArchived || archived.Version != 4 {
		t.Fatalf("unexpected archived template: %+v", archived)
	}
	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 2 {
		t.Fatalf("viewer active list after archive = %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?includeArchived=true", "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 2 {
		t.Fatalf("viewer includeArchived leaked archive = %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?includeArchived=true", "admin", "", nil)
	items := decodeCardTemplateList(t, rec)
	if len(items) != 3 {
		t.Fatalf("manager includeArchived list = %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?includeArchived=true&typeId="+cardType.ID, "admin", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 2 {
		t.Fatalf("manager type includeArchived list = %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?includeArchived=true&typeId="+cardType.ID, "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 1 || items[0].ID != rival.ID {
		t.Fatalf("viewer type includeArchived list = %+v", items)
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "invalid_state" {
		t.Fatalf("archived template apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	cardsAfter, err = f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cardsAfter) != 2 {
		t.Fatalf("archived template apply created card: %d err=%v", len(cardsAfter), err)
	}
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"Blocked"}`,
		map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "invalid_state" {
		t.Fatalf("archived template edit status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"Blocked"}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("archived template missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Reactivation uses PATCH status=active and requires the current ETag.
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"status":"active"}`,
		map[string]string{"If-Match": `"4"`, "X-Request-ID": "req-template-reactivate"})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"5"` {
		t.Fatalf("reactivate template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	reactivated := decodeCardTemplate(t, rec)
	if reactivated.Status != CardTemplateStatusActive || reactivated.Version != 5 ||
		reactivated.Name != "Hero Archetype" {
		t.Fatalf("unexpected reactivated template: %+v", reactivated)
	}
	audits = f.repo.AuditEntries()
	lastAudit = audits[len(audits)-1]
	if lastAudit.Action != EventCardTemplateUpdated || lastAudit.CorrelationID != "req-template-reactivate" ||
		len(lastAudit.ChangedFields) != 1 || lastAudit.ChangedFields[0] != "status" {
		t.Fatalf("unexpected template reactivation audit: %+v", lastAudit)
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"5"` {
		t.Fatalf("reactivated template apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	_ = otherWorldTemplate
}

func TestHTTPCardTemplateLifecycleIndependentFromSubtypeAndType(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	hero := cardType.Subtypes[0]
	villain := cardType.Subtypes[1]
	template := createTemplateFromResponse(t, f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-templates",
		"admin", fmt.Sprintf(`{"name":"Hero Template","typeId":%q,"subtypeId":%q,"propertyValues":{"title":"Hero Base"}}`,
			cardType.ID, hero.ID), nil))
	templatePath := "/api/v1/worlds/" + cardWorldID + "/card-templates/" + template.ID
	typePath := "/api/v1/worlds/" + cardWorldID + "/card-types/" + cardType.ID

	// Renaming a subtype does not rename or version the paired template.
	rec := f.request(http.MethodPatch, typePath, "admin", fmt.Sprintf(
		`{"subtypes":[{"id":%q,"name":"Champion"},{"id":%q,"name":"Villain"}]}`, hero.ID, villain.ID,
	), map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("rename subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	if subtypeByID(t, decodeCardType(t, rec), hero.ID).Name != "Champion" {
		t.Fatalf("subtype rename missing: %s", rec.Body.String())
	}
	rec = f.request(http.MethodGet, templatePath, "admin", "", nil)
	got := decodeCardTemplate(t, rec)
	if got.Name != "Hero Template" || got.Version != 1 || got.SubtypeID == nil || *got.SubtypeID != hero.ID {
		t.Fatalf("subtype rename changed template: %+v", got)
	}

	// Archiving a subtype leaves the template active and viewable, but blocks apply.
	rec = f.request(http.MethodPatch, typePath, "admin", fmt.Sprintf(
		`{"subtypes":[{"id":%q,"name":"Villain"}]}`, villain.ID,
	), map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("archive subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	archivedType := decodeCardType(t, rec)
	if subtypeByID(t, archivedType, hero.ID).Status != CardSubtypeStatusArchived ||
		subtypeByID(t, archivedType, villain.ID).Status != CardSubtypeStatusActive {
		t.Fatalf("unexpected subtype states: %+v", archivedType.Subtypes)
	}
	rec = f.request(http.MethodGet, templatePath, "viewer", "", nil)
	if rec.Code != http.StatusOK || decodeCardTemplate(t, rec).Version != 1 {
		t.Fatalf("template hidden or altered by subtype archive: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "invalid_state" {
		t.Fatalf("apply with archived subtype status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Changing the template to no subtype or an active subtype restores apply.
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"subtypeId":null}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` ||
		decodeCardTemplate(t, rec).SubtypeID != nil {
		t.Fatalf("clear template subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || decodeCardTemplateApply(t, rec).SubtypeID != nil {
		t.Fatalf("apply without subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "admin", fmt.Sprintf(`{"subtypeId":%q}`, villain.ID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("set active template subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	applied := decodeCardTemplateApply(t, rec)
	if rec.Code != http.StatusOK || applied.SubtypeID == nil || *applied.SubtypeID != villain.ID {
		t.Fatalf("apply with active subtype status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Archiving the parent type blocks apply without archiving or versioning templates.
	rec = f.request(http.MethodDelete, typePath, "admin", "", map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive parent type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, typePath, "admin", "", nil)
	archivedCardType := decodeCardType(t, rec)
	if archivedCardType.Status != CardTypeStatusArchived ||
		subtypeByID(t, archivedCardType, hero.ID).Status != CardSubtypeStatusArchived ||
		subtypeByID(t, archivedCardType, villain.ID).Status != CardSubtypeStatusActive {
		t.Fatalf("archiving type changed subtype states: %+v", archivedCardType)
	}
	rec = f.request(http.MethodGet, templatePath, "admin", "", nil)
	got = decodeCardTemplate(t, rec)
	if got.Status != CardTemplateStatusActive || got.Version != 3 || got.SubtypeID == nil || *got.SubtypeID != villain.ID {
		t.Fatalf("archiving type changed template: %+v", got)
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "invalid_state" {
		t.Fatalf("apply under archived type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, typePath, "admin", `{"status":"active"}`,
		map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"5"` {
		t.Fatalf("reactivate parent type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply after type reactivation status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Renaming and archiving a template never changes its subtype.
	rec = f.request(http.MethodPatch, templatePath, "admin", `{"name":"Renamed Template"}`,
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("rename template status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, typePath, "admin", "", nil)
	if subtype := subtypeByID(t, decodeCardType(t, rec), villain.ID); subtype.Name != "Villain" ||
		subtype.Status != CardSubtypeStatusActive {
		t.Fatalf("template rename changed subtype: %+v", subtype)
	}
	rec = f.request(http.MethodDelete, templatePath, "admin", "", map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive template for independence status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, typePath, "admin", "", nil)
	if subtype := subtypeByID(t, decodeCardType(t, rec), villain.ID); subtype.Name != "Villain" ||
		subtype.Status != CardSubtypeStatusActive {
		t.Fatalf("template archive changed subtype: %+v", subtype)
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", fmt.Sprintf(
		`{"name":"Independent Card","typeId":%q,"subtypeId":%q,"properties":{"title":"Independent"}}`,
		cardType.ID, villain.ID,
	), nil)
	if rec.Code != http.StatusCreated || decodeCard(t, rec).SubtypeID == nil ||
		*decodeCard(t, rec).SubtypeID != villain.ID {
		t.Fatalf("create card after template archive status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardTemplateApplyRevalidatesAgainstCurrentTypeAndReturnsDraft(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.createType("admin", `{
		"name":"Field Notes",
		"subtypes":[{"name":"Report"}],
		"propertyDefinitions":[{"key":"title","label":"Title","kind":"text","required":true}]
	}`)
	report := cardType.Subtypes[0]
	template := createTemplateFromResponse(t, f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-templates", "admin",
		fmt.Sprintf(`{"name":"Field Report","typeId":%q,"subtypeId":%q,"propertyValues":{"title":"Template Title"},"contentBlocks":[{"id":%q,"type":"text","data":{"text":"Template Notes"}}]}`,
			cardType.ID, report.ID, cardBlockID1), nil))
	templatePath := "/api/v1/worlds/" + cardWorldID + "/card-templates/" + template.ID
	typePath := "/api/v1/worlds/" + cardWorldID + "/card-types/" + cardType.ID

	// A type definition change can make stored template values invalid; apply
	// revalidates and reports template-scoped field errors.
	rec := f.request(http.MethodPatch, typePath, "admin",
		`{"propertyDefinitions":[{"key":"title","label":"Title","kind":"text","required":true},{"key":"summary","label":"Summary","kind":"text","required":true}]}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update type definitions status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "propertyValues.summary") {
		t.Fatalf("apply stale template values status = %d body=%s", rec.Code, rec.Body.String())
	}
	cards, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cards) != 0 {
		t.Fatalf("failed apply created cards: %d err=%v", len(cards), err)
	}

	// Updating the template repairs it; apply returns normalized properties and
	// content blocks without persisting a Card.
	rec = f.request(http.MethodPatch, templatePath, "admin",
		`{"propertyValues":{"title":"Report Title","summary":"Report Summary"}}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("repair template status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("apply repaired template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != template.ID || applied.TemplateVersion != 2 || applied.TypeID != cardType.ID ||
		applied.SubtypeID == nil || *applied.SubtypeID != report.ID ||
		applied.Properties["title"] != "Report Title" || applied.Properties["summary"] != "Report Summary" ||
		len(applied.ContentBlocks) != 1 || applied.ContentBlocks[0].ID != cardBlockID1 ||
		applied.ContentBlocks[0].Data["text"] != "Template Notes" {
		t.Fatalf("unexpected repaired template apply: %+v", applied)
	}
	cards, err = f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cards) != 0 {
		t.Fatalf("apply persisted a card: %d err=%v", len(cards), err)
	}
}

func createTemplateFromResponse(t *testing.T, rec *httptest.ResponseRecorder) CardTemplate {
	t.Helper()
	if rec.Code != http.StatusCreated {
		t.Fatalf("create template status = %d body=%s", rec.Code, rec.Body.String())
	}
	return decodeCardTemplate(t, rec)
}

func TestWorldCreationSeedsStarterCatalogIdempotently(t *testing.T) {
	f := newCardFixture(t)
	hookCalls := 0
	var hookCatalog catalogseed.Catalog
	f.worldRepo.SetCatalogSeedHook(func(worldID string, catalog catalogseed.Catalog, actorID, correlationID string, occurredAt time.Time) error {
		hookCalls++
		hookCatalog = catalog
		return f.repo.SeedStarterCatalog(context.Background(), worldID, actorID, correlationID, occurredAt)
	})
	worldService := worlds.NewService(f.worldRepo)
	principal := accounts.Principal{
		AccountID: cardOwnerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
	}
	world, svcErr := worldService.Create(context.Background(), principal, worlds.CreateRequest{Name: "Starter World"})
	if svcErr != nil {
		t.Fatalf("create world with catalog: %+v", svcErr)
	}
	if hookCalls != 1 || hookCatalog.WorldID != world.ID || len(hookCatalog.Types) != 8 {
		t.Fatalf("catalog seed hook calls=%d world=%q catalogTypes=%d", hookCalls, hookCatalog.WorldID, len(hookCatalog.Types))
	}
	seededCatalog, ok := f.worldRepo.CatalogSeed(world.ID)
	if !ok || seededCatalog.WorldID != world.ID || len(seededCatalog.Types) != 8 {
		t.Fatalf("world repository did not retain catalog: %+v ok=%v", seededCatalog, ok)
	}

	expectedCounts := map[string]int{
		"Character": 12,
		"Ecology":   5,
		"Event":     21,
		"Faction":   20,
		"Item":      18,
		"Location":  25,
		"Lore":      14,
		"Species":   0,
	}
	expectedOrder := []string{"Character", "Ecology", "Event", "Faction", "Item", "Location", "Lore", "Species"}
	typeBase := "/api/v1/worlds/" + world.ID + "/card-types"
	templateBase := "/api/v1/worlds/" + world.ID + "/card-templates"

	rec := f.request(http.MethodGet, typeBase, "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list seeded types status = %d body=%s", rec.Code, rec.Body.String())
	}
	types := decodeCardTypeList(t, rec)
	if len(types) != len(expectedOrder) {
		t.Fatalf("seeded type count = %d types=%+v", len(types), types)
	}
	seenTemplateIDs := make(map[string]string)
	seenSubtypeIDs := make(map[string]string)
	totalTemplates := 0
	for index, cardType := range types {
		wantName := expectedOrder[index]
		if cardType.Name != wantName || cardType.WorldID != world.ID ||
			cardType.Status != CardTypeStatusActive || cardType.Version != 1 ||
			len(cardType.PropertyDefinitions) != 0 ||
			len(cardType.Subtypes) != expectedCounts[wantName] {
			t.Fatalf("unexpected seeded type[%d]: %+v", index, cardType)
		}
		subtypeNames := make(map[string]string, len(cardType.Subtypes))
		for _, subtype := range cardType.Subtypes {
			if subtype.ID == "" || subtype.Name == "" || subtype.Status != CardSubtypeStatusActive {
				t.Fatalf("unexpected seeded subtype under %s: %+v", cardType.Name, subtype)
			}
			if previous, duplicate := seenSubtypeIDs[subtype.ID]; duplicate {
				t.Fatalf("seeded subtype ID %s duplicates %s", subtype.ID, previous)
			}
			seenSubtypeIDs[subtype.ID] = cardType.Name + ":" + subtype.Name
			if _, duplicate := subtypeNames[subtype.Name]; duplicate {
				t.Fatalf("duplicate seeded subtype name %q under %s", subtype.Name, cardType.Name)
			}
			subtypeNames[subtype.Name] = subtype.ID
		}

		rec = f.request(http.MethodGet, templateBase+"?typeId="+cardType.ID, "owner", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list seeded templates for %s status = %d body=%s", cardType.Name, rec.Code, rec.Body.String())
		}
		templates := decodeCardTemplateList(t, rec)
		if len(templates) != expectedCounts[wantName] {
			t.Fatalf("%s seeded template count = %d want=%d", cardType.Name, len(templates), expectedCounts[wantName])
		}
		totalTemplates += len(templates)
		for _, template := range templates {
			if template.ID == "" || template.WorldID != world.ID || template.TypeID != cardType.ID ||
				template.Name == "" || template.Status != CardTemplateStatusActive || template.Version != 1 ||
				template.PropertyValues == nil || len(template.PropertyValues) != 0 ||
				template.ContentBlocks == nil || len(template.ContentBlocks) != 0 ||
				template.CreatedAt.IsZero() || !template.CreatedAt.Equal(template.UpdatedAt) {
				t.Fatalf("unexpected seeded template for %s: %+v", cardType.Name, template)
			}
			if previous, duplicate := seenTemplateIDs[template.ID]; duplicate {
				t.Fatalf("seeded template ID %s duplicates %s", template.ID, previous)
			}
			seenTemplateIDs[template.ID] = cardType.Name + ":" + template.Name
			if template.SubtypeID == nil {
				t.Fatalf("seeded template %s/%s missing subtype link", cardType.Name, template.Name)
			}
			subtypeID, exists := subtypeNames[template.Name]
			if !exists || *template.SubtypeID != subtypeID {
				t.Fatalf("seeded template %s/%s subtype mismatch: %v want %s", cardType.Name, template.Name, template.SubtypeID, subtypeID)
			}
		}
	}
	if totalTemplates != 115 {
		t.Fatalf("total seeded templates = %d", totalTemplates)
	}
	rec = f.request(http.MethodGet, templateBase, "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 115 {
		t.Fatalf("seeded all-template list = %d", len(items))
	}

	// Each seeded type and template has one deterministic audit entry.
	audits := f.repo.AuditEntries()
	if len(audits) != 123 {
		t.Fatalf("seeded audit count = %d", len(audits))
	}
	seenAuditIDs := make(map[string]bool, len(audits))
	for _, audit := range audits {
		if audit.ID == "" || seenAuditIDs[audit.ID] || audit.ActorID != cardOwnerID ||
			audit.WorldID != world.ID || audit.ResourceID == "" ||
			(audit.ResourceType != "card_type" && audit.ResourceType != "card_template") ||
			(audit.Action != EventCardTypeCreated && audit.Action != EventCardTemplateCreated) {
			t.Fatalf("unexpected seeded audit: %+v", audit)
		}
		seenAuditIDs[audit.ID] = true
	}

	// Existing Worlds are not implicitly migrated.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types", "owner", "", nil)
	if items := decodeCardTypeList(t, rec); len(items) != 0 {
		t.Fatalf("existing world types were migrated: %+v", items)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-templates", "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 0 {
		t.Fatalf("existing world templates were migrated: %+v", items)
	}

	// Retrying seeding reuses deterministic identities without duplicate rows or audits.
	character := types[0]
	characterTemplates := decodeCardTemplateList(t, f.request(
		http.MethodGet, templateBase+"?typeId="+character.ID, "owner", "", nil,
	))
	var investigatorTemplate CardTemplate
	for _, item := range characterTemplates {
		if item.Name == "Investigator" {
			investigatorTemplate = item
		}
	}
	if investigatorTemplate.ID == "" {
		t.Fatalf("seeded Investigator template not found: %+v", characterTemplates)
	}
	if err := f.repo.SeedStarterCatalog(context.Background(), world.ID, cardOwnerID, "retry", time.Now().UTC()); err != nil {
		t.Fatalf("retry catalog seed: %v", err)
	}
	if len(f.repo.AuditEntries()) != 123 {
		t.Fatalf("retry catalog seed added audits: %d", len(f.repo.AuditEntries()))
	}
	rec = f.request(http.MethodGet, typeBase, "owner", "", nil)
	if items := decodeCardTypeList(t, rec); len(items) != 8 {
		t.Fatalf("retry catalog seed changed type count: %d", len(items))
	}
	rec = f.request(http.MethodGet, templateBase, "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 115 {
		t.Fatalf("retry catalog seed changed template count: %d", len(items))
	}
	rec = f.request(http.MethodGet, templateBase+"/"+investigatorTemplate.ID, "owner", "", nil)
	if got := decodeCardTemplate(t, rec); got.Version != 1 || got.Name != "Investigator" {
		t.Fatalf("retry catalog seed changed template identity: %+v", got)
	}

	// Local edits to seeded copies are preserved and retries never recreate or overwrite them.
	subtypeJSON := make([]map[string]string, 0, len(character.Subtypes))
	var archivedSubtypeID string
	for index, subtype := range character.Subtypes {
		if index == len(character.Subtypes)-1 {
			archivedSubtypeID = subtype.ID
			continue
		}
		name := subtype.Name
		if index == 0 {
			name = "Lead Investigator"
		}
		subtypeJSON = append(subtypeJSON, map[string]string{"id": subtype.ID, "name": name})
	}
	encodedSubtypes, err := json.Marshal(subtypeJSON)
	if err != nil {
		t.Fatalf("marshal edited subtypes: %v", err)
	}
	rec = f.request(http.MethodPatch, typeBase+"/"+character.ID, "owner",
		fmt.Sprintf(`{"subtypes":%s}`, encodedSubtypes), map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("edit seeded type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templateBase+"/"+investigatorTemplate.ID, "owner",
		`{"name":"Custom Investigator"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("rename seeded template status = %d body=%s", rec.Code, rec.Body.String())
	}
	var cultistTemplate CardTemplate
	for _, item := range characterTemplates {
		if item.Name == "Cultist" {
			cultistTemplate = item
		}
	}
	if cultistTemplate.ID == "" {
		t.Fatalf("seeded Cultist template not found")
	}
	rec = f.request(http.MethodDelete, templateBase+"/"+cultistTemplate.ID, "owner", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive seeded template status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(f.repo.AuditEntries()) != 126 {
		t.Fatalf("seeded edit audit count = %d", len(f.repo.AuditEntries()))
	}
	if err := f.repo.SeedStarterCatalog(context.Background(), world.ID, cardOwnerID, "retry-edit", time.Now().UTC()); err != nil {
		t.Fatalf("retry catalog seed after edits: %v", err)
	}
	if len(f.repo.AuditEntries()) != 126 {
		t.Fatalf("retry after edits added audits: %d", len(f.repo.AuditEntries()))
	}
	if len(f.repo.AuditEntries()) == 0 {
		t.Fatal("missing catalog audits")
	}

	rec = f.request(http.MethodGet, typeBase+"/"+character.ID, "owner", "", nil)
	editedType := decodeCardType(t, rec)
	if editedType.Version != 2 || len(editedType.Subtypes) != 12 ||
		subtypeByID(t, editedType, character.Subtypes[0].ID).Name != "Lead Investigator" ||
		subtypeByID(t, editedType, character.Subtypes[0].ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, editedType, archivedSubtypeID).Status != CardSubtypeStatusArchived {
		t.Fatalf("retry overwrote edited seeded type: %+v", editedType)
	}
	rec = f.request(http.MethodGet, templateBase+"?typeId="+character.ID+"&includeArchived=true", "owner", "", nil)
	editedTemplates := decodeCardTemplateList(t, rec)
	if len(editedTemplates) != 12 {
		t.Fatalf("edited character template count = %d", len(editedTemplates))
	}
	templateByID := make(map[string]CardTemplate, len(editedTemplates))
	for _, item := range editedTemplates {
		templateByID[item.ID] = item
	}
	if got := templateByID[investigatorTemplate.ID]; got.Name != "Custom Investigator" || got.Version != 2 ||
		got.Status != CardTemplateStatusActive {
		t.Fatalf("retry overwrote renamed template: %+v", got)
	}
	if got := templateByID[cultistTemplate.ID]; got.Name != "Cultist" || got.Version != 2 ||
		got.Status != CardTemplateStatusArchived {
		t.Fatalf("retry recreated or altered archived template: %+v", got)
	}
	var archivedSubtypeTemplate CardTemplate
	for _, template := range characterTemplates {
		if template.SubtypeID != nil && *template.SubtypeID == archivedSubtypeID {
			archivedSubtypeTemplate = template
			break
		}
	}
	if archivedSubtypeTemplate.ID == "" {
		t.Fatalf("template paired with last subtype not found")
	}
	if got := templateByID[archivedSubtypeTemplate.ID]; got.Status != CardTemplateStatusActive ||
		got.Version != 1 || got.SubtypeID == nil || *got.SubtypeID != archivedSubtypeID {
		t.Fatalf("subtype archival cascaded into template: %+v", got)
	}
	rec = f.request(http.MethodGet, templateBase+"?includeArchived=true", "owner", "", nil)
	if all := decodeCardTemplateList(t, rec); len(all) != 115 {
		t.Fatalf("retry after edits changed total template count: %d", len(all))
	}
}
