package cards

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestHTTPCardTypeValidationAndLifecycle(t *testing.T) {
	f := newCardFixture(t)

	// Authentication and strict input validation.
	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "", `{"name":"Type"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated type create status = %d", rec.Code)
	}
	for _, tc := range []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{"malformed", `{"name":`, http.StatusBadRequest, ""},
		{"null body", `null`, http.StatusBadRequest, ""},
		{"unknown field", `{"name":"X","unknown":true}`, http.StatusBadRequest, ""},
		{"immutable id", `{"id":"` + cardMissingCardID + `","name":"X"}`, http.StatusBadRequest, ""},
		{"missing name", `{}`, http.StatusUnprocessableEntity, "name"},
		{"blank name", `{"name":"  "}`, http.StatusUnprocessableEntity, "name"},
		{"long name", `{"name":"` + strings.Repeat("a", 121) + `"}`, http.StatusUnprocessableEntity, "name"},
		{"client assigned subtype id", `{"name":"X","subtypes":[{"id":"` + cardMissingCardID + `","name":"Hero"}]}`, http.StatusUnprocessableEntity, "subtypes[0].id"},
		{"blank subtype name", `{"name":"X","subtypes":[{"name":"  "}]}`, http.StatusUnprocessableEntity, "subtypes[0].name"},
		{"duplicate subtype", `{"name":"X","subtypes":[{"name":"Hero"},{"name":"hero"}]}`, http.StatusUnprocessableEntity, "subtypes[1].name"},
		{"null subtypes", `{"name":"X","subtypes":null}`, http.StatusUnprocessableEntity, "subtypes"},
		{"missing definition key", `{"name":"X","propertyDefinitions":[{"label":"A","kind":"text","required":false}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].key"},
		{"duplicate definition key", `{"name":"X","propertyDefinitions":[{"key":"a","label":"A","kind":"text","required":false},{"key":"A","label":"A2","kind":"text","required":false}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[1].key"},
		{"missing definition label", `{"name":"X","propertyDefinitions":[{"key":"a","label":" ","kind":"text","required":false}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].label"},
		{"unsupported kind", `{"name":"X","propertyDefinitions":[{"key":"a","label":"A","kind":"json","required":false}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].kind"},
		{"option missing options", `{"name":"X","propertyDefinitions":[{"key":"a","label":"A","kind":"option","required":false}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].options"},
		{"option duplicate options", `{"name":"X","propertyDefinitions":[{"key":"a","label":"A","kind":"option","required":false,"options":["One","one"]}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].options[1]"},
		{"text with options", `{"name":"X","propertyDefinitions":[{"key":"a","label":"A","kind":"text","required":false,"options":["One"]}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].options"},
		{"definition missing required", `{"name":"X","propertyDefinitions":[{"key":"a","label":"A","kind":"text"}]}`, http.StatusUnprocessableEntity, "propertyDefinitions[0].required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "admin", tc.body, nil)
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

	// Create a type with normalized values and server-assigned identifiers.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "admin", `{
		"name":"  Species  ",
		"subtypes":[{"name":"  Human  "},{"name":"Elf"}],
		"propertyDefinitions":[
			{"key":"  status  ","label":"  Status  ","kind":"option","required":true,"options":[" active ","inactive"]},
			{"key":"notes","label":"Notes","kind":"text","required":false}
		]
	}`, map[string]string{"X-Request-ID": "req-type-create"})
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create type status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "true" ||
		rec.Header().Get("X-Rossete-Can-Create-Cards") != "true" {
		t.Fatalf("admin type capability headers = %v", rec.Header())
	}
	cardType := decodeCardType(t, rec)
	if rec.Header().Get("Location") != "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID {
		t.Fatalf("type Location = %q", rec.Header().Get("Location"))
	}
	if cardType.WorldID != cardWorldID || cardType.Name != "Species" || len(cardType.Subtypes) != 2 ||
		cardType.Subtypes[0].Name != "Human" || cardType.Subtypes[1].Name != "Elf" ||
		cardType.Subtypes[0].ID == "" || cardType.Subtypes[1].ID == "" ||
		len(cardType.PropertyDefinitions) != 2 ||
		cardType.PropertyDefinitions[0].Key != "status" || cardType.PropertyDefinitions[0].Label != "Status" ||
		len(cardType.PropertyDefinitions[0].Options) != 2 || cardType.PropertyDefinitions[0].Options[0] != "active" ||
		cardType.Status != CardTypeStatusActive || cardType.Version != 1 {
		t.Fatalf("unexpected created card type: %+v", cardType)
	}
	audits := f.repo.AuditEntries()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != EventCardTypeCreated || lastAudit.ResourceType != "card_type" ||
		lastAudit.ResourceID != cardType.ID || lastAudit.CorrelationID != "req-type-create" {
		t.Fatalf("unexpected type create audit: %+v", lastAudit)
	}

	// Names are unique case-insensitively within a World, but not across Worlds.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "admin", `{"name":"species"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("duplicate type name status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardOtherWorldID+"/card-types", "owner", `{"name":"Species"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("same type name in another world status = %d body=%s", rec.Code, rec.Body.String())
	}
	otherType := decodeCardType(t, rec)
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+otherType.ID, "viewer", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-world type get status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Listing returns only active types, sorted by name, with viewer capabilities.
	archivedSeed := CardType{
		ID: "50000000-0000-4000-8000-000000000001", WorldID: cardWorldID, Name: "A Archived",
		Subtypes: []CardSubtype{}, PropertyDefinitions: []CardPropertyDefinition{},
		Status: CardTypeStatusArchived, Version: 2,
	}
	f.repo.SeedCardType(archivedSeed)
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types", "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer list types status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "false" ||
		rec.Header().Get("X-Rossete-Can-Create-Cards") != "false" {
		t.Fatalf("viewer type capability headers = %v", rec.Header())
	}
	items := decodeCardTypeList(t, rec)
	if len(items) != 1 || items[0].ID != cardType.ID {
		t.Fatalf("active type list = %+v", items)
	}
	// GET by ID includes archived types.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+archivedSeed.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK || decodeCardType(t, rec).Status != CardTypeStatusArchived || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("archived type get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/not-a-uuid", "viewer", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid type id get status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Update concurrency and strict merge-patch.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"name":"Renamed"}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing type If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"name":"Renamed"}`, map[string]string{"If-Match": `"9"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` ||
		decodeCardError(t, rec).Code != "precondition_failed" {
		t.Fatalf("stale type update status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty type update status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"status":"archived"}`, `{"id":"` + cardType.ID + `"}`, `{"worldId":"` + cardWorldID + `"}`, `{"extra":true}`, `{"subtypes":[{"id":"` + cardMissingCardID + `","name":"Ghost"}]}`} {
		expected := http.StatusBadRequest
		if strings.HasPrefix(body, `{"subtypes"`) {
			expected = http.StatusUnprocessableEntity
		}
		rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
			body, map[string]string{"If-Match": `"1"`})
		if rec.Code != expected {
			t.Fatalf("type patch %s status = %d want=%d body=%s", body, rec.Code, expected, rec.Body.String())
		}
	}

	// Retain and rename the first subtype, add a new subtype, remove the unused second subtype.
	hero := cardType.Subtypes[0]
	updateBody := fmt.Sprintf(`{
		"name":"  Species Updated  ",
		"subtypes":[{"id":%q,"name":"Champion"},{"name":"Sidekick"}]
	}`, hero.ID)
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", updateBody,
		map[string]string{"If-Match": `"1"`, "X-Request-ID": "req-type-update"})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("type update status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	updatedType := decodeCardType(t, rec)
	if updatedType.Name != "Species Updated" || len(updatedType.Subtypes) != 2 ||
		updatedType.Subtypes[0].ID != hero.ID || updatedType.Subtypes[0].Name != "Champion" ||
		updatedType.Subtypes[1].Name != "Sidekick" || updatedType.Subtypes[1].ID == hero.ID ||
		updatedType.Version != 2 {
		t.Fatalf("unexpected updated type: %+v", updatedType)
	}
	audits = f.repo.AuditEntries()
	lastAudit = audits[len(audits)-1]
	if lastAudit.Action != EventCardTypeUpdated || lastAudit.CorrelationID != "req-type-update" {
		t.Fatalf("unexpected type update audit: %+v", lastAudit)
	}
	changed := map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		changed[field] = true
	}
	if !changed["name"] || !changed["subtypes"] || changed["propertyDefinitions"] {
		t.Fatalf("unexpected type update changed fields: %+v", lastAudit.ChangedFields)
	}

	// Create an active Card using the type and the retained subtype.
	card := f.createCard("editor", fmt.Sprintf(
		`{"name":"Specied Card","typeId":%q,"subtypeId":%q,"properties":{"status":"active","notes":"hi"}}`,
		cardType.ID, hero.ID,
	), nil)

	// Property definition changes that invalidate existing Cards are rejected with 409 and names.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[{"key":"notes","label":"Notes","kind":"text","required":false}]}`,
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("invalidating property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	payload := decodeCardError(t, rec)
	if payload.Code != "card_type_conflict" || !strings.Contains(payload.Message, card.ID) ||
		!strings.Contains(payload.Message, "status") {
		t.Fatalf("unexpected property conflict: %+v", payload)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "", nil)
	if decodeCardType(t, rec).Version != 2 {
		t.Fatalf("conflicting property update changed version: %s", rec.Body.String())
	}

	// Changing a property kind also conflicts.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[
			{"key":"status","label":"Status","kind":"number","required":true},
			{"key":"notes","label":"Notes","kind":"text","required":false}
		]}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("kind change conflict status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Removing a subtype still used by an active Card conflicts.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Sidekick"}]}`, updatedType.Subtypes[1].ID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "card_type_conflict" ||
		!strings.Contains(rec.Body.String(), card.ID) || !strings.Contains(rec.Body.String(), hero.ID) {
		t.Fatalf("subtype removal conflict status = %d body=%s", rec.Code, rec.Body.String())
	}

	// A valid non-breaking update keeps all existing values and bumps the version.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[
			{"key":"status","label":"Lifecycle","kind":"option","required":true,"options":["active","inactive","retired"]},
			{"key":"notes","label":"Notes","kind":"text","required":false}
		]}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("valid definition update status = %d body=%s", rec.Code, rec.Body.String())
	}
	updatedType = decodeCardType(t, rec)
	if updatedType.Version != 3 || updatedType.PropertyDefinitions[0].Label != "Lifecycle" ||
		len(updatedType.PropertyDefinitions[0].Options) != 3 {
		t.Fatalf("unexpected definition update: %+v", updatedType)
	}

	// Archive is blocked while active Cards use the type.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "card_type_in_use" {
		t.Fatalf("archive in-use type status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Archive concurrency is still enforced.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("archive stale status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}

	// Deleting the Card allows archiving; deleted Cards do not block it.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete card before archive status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive unused type status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "true" {
		t.Fatalf("archive capability header missing: %v", rec.Header())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK || decodeCardType(t, rec).Status != CardTypeStatusArchived || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("archived type fetch status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Archived types disappear from list and reject updates/use.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types", "viewer", "", nil)
	if items := decodeCardTypeList(t, rec); len(items) != 0 {
		t.Fatalf("archived type present in list: %+v", items)
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"name":"Cannot Update"}`, map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusConflict || decodeCardError(t, rec).Code != "invalid_state" {
		t.Fatalf("update archived type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Archived Type Card","typeId":%q}`, cardType.ID), nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "typeId") {
		t.Fatalf("create card with archived type status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Repeated archive is idempotent and produces no extra audit.
	auditCount := len(f.repo.AuditEntries())
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusNoContent || len(f.repo.AuditEntries()) != auditCount {
		t.Fatalf("repeated archive status = %d audits=%d", rec.Code, len(f.repo.AuditEntries()))
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardMissingCardID, "admin", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("archive unknown type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/not-a-uuid", "admin", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("archive invalid type status = %d body=%s", rec.Code, rec.Body.String())
	}
}
