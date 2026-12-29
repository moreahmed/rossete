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

func decodeSystemCardTemplateList(t *testing.T, rec *httptest.ResponseRecorder) []SystemCardTemplate {
	t.Helper()
	var payload struct {
		Items []SystemCardTemplate `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode system card template list: %v body=%s", err, rec.Body.String())
	}
	if payload.Items == nil {
		t.Fatalf("system card template list items must be a JSON array: %s", rec.Body.String())
	}
	return payload.Items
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
		{"invalid type", `{"name":"X","typeId":"not-a-uuid","propertyValues":{}}`, http.StatusUnprocessableEntity, "typeId"},
		{"untyped with subtype", fmt.Sprintf(`{"name":"X","typeId":null,"subtypeId":%q,"propertyValues":{}}`, hero.ID), http.StatusUnprocessableEntity, "subtypeId"},
		{"untyped with property values", `{"name":"X","typeId":null,"propertyValues":{"title":"T"}}`, http.StatusUnprocessableEntity, "propertyValues"},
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
	if template.WorldID != cardWorldID || template.Name != "Investigator" || template.TypeID == nil || *template.TypeID != cardType.ID ||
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
	if items := decodeCardTemplateList(t, rec); len(items) != 1 || items[0].TypeID == nil || *items[0].TypeID != otherType.ID {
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
		updated.TypeID == nil || *updated.TypeID != cardType.ID {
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
		applied.TemplateSource != TemplateSourceWorld ||
		applied.TemplateSourceSystemTemplateID != nil || applied.TemplateSourceSystemTemplateVersion != nil ||
		applied.TypeID == nil || *applied.TypeID != cardType.ID || applied.SubtypeID == nil || *applied.SubtypeID != villain.ID ||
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
		*applied.TypeID, *applied.SubtypeID,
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
	if applied.TemplateID != template.ID || applied.TemplateVersion != 2 ||
		applied.TemplateSource != TemplateSourceWorld || applied.TypeID == nil || *applied.TypeID != cardType.ID ||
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

func TestWorldCreationSeedsStarterTypeCatalogWithoutTemplates(t *testing.T) {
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
	expectedKeyCounts := map[string]int{
		"character": 12,
		"ecology":   5,
		"event":     21,
		"faction":   20,
		"item":      18,
		"location":  25,
		"lore":      14,
		"species":   0,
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
	seenSubtypeIDs := make(map[string]string)
	totalSubtypes := 0
	for index, cardType := range types {
		wantName := expectedOrder[index]
		if cardType.Name != wantName || cardType.WorldID != world.ID ||
			cardType.Status != CardTypeStatusActive || cardType.Version != 1 ||
			cardType.SystemKey == nil || *cardType.SystemKey != catalogseed.TypeKey(wantName) ||
			len(cardType.PropertyDefinitions) != 0 ||
			len(cardType.Subtypes) != expectedCounts[wantName] {
			t.Fatalf("unexpected seeded type[%d]: %+v", index, cardType)
		}
		totalSubtypes += len(cardType.Subtypes)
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
			resolved, resolvedOK := catalogseed.ResolveSubtypeID(world.ID, *cardType.SystemKey, catalogseed.SubtypeKey(subtype.Name))
			if !resolvedOK || resolved != subtype.ID {
				t.Fatalf("seeded subtype %s/%s is not resolvable by stable keys", cardType.Name, subtype.Name)
			}
		}

		rec = f.request(http.MethodGet, templateBase+"?typeId="+cardType.ID, "owner", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list templates for %s status = %d body=%s", cardType.Name, rec.Code, rec.Body.String())
		}
		if templates := decodeCardTemplateList(t, rec); len(templates) != 0 {
			t.Fatalf("%s World custom templates were unexpectedly seeded: %+v", cardType.Name, templates)
		}
	}
	if totalSubtypes != 115 {
		t.Fatalf("total seeded subtypes = %d, want 115", totalSubtypes)
	}
	rec = f.request(http.MethodGet, templateBase, "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 0 {
		t.Fatalf("World custom templates were unexpectedly seeded: %d", len(items))
	}

	// System templates are global platform resources and are available to the
	// new World without any per-World copies.
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates", "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list system templates status = %d body=%s", rec.Code, rec.Body.String())
	}
	systemTemplates := decodeSystemCardTemplateList(t, rec)
	if len(systemTemplates) != 115 {
		t.Fatalf("global system template count = %d, want 115", len(systemTemplates))
	}
	for _, cardType := range types {
		rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey="+*cardType.SystemKey, "owner", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list system templates for %s status = %d body=%s", cardType.Name, rec.Code, rec.Body.String())
		}
		filtered := decodeSystemCardTemplateList(t, rec)
		if len(filtered) != expectedKeyCounts[*cardType.SystemKey] {
			t.Fatalf("system template filter %s = %d, want %d", *cardType.SystemKey, len(filtered), expectedKeyCounts[*cardType.SystemKey])
		}
	}
	for _, query := range []string{"?typeKey=", "?typeKey=%20%20", "?typeKey=" + strings.Repeat("a", 121)} {
		rec = f.request(http.MethodGet, "/api/v1/system/card-templates"+query, "owner", "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("system template list %s status = %d body=%s", query, rec.Code, rec.Body.String())
		}
	}

	// Seeding creates one deterministic audit entry per seeded type and no
	// template audits.
	audits := f.repo.AuditEntries()
	if len(audits) != len(expectedOrder) {
		t.Fatalf("seeded audit count = %d, want %d", len(audits), len(expectedOrder))
	}
	seenAuditIDs := make(map[string]bool, len(audits))
	for _, audit := range audits {
		if audit.ID == "" || seenAuditIDs[audit.ID] || audit.ActorID != cardOwnerID ||
			audit.WorldID != world.ID || audit.ResourceID == "" ||
			audit.ResourceType != "card_type" || audit.Action != EventCardTypeCreated {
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
	if err := f.repo.SeedStarterCatalog(context.Background(), world.ID, cardOwnerID, "retry", time.Now().UTC()); err != nil {
		t.Fatalf("retry catalog seed: %v", err)
	}
	if len(f.repo.AuditEntries()) != len(expectedOrder) {
		t.Fatalf("retry catalog seed added audits: %d", len(f.repo.AuditEntries()))
	}
	rec = f.request(http.MethodGet, typeBase, "owner", "", nil)
	if items := decodeCardTypeList(t, rec); len(items) != 8 {
		t.Fatalf("retry catalog seed changed type count: %d", len(items))
	}
	rec = f.request(http.MethodGet, templateBase, "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 0 {
		t.Fatalf("retry catalog seed created templates: %d", len(items))
	}

	// Local edits to seeded types are preserved and retries never overwrite them.
	character := types[0]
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
	editedType := decodeCardType(t, rec)
	if editedType.SystemKey == nil || *editedType.SystemKey != *character.SystemKey {
		t.Fatalf("editing seeded type changed systemKey: %+v", editedType)
	}
	if err := f.repo.SeedStarterCatalog(context.Background(), world.ID, cardOwnerID, "retry-edit", time.Now().UTC()); err != nil {
		t.Fatalf("retry catalog seed after edits: %v", err)
	}
	if len(f.repo.AuditEntries()) != len(expectedOrder)+1 {
		t.Fatalf("retry after edits added audits: %d", len(f.repo.AuditEntries()))
	}
	rec = f.request(http.MethodGet, typeBase+"/"+character.ID, "owner", "", nil)
	editedType = decodeCardType(t, rec)
	if editedType.Version != 2 || len(editedType.Subtypes) != 12 ||
		subtypeByID(t, editedType, character.Subtypes[0].ID).Name != "Lead Investigator" ||
		subtypeByID(t, editedType, character.Subtypes[0].ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, editedType, archivedSubtypeID).Status != CardSubtypeStatusArchived {
		t.Fatalf("retry overwrote edited seeded type: %+v", editedType)
	}
}

func TestHTTPCardUntypedTemplateCRUDAndApply(t *testing.T) {
	f := newCardFixture(t)
	base := "/api/v1/worlds/" + cardWorldID + "/card-templates"
	cardType := f.fullType()

	rec := f.request(http.MethodPost, base, "admin", fmt.Sprintf(`{
		"name":"  Blank Card Template  ",
		"propertyValues":{},
		"contentBlocks":[{"id":%q,"type":"text","data":{"text":"Starter"}}]
	}`, cardBlockID1), nil)
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create untyped template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	template := decodeCardTemplate(t, rec)
	if template.ID == "" || template.WorldID != cardWorldID || template.Name != "Blank Card Template" ||
		template.TypeID != nil || template.SubtypeID != nil ||
		template.PropertyValues == nil || len(template.PropertyValues) != 0 ||
		len(template.ContentBlocks) != 1 || template.ContentBlocks[0].Data["text"] != "Starter" ||
		template.SourceSystemTemplateID != nil || template.SourceSystemTemplateVersion != nil ||
		template.Status != CardTemplateStatusActive || template.Version != 1 {
		t.Fatalf("unexpected untyped template: %+v", template)
	}
	if rec.Header().Get("Location") != base+"/"+template.ID {
		t.Fatalf("untyped template Location = %q", rec.Header().Get("Location"))
	}

	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list templates with untyped status = %d body=%s", rec.Code, rec.Body.String())
	}
	if items := decodeCardTemplateList(t, rec); len(items) != 1 || items[0].TypeID != nil {
		t.Fatalf("unexpected untyped template list: %+v", items)
	}
	rec = f.request(http.MethodGet, base+"?typeId="+cardType.ID, "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); rec.Code != http.StatusOK || len(items) != 0 {
		t.Fatalf("typed template filter included untyped template: %d %+v", rec.Code, items)
	}
	rec = f.request(http.MethodGet, base+"?typeId=not-a-uuid", "viewer", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid template typeId filter status = %d body=%s", rec.Code, rec.Body.String())
	}

	templatePath := base + "/" + template.ID
	rec = f.request(http.MethodPatch, templatePath, "admin",
		`{"name":"Renamed Blank","contentBlocks":[]}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update untyped template status = %d body=%s", rec.Code, rec.Body.String())
	}
	updated := decodeCardTemplate(t, rec)
	if updated.Name != "Renamed Blank" || updated.TypeID != nil || updated.SubtypeID != nil ||
		updated.PropertyValues == nil || len(updated.PropertyValues) != 0 ||
		len(updated.ContentBlocks) != 0 || updated.SourceSystemTemplateID != nil || updated.Version != 2 {
		t.Fatalf("unexpected updated untyped template: %+v", updated)
	}

	rec = f.request(http.MethodPatch, templatePath, "admin",
		fmt.Sprintf(`{"subtypeId":%q}`, cardType.Subtypes[0].ID), map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "subtypeId") {
		t.Fatalf("untyped template subtype rejection status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "admin",
		`{"propertyValues":{"title":"Nope"}}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "propertyValues") {
		t.Fatalf("untyped template property rejection status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, templatePath, "admin",
		`{"typeId":null}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("immutable template type update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, templatePath, "viewer", "", nil)
	if got := decodeCardTemplate(t, rec); rec.Code != http.StatusOK || got.Version != 2 ||
		got.Name != "Renamed Blank" || got.TypeID != nil || len(got.PropertyValues) != 0 {
		t.Fatalf("invalid untyped template updates changed template: %d %+v", rec.Code, got)
	}

	rec = f.request(http.MethodPost, templatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("apply untyped template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != template.ID || applied.TemplateVersion != 2 ||
		applied.TemplateSource != TemplateSourceWorld ||
		applied.TemplateSourceSystemTemplateID != nil || applied.TemplateSourceSystemTemplateVersion != nil ||
		applied.TypeID != nil || applied.SubtypeID != nil ||
		applied.Properties == nil || len(applied.Properties) != 0 ||
		applied.ContentBlocks == nil || len(applied.ContentBlocks) != 0 {
		t.Fatalf("unexpected untyped template apply: %+v", applied)
	}
	cards, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cards) != 0 {
		t.Fatalf("untyped template apply created cards: %d err=%v", len(cards), err)
	}

	// Active untyped template names are unique within the World untyped scope.
	rec = f.request(http.MethodPost, base, "admin", `{"name":"Renamed Blank"}`, nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "card_template_conflict" {
		t.Fatalf("duplicate untyped template name status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardSystemTemplateCatalogApplyAndDuplication(t *testing.T) {
	f := newCardFixture(t)
	if err := f.repo.SeedStarterCatalog(context.Background(), cardWorldID, cardOwnerID, "seed", time.Now().UTC()); err != nil {
		t.Fatalf("seed starter catalog: %v", err)
	}

	typeBase := "/api/v1/worlds/" + cardWorldID + "/card-types"
	rec := f.request(http.MethodGet, typeBase, "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list seeded types status = %d body=%s", rec.Code, rec.Body.String())
	}
	var character CardType
	for _, candidate := range decodeCardTypeList(t, rec) {
		if candidate.SystemKey != nil && *candidate.SystemKey == "character" {
			character = candidate
			break
		}
	}
	if character.ID == "" {
		t.Fatalf("seeded Character type missing")
	}
	investigatorSubtypeID, ok := catalogseed.ResolveSubtypeID(cardWorldID, "character", "investigator")
	if !ok {
		t.Fatalf("Investigator subtype not resolvable")
	}

	rec = f.request(http.MethodGet, "/api/v1/system/card-templates", "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated system template list status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates", "deactivated", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("inactive system template list status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates", "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("system template list status = %d body=%s", rec.Code, rec.Body.String())
	}
	allSystemTemplates := decodeSystemCardTemplateList(t, rec)
	if len(allSystemTemplates) != 115 {
		t.Fatalf("system template count = %d, want 115", len(allSystemTemplates))
	}
	var investigatorSystemTemplate SystemCardTemplate
	for _, candidate := range allSystemTemplates {
		if candidate.TypeKey == nil || candidate.SubtypeKey == nil ||
			candidate.PropertyValues == nil || candidate.ContentBlocks == nil {
			t.Fatalf("incomplete system template representation: %+v", candidate)
		}
		if *candidate.TypeKey == "character" && *candidate.SubtypeKey == "investigator" {
			investigatorSystemTemplate = candidate
		}
	}
	if investigatorSystemTemplate.ID == "" || investigatorSystemTemplate.Name != "Investigator" ||
		investigatorSystemTemplate.Version != 1 || len(investigatorSystemTemplate.PropertyValues) != 0 ||
		len(investigatorSystemTemplate.ContentBlocks) != 0 {
		t.Fatalf("unexpected Investigator system template: %+v", investigatorSystemTemplate)
	}

	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey=character", "viewer", "", nil)
	filtered := decodeSystemCardTemplateList(t, rec)
	if rec.Code != http.StatusOK || len(filtered) != 12 {
		t.Fatalf("character system templates = %d status=%d body=%s", len(filtered), rec.Code, rec.Body.String())
	}
	for _, item := range filtered {
		if item.TypeKey == nil || *item.TypeKey != "character" {
			t.Fatalf("system template filter returned wrong typeKey: %+v", item)
		}
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey=missing-key", "viewer", "", nil)
	if items := decodeSystemCardTemplateList(t, rec); rec.Code != http.StatusOK || len(items) != 0 {
		t.Fatalf("unknown typeKey system templates = %d status=%d", len(items), rec.Code)
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey=", "viewer", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty typeKey system templates status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey="+strings.Repeat("a", 121), "viewer", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("long typeKey system templates status = %d body=%s", rec.Code, rec.Body.String())
	}

	systemApplyBase := "/api/v1/system/card-templates/" + investigatorSystemTemplate.ID + "/apply"
	rec = f.request(http.MethodPost, systemApplyBase, "editor", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("system apply missing worldId status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, systemApplyBase+"?worldId=not-a-uuid", "editor", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("system apply invalid worldId status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, systemApplyBase+"?worldId="+cardMissingWorldID, "editor", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("system apply missing world status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, systemApplyBase+"?worldId="+cardWorldID, "viewer", "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("system apply viewer status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, systemApplyBase+"?worldId="+cardWorldID, "outsider", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("system apply outsider status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/not-a-uuid/apply?worldId="+cardWorldID, "editor", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("system apply malformed templateId status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+cardMissingCardID+"/apply?worldId="+cardWorldID, "editor", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("system apply missing template status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, systemApplyBase+"?worldId="+cardOtherWorldID, "owner", "", nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "system_template_unresolved" {
		t.Fatalf("system apply unresolved type status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = f.request(http.MethodPost, systemApplyBase+"?worldId="+cardWorldID, "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("system apply status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != investigatorSystemTemplate.ID || applied.TemplateVersion != 1 ||
		applied.TemplateSource != TemplateSourceSystem ||
		applied.TemplateSourceSystemTemplateID == nil || *applied.TemplateSourceSystemTemplateID != investigatorSystemTemplate.ID ||
		applied.TemplateSourceSystemTemplateVersion == nil || *applied.TemplateSourceSystemTemplateVersion != 1 ||
		applied.TypeID == nil || *applied.TypeID != character.ID ||
		applied.SubtypeID == nil || *applied.SubtypeID != investigatorSubtypeID ||
		applied.Properties == nil || len(applied.Properties) != 0 ||
		applied.ContentBlocks == nil || len(applied.ContentBlocks) != 0 {
		t.Fatalf("unexpected system template apply result: %+v", applied)
	}

	base := "/api/v1/worlds/" + cardWorldID + "/card-templates"
	cards, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: cardWorldID})
	if err != nil || len(cards) != 0 {
		t.Fatalf("system template apply created cards: %d err=%v", len(cards), err)
	}
	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	if items := decodeCardTemplateList(t, rec); rec.Code != http.StatusOK || len(items) != 0 {
		t.Fatalf("system template apply created custom templates: %d %+v", rec.Code, items)
	}

	duplicateRequests := []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"typeId supplied", fmt.Sprintf(`{"name":"Dup","sourceSystemTemplateId":%q,"typeId":%q}`, investigatorSystemTemplate.ID, character.ID), http.StatusUnprocessableEntity, "typeId"},
		{"null typeId supplied", fmt.Sprintf(`{"name":"Dup","sourceSystemTemplateId":%q,"typeId":null}`, investigatorSystemTemplate.ID), http.StatusUnprocessableEntity, "typeId"},
		{"subtypeId supplied", fmt.Sprintf(`{"name":"Dup","sourceSystemTemplateId":%q,"subtypeId":%q}`, investigatorSystemTemplate.ID, investigatorSubtypeID), http.StatusUnprocessableEntity, "subtypeId"},
		{"invalid source", `{"name":"Dup","sourceSystemTemplateId":"not-a-uuid"}`, http.StatusUnprocessableEntity, "sourceSystemTemplateId"},
		{"missing source", fmt.Sprintf(`{"name":"Dup","sourceSystemTemplateId":%q}`, cardMissingCardID), http.StatusNotFound, ""},
		{"invalid name", fmt.Sprintf(`{"name":"  ","sourceSystemTemplateId":%q}`, investigatorSystemTemplate.ID), http.StatusUnprocessableEntity, "name"},
	}
	for _, tc := range duplicateRequests {
		rec = f.request(http.MethodPost, base, "admin", tc.body, nil)
		if rec.Code != tc.status {
			t.Fatalf("duplicate system template %s status = %d body=%s", tc.name, rec.Code, rec.Body.String())
		}
		if tc.field != "" && !hasCardFieldError(decodeCardError(t, rec), tc.field) {
			t.Fatalf("duplicate system template %s missing field %q: %s", tc.name, tc.field, rec.Body.String())
		}
	}

	rec = f.request(http.MethodPost, base, "admin",
		fmt.Sprintf(`{"name":"My Investigator","sourceSystemTemplateId":%q}`, investigatorSystemTemplate.ID), nil)
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("duplicate system template status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	duplicate := decodeCardTemplate(t, rec)
	if duplicate.ID == "" || duplicate.ID == investigatorSystemTemplate.ID || duplicate.WorldID != cardWorldID ||
		duplicate.Name != "My Investigator" ||
		duplicate.TypeID == nil || *duplicate.TypeID != character.ID ||
		duplicate.SubtypeID == nil || *duplicate.SubtypeID != investigatorSubtypeID ||
		duplicate.SourceSystemTemplateID == nil || *duplicate.SourceSystemTemplateID != investigatorSystemTemplate.ID ||
		duplicate.SourceSystemTemplateVersion == nil || *duplicate.SourceSystemTemplateVersion != 1 ||
		duplicate.PropertyValues == nil || len(duplicate.PropertyValues) != 0 ||
		duplicate.ContentBlocks == nil || len(duplicate.ContentBlocks) != 0 || duplicate.Version != 1 {
		t.Fatalf("unexpected duplicated template: %+v", duplicate)
	}
	audits := f.repo.AuditEntries()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != EventCardTemplateCreated || lastAudit.ResourceID != duplicate.ID ||
		lastAudit.ActorID != cardAdminID || lastAudit.WorldID != cardWorldID {
		t.Fatalf("unexpected duplicate audit: %+v", lastAudit)
	}
	changed := map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		changed[field] = true
	}
	for _, field := range []string{"name", "typeId", "sourceSystemTemplateId", "sourceSystemTemplateVersion"} {
		if !changed[field] {
			t.Fatalf("duplicate audit missing %q: %+v", field, lastAudit.ChangedFields)
		}
	}

	duplicatePath := base + "/" + duplicate.ID
	rec = f.request(http.MethodPost, duplicatePath+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply duplicated template status = %d body=%s", rec.Code, rec.Body.String())
	}
	duplicateApplied := decodeCardTemplateApply(t, rec)
	if duplicateApplied.TemplateID != duplicate.ID || duplicateApplied.TemplateVersion != 1 ||
		duplicateApplied.TemplateSource != TemplateSourceWorld ||
		duplicateApplied.TemplateSourceSystemTemplateID == nil ||
		*duplicateApplied.TemplateSourceSystemTemplateID != investigatorSystemTemplate.ID ||
		duplicateApplied.TemplateSourceSystemTemplateVersion == nil ||
		*duplicateApplied.TemplateSourceSystemTemplateVersion != 1 ||
		duplicateApplied.TypeID == nil || *duplicateApplied.TypeID != character.ID ||
		duplicateApplied.SubtypeID == nil || *duplicateApplied.SubtypeID != investigatorSubtypeID {
		t.Fatalf("unexpected duplicated template apply result: %+v", duplicateApplied)
	}

	rec = f.request(http.MethodPatch, duplicatePath, "admin", fmt.Sprintf(
		`{"name":"My Investigator Edited","contentBlocks":[{"id":%q,"type":"text","data":{"text":"Custom"}}]}`,
		cardBlockID1,
	), map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update duplicated template status = %d body=%s", rec.Code, rec.Body.String())
	}
	edited := decodeCardTemplate(t, rec)
	if edited.Name != "My Investigator Edited" || edited.SourceSystemTemplateID == nil ||
		*edited.SourceSystemTemplateID != investigatorSystemTemplate.ID ||
		edited.SourceSystemTemplateVersion == nil || *edited.SourceSystemTemplateVersion != 1 ||
		len(edited.ContentBlocks) != 1 || edited.Version != 2 {
		t.Fatalf("unexpected edited duplicate: %+v", edited)
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey=character", "viewer", "", nil)
	for _, item := range decodeSystemCardTemplateList(t, rec) {
		if item.ID == investigatorSystemTemplate.ID &&
			(item.Name != "Investigator" || item.Version != 1 || len(item.ContentBlocks) != 0) {
			t.Fatalf("editing duplicate mutated system template: %+v", item)
		}
	}
	rec = f.request(http.MethodPatch, duplicatePath, "admin", `{"typeId":null}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("immutable duplicate typeId update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, duplicatePath, "admin",
		fmt.Sprintf(`{"sourceSystemTemplateId":%q}`, investigatorSystemTemplate.ID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("immutable duplicate provenance update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, base, "admin",
		fmt.Sprintf(`{"name":"My Investigator Edited","sourceSystemTemplateId":%q}`, investigatorSystemTemplate.ID), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate active name collision status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardOtherWorldID+"/card-templates", "owner",
		fmt.Sprintf(`{"name":"Other World Duplicate","sourceSystemTemplateId":%q}`, investigatorSystemTemplate.ID), nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "system_template_unresolved" {
		t.Fatalf("unresolved duplicate in other world status = %d body=%s", rec.Code, rec.Body.String())
	}

	// System template values must validate against current target type definitions.
	rec = f.request(http.MethodPatch, typeBase+"/"+character.ID, "admin",
		`{"propertyDefinitions":[{"key":"title","label":"Title","kind":"text","required":true}]}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update Character definitions status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, base, "admin",
		fmt.Sprintf(`{"name":"Missing Values","sourceSystemTemplateId":%q}`, investigatorSystemTemplate.ID), nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "propertyValues.title") {
		t.Fatalf("duplicate missing required property status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, base, "admin", fmt.Sprintf(
		`{"name":"Supplied Values","sourceSystemTemplateId":%q,"propertyValues":{"title":"Seeded"}}`,
		investigatorSystemTemplate.ID,
	), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("duplicate supplied property status = %d body=%s", rec.Code, rec.Body.String())
	}
	if supplied := decodeCardTemplate(t, rec); supplied.PropertyValues["title"] != "Seeded" {
		t.Fatalf("duplicate ignored supplied property values: %+v", supplied)
	}
	rec = f.request(http.MethodPost, systemApplyBase+"?worldId="+cardWorldID, "editor", "", nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "propertyValues.title") {
		t.Fatalf("system apply missing required property status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func createSeededTemplateWorld(t *testing.T, f *cardFixture, name string) string {
	t.Helper()
	f.worldRepo.SetCatalogSeedHook(func(worldID string, catalog catalogseed.Catalog, actorID, correlationID string, occurredAt time.Time) error {
		return f.repo.SeedStarterCatalog(context.Background(), worldID, actorID, correlationID, occurredAt)
	})
	worldService := worlds.NewService(f.worldRepo)
	principal := accounts.Principal{
		AccountID: cardOwnerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
	}
	world, svcErr := worldService.Create(context.Background(), principal, worlds.CreateRequest{Name: name})
	if svcErr != nil {
		t.Fatalf("create seeded world: %+v", svcErr)
	}
	return world.ID
}

func findSystemTemplate(t *testing.T, items []SystemCardTemplate, typeKey, subtypeKey string) SystemCardTemplate {
	t.Helper()
	for _, item := range items {
		if item.TypeKey != nil && *item.TypeKey == typeKey &&
			item.SubtypeKey != nil && *item.SubtypeKey == subtypeKey {
			return item
		}
	}
	t.Fatalf("system template %s/%s not found", typeKey, subtypeKey)
	return SystemCardTemplate{}
}

func worldTypeBySystemKey(t *testing.T, items []CardType, systemKey string) CardType {
	t.Helper()
	for _, item := range items {
		if item.SystemKey != nil && *item.SystemKey == systemKey {
			return item
		}
	}
	t.Fatalf("world Card type with system key %q not found: %+v", systemKey, items)
	return CardType{}
}

func TestHTTPCardTemplateSystemCatalogAndApply(t *testing.T) {
	f := newCardFixture(t)
	worldID := createSeededTemplateWorld(t, f, "System Catalog World")
	f.worldRepo.SeedMembership(worlds.Membership{
		WorldID: worldID, AccountID: cardViewerID, RoleID: worlds.RoleViewer, Status: worlds.MembershipActive,
	})

	rec := f.request(http.MethodGet, "/api/v1/system/card-templates", "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated system list status = %d body=%s", rec.Code, rec.Body.String())
	}
	// System templates are global: even a caller without World membership can list them.
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates", "outsider", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("global system list status = %d body=%s", rec.Code, rec.Body.String())
	}
	systemTemplates := decodeSystemCardTemplateList(t, rec)
	if len(systemTemplates) != 115 {
		t.Fatalf("system template count = %d", len(systemTemplates))
	}
	for _, item := range systemTemplates {
		if item.ID == "" || item.Name == "" || item.TypeKey == nil || item.SubtypeKey == nil ||
			item.Version < 1 || item.PropertyValues == nil || len(item.PropertyValues) != 0 ||
			item.ContentBlocks == nil || len(item.ContentBlocks) != 0 {
			t.Fatalf("invalid system template: %+v", item)
		}
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey=character", "viewer", "", nil)
	characterSystemTemplates := decodeSystemCardTemplateList(t, rec)
	if rec.Code != http.StatusOK || len(characterSystemTemplates) != 12 {
		t.Fatalf("character system templates status=%d items=%d", rec.Code, len(characterSystemTemplates))
	}
	for _, item := range characterSystemTemplates {
		if item.TypeKey == nil || *item.TypeKey != "character" {
			t.Fatalf("typeKey filter leaked template: %+v", item)
		}
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates?typeKey=species", "viewer", "", nil)
	if rec.Code != http.StatusOK || len(decodeSystemCardTemplateList(t, rec)) != 0 {
		t.Fatalf("species system templates status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, query := range []string{"?typeKey=", "?typeKey=" + strings.Repeat("a", 121)} {
		rec = f.request(http.MethodGet, "/api/v1/system/card-templates"+query, "viewer", "", nil)
		if rec.Code != http.StatusBadRequest || !hasCardFieldError(decodeCardError(t, rec), "typeKey") {
			t.Fatalf("invalid typeKey query %q status=%d body=%s", query, rec.Code, rec.Body.String())
		}
	}
	// System templates are immutable and expose no update/archive routes.
	investigatorTemplate := findSystemTemplate(t, systemTemplates, "character", "investigator")
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		rec = f.request(method, "/api/v1/system/card-templates/"+investigatorTemplate.ID, "owner", `{}`, nil)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s system template status = %d body=%s", method, rec.Code, rec.Body.String())
		}
	}

	rec = f.request(http.MethodGet, "/api/v1/worlds/"+worldID+"/card-types", "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list seeded world types status = %d body=%s", rec.Code, rec.Body.String())
	}
	worldTypes := decodeCardTypeList(t, rec)
	characterType := worldTypeBySystemKey(t, worldTypes, "character")
	var investigatorSubtype CardSubtype
	for _, subtype := range characterType.Subtypes {
		if subtype.Name == "Investigator" {
			investigatorSubtype = subtype
			break
		}
	}
	if investigatorSubtype.ID == "" {
		t.Fatalf("seeded Investigator subtype not found: %+v", characterType)
	}

	applyPath := "/api/v1/system/card-templates/" + investigatorTemplate.ID + "/apply?worldId=" + worldID
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+investigatorTemplate.ID+"/apply?worldId="+worldID, "", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated system apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+investigatorTemplate.ID+"/apply", "owner", "", nil)
	if rec.Code != http.StatusBadRequest || decodeCardError(t, rec).Code != "invalid_world_id" {
		t.Fatalf("system apply missing worldId status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, applyPath, "outsider", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("outsider system apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, applyPath, "viewer", "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer system apply status = %d body=%s", rec.Code, rec.Body.String())
	}

	cardsBefore, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: worldID})
	if err != nil {
		t.Fatalf("list cards before system apply: %v", err)
	}
	rec = f.request(http.MethodPost, applyPath, "owner", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("system apply status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != investigatorTemplate.ID || applied.TemplateVersion != investigatorTemplate.Version ||
		applied.TemplateSource != TemplateSourceSystem ||
		applied.TemplateSourceSystemTemplateID == nil || *applied.TemplateSourceSystemTemplateID != investigatorTemplate.ID ||
		applied.TemplateSourceSystemTemplateVersion == nil || *applied.TemplateSourceSystemTemplateVersion != investigatorTemplate.Version ||
		applied.TypeID == nil || *applied.TypeID != characterType.ID ||
		applied.SubtypeID == nil || *applied.SubtypeID != investigatorSubtype.ID ||
		applied.Properties == nil || len(applied.Properties) != 0 ||
		applied.ContentBlocks == nil || len(applied.ContentBlocks) != 0 {
		t.Fatalf("unexpected system apply result: %+v", applied)
	}
	cardsAfter, err := f.repo.ListCards(context.Background(), CardListFilter{WorldID: worldID})
	if err != nil || len(cardsAfter) != len(cardsBefore) {
		t.Fatalf("system apply persisted cards: before=%d after=%d err=%v", len(cardsBefore), len(cardsAfter), err)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+worldID+"/card-templates", "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 0 {
		t.Fatalf("system apply persisted custom templates: %+v", items)
	}

	// Missing system template, missing type key, and archived subtype all fail without fallback or side effects.
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+cardMissingCardID+"/apply?worldId="+worldID, "owner", "", nil)
	if rec.Code != http.StatusNotFound || decodeCardError(t, rec).Code != "system_template_not_found" {
		t.Fatalf("missing system template apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+investigatorTemplate.ID+"/apply?worldId=not-a-uuid", "owner", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid worldId system apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+investigatorTemplate.ID+"/apply?worldId="+cardWorldID, "owner", "", nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "system_template_unresolved" {
		t.Fatalf("unresolved type system apply status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+worldID+"/card-types/"+characterType.ID, "owner",
		`{"subtypes":[]}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("archive seeded subtypes status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, applyPath, "owner", "", nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "system_template_unresolved" {
		t.Fatalf("unresolved subtype system apply status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardTemplateSystemDuplicateAndProvenance(t *testing.T) {
	f := newCardFixture(t)
	worldID := createSeededTemplateWorld(t, f, "Duplicate World")
	rec := f.request(http.MethodGet, "/api/v1/system/card-templates", "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list system templates status = %d body=%s", rec.Code, rec.Body.String())
	}
	systemTemplates := decodeSystemCardTemplateList(t, rec)
	systemTemplate := findSystemTemplate(t, systemTemplates, "character", "investigator")
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+worldID+"/card-types", "owner", "", nil)
	worldTypes := decodeCardTypeList(t, rec)
	characterType := worldTypeBySystemKey(t, worldTypes, "character")
	var investigatorID string
	for _, subtype := range characterType.Subtypes {
		if subtype.Name == "Investigator" {
			investigatorID = subtype.ID
			break
		}
	}
	if investigatorID == "" {
		t.Fatalf("seeded Investigator subtype missing: %+v", characterType)
	}

	base := "/api/v1/worlds/" + worldID + "/card-templates"
	rec = f.request(http.MethodPost, base, "owner", fmt.Sprintf(
		`{"name":"Local Investigator","sourceSystemTemplateId":%q}`, systemTemplate.ID,
	), map[string]string{"X-Request-ID": "req-duplicate-system"})
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("duplicate system template status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	duplicated := decodeCardTemplate(t, rec)
	if rec.Header().Get("Location") != base+"/"+duplicated.ID ||
		duplicated.ID == systemTemplate.ID || duplicated.WorldID != worldID ||
		duplicated.SourceSystemTemplateID == nil || *duplicated.SourceSystemTemplateID != systemTemplate.ID ||
		duplicated.SourceSystemTemplateVersion == nil || *duplicated.SourceSystemTemplateVersion != systemTemplate.Version ||
		duplicated.TypeID == nil || *duplicated.TypeID != characterType.ID ||
		duplicated.SubtypeID == nil || *duplicated.SubtypeID != investigatorID ||
		duplicated.PropertyValues == nil || len(duplicated.PropertyValues) != 0 ||
		duplicated.ContentBlocks == nil || len(duplicated.ContentBlocks) != 0 ||
		duplicated.Status != CardTemplateStatusActive || duplicated.Version != 1 {
		t.Fatalf("unexpected duplicated template: %+v", duplicated)
	}
	audits := f.repo.AuditEntries()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != EventCardTemplateCreated || lastAudit.ResourceID != duplicated.ID ||
		lastAudit.WorldID != worldID || lastAudit.CorrelationID != "req-duplicate-system" {
		t.Fatalf("unexpected duplicate audit: %+v", lastAudit)
	}
	changed := map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		changed[field] = true
	}
	if !changed["sourceSystemTemplateId"] || !changed["sourceSystemTemplateVersion"] || !changed["typeId"] || !changed["subtypeId"] {
		t.Fatalf("duplicate audit missing provenance fields: %+v", lastAudit.ChangedFields)
	}

	// The duplicate is an independent World template; edits do not mutate the system catalog.
	rec = f.request(http.MethodPatch, base+"/"+duplicated.ID, "owner",
		`{"name":"Edited Investigator","subtypeId":null}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("edit duplicated template status = %d body=%s", rec.Code, rec.Body.String())
	}
	edited := decodeCardTemplate(t, rec)
	if edited.Name != "Edited Investigator" || edited.SubtypeID != nil ||
		edited.SourceSystemTemplateID == nil || *edited.SourceSystemTemplateID != systemTemplate.ID ||
		edited.SourceSystemTemplateVersion == nil || *edited.SourceSystemTemplateVersion != systemTemplate.Version {
		t.Fatalf("edited duplicate lost identity/provenance: %+v", edited)
	}
	rec = f.request(http.MethodPost, base+"/"+duplicated.ID+"/apply", "owner", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("apply duplicated template status = %d body=%s", rec.Code, rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != duplicated.ID || applied.TemplateVersion != 2 ||
		applied.TemplateSource != TemplateSourceWorld ||
		applied.TemplateSourceSystemTemplateID == nil || *applied.TemplateSourceSystemTemplateID != systemTemplate.ID ||
		applied.TemplateSourceSystemTemplateVersion == nil || *applied.TemplateSourceSystemTemplateVersion != systemTemplate.Version ||
		applied.TypeID == nil || *applied.TypeID != characterType.ID || applied.SubtypeID != nil {
		t.Fatalf("unexpected duplicate apply result: %+v", applied)
	}
	rec = f.request(http.MethodPost, "/api/v1/system/card-templates/"+systemTemplate.ID+"/apply?worldId="+worldID, "owner", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("system apply after duplicate edit status = %d body=%s", rec.Code, rec.Body.String())
	}
	systemApplied := decodeCardTemplateApply(t, rec)
	if systemApplied.TemplateSource != TemplateSourceSystem || systemApplied.TemplateID != systemTemplate.ID ||
		systemApplied.SubtypeID == nil || *systemApplied.SubtypeID != investigatorID || systemApplied.TemplateVersion != 1 {
		t.Fatalf("duplicate edit mutated system apply: %+v", systemApplied)
	}
	rec = f.request(http.MethodGet, "/api/v1/system/card-templates", "owner", "", nil)
	if items := decodeSystemCardTemplateList(t, rec); len(items) != 115 {
		t.Fatalf("system catalog changed after duplicate edit: %d", len(items))
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardOtherWorldID+"/card-templates", "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 0 {
		t.Fatalf("duplicate leaked into another World: %+v", items)
	}

	// Duplicate validation and unresolved World keys never partially create a template.
	for _, tc := range []struct {
		name   string
		world  string
		body   string
		status int
		code   string
		field  string
	}{
		{"explicit null typeId omitted requirement", worldID, fmt.Sprintf(`{"name":"Bad Type","sourceSystemTemplateId":%q,"typeId":null}`, systemTemplate.ID), http.StatusUnprocessableEntity, "", "typeId"},
		{"supplied subtypeId omitted requirement", worldID, fmt.Sprintf(`{"name":"Bad Subtype","sourceSystemTemplateId":%q,"subtypeId":%q}`, systemTemplate.ID, investigatorID), http.StatusUnprocessableEntity, "", "subtypeId"},
		{"invalid source id", worldID, `{"name":"Bad Source","sourceSystemTemplateId":"not-a-uuid"}`, http.StatusUnprocessableEntity, "", "sourceSystemTemplateId"},
		{"unknown source id", worldID, fmt.Sprintf(`{"name":"Missing Source","sourceSystemTemplateId":%q}`, cardMissingCardID), http.StatusNotFound, "system_template_not_found", ""},
		{"unresolved type key", cardWorldID, fmt.Sprintf(`{"name":"Unresolved","sourceSystemTemplateId":%q}`, systemTemplate.ID), http.StatusConflict, "system_template_unresolved", ""},
		{"non-empty property values", worldID, fmt.Sprintf(`{"name":"Bad Props","sourceSystemTemplateId":%q,"propertyValues":{"title":"Nope"}}`, systemTemplate.ID), http.StatusUnprocessableEntity, "", "propertyValues.title"},
		{"duplicate custom name", worldID, fmt.Sprintf(`{"name":"Edited Investigator","sourceSystemTemplateId":%q}`, systemTemplate.ID), http.StatusConflict, "card_template_conflict", "name"},
		{"invalid content block", worldID, fmt.Sprintf(`{"name":"Bad Block","sourceSystemTemplateId":%q,"contentBlocks":[{"id":%q,"type":"text","data":{}}]}`, systemTemplate.ID, cardBlockID1), http.StatusUnprocessableEntity, "", "contentBlocks[0].data.text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPost, "/api/v1/worlds/"+tc.world+"/card-templates", "owner", tc.body, nil)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			payload := decodeCardError(t, rec)
			if tc.code != "" && payload.Code != tc.code {
				t.Fatalf("error code = %q, want %q body=%s", payload.Code, tc.code, rec.Body.String())
			}
			if tc.field != "" && !hasCardFieldError(payload, tc.field) {
				t.Fatalf("missing field error %q: %+v", tc.field, payload.FieldErrors)
			}
		})
	}
	rec = f.request(http.MethodGet, base, "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 1 || items[0].ID != duplicated.ID {
		t.Fatalf("failed duplicates persisted templates: %+v", items)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-templates", "owner", "", nil)
	if items := decodeCardTemplateList(t, rec); len(items) != 0 {
		t.Fatalf("failed duplicate persisted in unresolved World: %+v", items)
	}
}

func TestHTTPCardTemplateUntypedCRUDApplyAndDuplicateScope(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	hero := cardType.Subtypes[0]
	base := "/api/v1/worlds/" + cardWorldID + "/card-templates"

	rec := f.request(http.MethodPost, base, "admin", `{"name":"Blank Note"}`, nil)
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create untyped template status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	blank := decodeCardTemplate(t, rec)
	if blank.TypeID != nil || blank.SubtypeID != nil ||
		blank.PropertyValues == nil || len(blank.PropertyValues) != 0 ||
		blank.ContentBlocks == nil || len(blank.ContentBlocks) != 0 ||
		blank.SourceSystemTemplateID != nil || blank.SourceSystemTemplateVersion != nil ||
		blank.Status != CardTemplateStatusActive || blank.Version != 1 {
		t.Fatalf("unexpected untyped template: %+v", blank)
	}

	rec = f.request(http.MethodPost, base, "admin", `{"name":"Explicit Null","typeId":null,"subtypeId":null,"propertyValues":{}}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create explicit-null untyped template status = %d body=%s", rec.Code, rec.Body.String())
	}
	explicitNull := decodeCardTemplate(t, rec)
	if explicitNull.TypeID != nil || explicitNull.SubtypeID != nil || explicitNull.Version != 1 {
		t.Fatalf("unexpected explicit null template: %+v", explicitNull)
	}
	rec = f.request(http.MethodPost, base, "admin", fmt.Sprintf(
		`{"name":"Blank Note","typeId":%q,"propertyValues":{"title":"Typed"}}`, cardType.ID,
	), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("same template name in typed scope status = %d body=%s", rec.Code, rec.Body.String())
	}
	typedTemplate := decodeCardTemplate(t, rec)
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardOtherWorldID+"/card-templates", "owner", `{"name":"Blank Note"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("same untyped template name in other World status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, base, "admin", `{"name":"blank note"}`, nil)
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "card_template_conflict" ||
		!hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("duplicate untyped template status = %d body=%s", rec.Code, rec.Body.String())
	}

	for _, tc := range []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"subtype without type", fmt.Sprintf(`{"name":"Bad Sub","subtypeId":%q}`, hero.ID), http.StatusUnprocessableEntity, "subtypeId"},
		{"null type with subtype", fmt.Sprintf(`{"name":"Bad Null Sub","typeId":null,"subtypeId":%q}`, hero.ID), http.StatusUnprocessableEntity, "subtypeId"},
		{"properties without type", `{"name":"Bad Props","propertyValues":{"title":"T"}}`, http.StatusUnprocessableEntity, "propertyValues"},
		{"null type with properties", `{"name":"Bad Null Props","typeId":null,"propertyValues":{"title":"T"}}`, http.StatusUnprocessableEntity, "propertyValues"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPost, base, "admin", tc.body, nil)
			if rec.Code != tc.status || !hasCardFieldError(decodeCardError(t, rec), tc.field) {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
		})
	}

	// Type filtering excludes untyped templates; unfiltered listing includes them.
	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	allTemplates := decodeCardTemplateList(t, rec)
	if rec.Code != http.StatusOK || len(allTemplates) != 3 {
		t.Fatalf("unfiltered template list status=%d items=%+v", rec.Code, allTemplates)
	}
	rec = f.request(http.MethodGet, base+"?typeId="+cardType.ID, "viewer", "", nil)
	filtered := decodeCardTemplateList(t, rec)
	if rec.Code != http.StatusOK || len(filtered) != 1 || filtered[0].ID != typedTemplate.ID {
		t.Fatalf("typed template filter leaked untyped templates: %+v", filtered)
	}

	// Applying an untyped template returns an untyped draft with no provenance.
	rec = f.request(http.MethodPost, base+"/"+blank.ID+"/apply", "editor", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("apply untyped template status = %d body=%s", rec.Code, rec.Body.String())
	}
	applied := decodeCardTemplateApply(t, rec)
	if applied.TemplateID != blank.ID || applied.TemplateVersion != 1 ||
		applied.TemplateSource != TemplateSourceWorld ||
		applied.TemplateSourceSystemTemplateID != nil || applied.TemplateSourceSystemTemplateVersion != nil ||
		applied.TypeID != nil || applied.SubtypeID != nil ||
		applied.Properties == nil || len(applied.Properties) != 0 ||
		applied.ContentBlocks == nil || len(applied.ContentBlocks) != 0 {
		t.Fatalf("unexpected untyped apply result: %+v", applied)
	}

	// Untyped template patches reject subtype/property data and preserve drafts on failure.
	for _, tc := range []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"non-null subtype", fmt.Sprintf(`{"subtypeId":%q}`, hero.ID), http.StatusUnprocessableEntity, "subtypeId"},
		{"non-empty properties", `{"propertyValues":{"title":"T"}}`, http.StatusUnprocessableEntity, "propertyValues"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPatch, base+"/"+blank.ID, "admin", tc.body, map[string]string{"If-Match": `"1"`})
			if rec.Code != tc.status || !hasCardFieldError(decodeCardError(t, rec), tc.field) {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
	rec = f.request(http.MethodGet, base+"/"+blank.ID, "admin", "", nil)
	if got := decodeCardTemplate(t, rec); got.Version != 1 || got.Name != "Blank Note" || got.TypeID != nil || got.SubtypeID != nil {
		t.Fatalf("failed untyped patches mutated template: %+v", got)
	}
	rec = f.request(http.MethodPatch, base+"/"+blank.ID, "admin",
		fmt.Sprintf(`{"contentBlocks":[{"id":%q,"type":"text","data":{"text":"Note body"}}]}`, cardBlockID1),
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update untyped template blocks status = %d body=%s", rec.Code, rec.Body.String())
	}
	updated := decodeCardTemplate(t, rec)
	if updated.TypeID != nil || updated.SubtypeID != nil || len(updated.ContentBlocks) != 1 ||
		updated.ContentBlocks[0].Data["text"] != "Note body" {
		t.Fatalf("unexpected updated untyped template: %+v", updated)
	}
	rec = f.request(http.MethodPost, base+"/"+blank.ID+"/apply", "editor", "", nil)
	applied = decodeCardTemplateApply(t, rec)
	if rec.Code != http.StatusOK || applied.TemplateVersion != 2 || len(applied.ContentBlocks) != 1 ||
		applied.ContentBlocks[0].Data["text"] != "Note body" || applied.TypeID != nil || applied.SubtypeID != nil {
		t.Fatalf("apply updated untyped template status=%d result=%+v", rec.Code, applied)
	}
}
