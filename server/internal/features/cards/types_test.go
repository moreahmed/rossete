package cards

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func subtypeByID(t *testing.T, cardType CardType, id string) CardSubtype {
	t.Helper()
	for _, subtype := range cardType.Subtypes {
		if subtype.ID == id {
			return subtype
		}
	}
	t.Fatalf("subtype %s not found in %+v", id, cardType.Subtypes)
	return CardSubtype{}
}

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
		{"status on create", `{"name":"X","status":"archived"}`, http.StatusBadRequest, ""},
		{"missing name", `{}`, http.StatusUnprocessableEntity, "name"},
		{"blank name", `{"name":"  "}`, http.StatusUnprocessableEntity, "name"},
		{"long name", `{"name":"` + strings.Repeat("a", 121) + `"}`, http.StatusUnprocessableEntity, "name"},
		{"client assigned subtype id", `{"name":"X","subtypes":[{"id":"` + cardMissingCardID + `","name":"Hero"}]}`, http.StatusUnprocessableEntity, "subtypes[0].id"},
		{"blank subtype name", `{"name":"X","subtypes":[{"name":"  "}]}`, http.StatusUnprocessableEntity, "subtypes[0].name"},
		{"duplicate subtype", `{"name":"X","subtypes":[{"name":"Hero"},{"name":"hero"}]}`, http.StatusConflict, "subtypes[1].name"},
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
	if cardType.Scope != CardTypeScopeWorld || cardType.WorldID == nil || *cardType.WorldID != cardWorldID || cardType.Name != "Species" || len(cardType.Subtypes) != 2 ||
		cardType.Subtypes[0].Name != "Human" || cardType.Subtypes[1].Name != "Elf" ||
		cardType.Subtypes[0].ID == "" || cardType.Subtypes[1].ID == "" ||
		cardType.Subtypes[0].Status != CardSubtypeStatusActive || cardType.Subtypes[1].Status != CardSubtypeStatusActive ||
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

	// Names are unique case-insensitively among active types within a World, but not across Worlds.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "admin", `{"name":"species"}`, nil)
	if rec.Code != http.StatusConflict || !hasCardFieldError(decodeCardError(t, rec), "name") {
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
		ID: "50000000-0000-4000-8000-000000000001", WorldID: testStringPtr(cardWorldID), Name: "A Archived",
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
	items := decodeWorldCardTypeList(t, rec)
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
	for _, tc := range []struct {
		body   string
		status int
		field  string
	}{
		{`{"status":"deleted"}`, http.StatusUnprocessableEntity, "status"},
		{`{"id":"` + cardType.ID + `"}`, http.StatusBadRequest, ""},
		{`{"worldId":"` + cardWorldID + `"}`, http.StatusBadRequest, ""},
		{`{"extra":true}`, http.StatusBadRequest, ""},
		{`{"subtypes":[{"id":"` + cardMissingCardID + `","name":"Ghost"}]}`, http.StatusUnprocessableEntity, "subtypes[0].id"},
	} {
		rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
			tc.body, map[string]string{"If-Match": `"1"`})
		if rec.Code != tc.status {
			t.Fatalf("type patch %s status = %d want=%d body=%s", tc.body, rec.Code, tc.status, rec.Body.String())
		}
		if tc.field != "" && !hasCardFieldError(decodeCardError(t, rec), tc.field) {
			t.Fatalf("type patch %s missing field %q body=%s", tc.body, tc.field, rec.Body.String())
		}
	}

	// Retain and rename the first subtype, add a new subtype, archive the omitted second subtype.
	human := cardType.Subtypes[0]
	elf := cardType.Subtypes[1]
	updateBody := fmt.Sprintf(`{
		"name":"  Species Updated  ",
		"subtypes":[{"id":%q,"name":"Champion"},{"name":"Sidekick"}]
	}`, human.ID)
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", updateBody,
		map[string]string{"If-Match": `"1"`, "X-Request-ID": "req-type-update"})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("type update status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	updatedType := decodeCardType(t, rec)
	if updatedType.Name != "Species Updated" || len(updatedType.Subtypes) != 3 ||
		updatedType.Version != 2 {
		t.Fatalf("unexpected updated type: %+v", updatedType)
	}
	champion := subtypeByID(t, updatedType, human.ID)
	if champion.Name != "Champion" || champion.Status != CardSubtypeStatusActive {
		t.Fatalf("unexpected renamed subtype: %+v", champion)
	}
	archivedElf := subtypeByID(t, updatedType, elf.ID)
	if archivedElf.Name != "Elf" || archivedElf.Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected archived subtype: %+v", archivedElf)
	}
	var sidekick CardSubtype
	for _, subtype := range updatedType.Subtypes {
		if subtype.ID != human.ID && subtype.ID != elf.ID {
			sidekick = subtype
		}
	}
	if sidekick.ID == "" || sidekick.Name != "Sidekick" || sidekick.Status != CardSubtypeStatusActive {
		t.Fatalf("unexpected new subtype: %+v", updatedType.Subtypes)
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
		cardType.ID, human.ID,
	), nil)

	// Property definition changes that invalidate existing Cards are rejected with 409
	// and must not reveal affected Card identifiers or content.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[{"key":"notes","label":"Notes","kind":"text","required":false}]}`,
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("invalidating property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	payload := decodeCardError(t, rec)
	if payload.Code != "card_type_conflict" || strings.Contains(payload.Message, card.ID) ||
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

	// Omitting an active subtype archives it instead of rejecting the update,
	// preserving the Card's stable subtype reference.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Sidekick"}]}`, sidekick.ID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("subtype archive update status = %d body=%s", rec.Code, rec.Body.String())
	}
	updatedType = decodeCardType(t, rec)
	if subtypeByID(t, updatedType, human.ID).Status != CardSubtypeStatusArchived ||
		subtypeByID(t, updatedType, sidekick.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, updatedType, elf.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected subtype statuses after archive: %+v", updatedType.Subtypes)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK || decodeCard(t, rec).SubtypeID == nil ||
		*decodeCard(t, rec).SubtypeID != human.ID {
		t.Fatalf("card subtype reference lost after archive: %d %s", rec.Code, rec.Body.String())
	}

	// A valid non-breaking update keeps all existing values and bumps the version.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[
			{"key":"status","label":"Lifecycle","kind":"option","required":true,"options":["active","inactive","retired"]},
			{"key":"notes","label":"Notes","kind":"text","required":false}
		]}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("valid definition update status = %d body=%s", rec.Code, rec.Body.String())
	}
	updatedType = decodeCardType(t, rec)
	if updatedType.Version != 4 || updatedType.PropertyDefinitions[0].Label != "Lifecycle" ||
		len(updatedType.PropertyDefinitions[0].Options) != 3 {
		t.Fatalf("unexpected definition update: %+v", updatedType)
	}

	// Archive concurrency is enforced.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("archive stale status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	// Archiving succeeds even while active Cards reference the type.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive in-use type status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "true" {
		t.Fatalf("archive capability header missing: %v", rec.Header())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK || decodeCardType(t, rec).Status != CardTypeStatusArchived || rec.Header().Get("ETag") != `"5"` {
		t.Fatalf("archived type fetch status = %d body=%s", rec.Code, rec.Body.String())
	}
	archivedType := decodeCardType(t, rec)
	if subtypeByID(t, archivedType, sidekick.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, archivedType, human.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("archiving type changed subtype statuses: %+v", archivedType.Subtypes)
	}
	// Archived types disappear from the active list.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types", "viewer", "", nil)
	if items := decodeWorldCardTypeList(t, rec); len(items) != 0 {
		t.Fatalf("archived type present in list: %+v", items)
	}

	// Existing Cards remain readable and editable in unrelated fields while
	// retaining their archived type/subtype assignment.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("archived-type card read status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		`{"name":"Still Readable"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("unrelated edit on archived-type card status = %d body=%s", rec.Code, rec.Body.String())
	}
	editedCard := decodeCard(t, rec)
	if editedCard.TypeID == nil || *editedCard.TypeID != cardType.ID || editedCard.SubtypeID == nil || *editedCard.SubtypeID != human.ID {
		t.Fatalf("unrelated edit changed archived assignment: %+v", editedCard)
	}
	// Retaining the same archived type/subtype explicitly is also allowed.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"typeId":%q,"subtypeId":%q,"name":"Still Readable 2"}`, cardType.ID, human.ID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("same archived assignment edit status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Switching to another subtype under an archived type is rejected.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"subtypeId":%q}`, sidekick.ID), map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "subtypeId") {
		t.Fatalf("switch subtype on archived type status = %d body=%s", rec.Code, rec.Body.String())
	}
	// New Cards cannot select an archived type.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Archived Type Card","typeId":%q}`, cardType.ID), nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "typeId") {
		t.Fatalf("create card with archived type status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Repeated archive is idempotent and produces no extra audit or version bump.
	auditCount := len(f.repo.AuditEntries())
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"5"`})
	if rec.Code != http.StatusNoContent || len(f.repo.AuditEntries()) != auditCount {
		t.Fatalf("repeated archive status = %d audits=%d", rec.Code, len(f.repo.AuditEntries()))
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "viewer", "", nil)
	if decodeCardType(t, rec).Version != 5 {
		t.Fatalf("repeated archive changed version: %s", rec.Body.String())
	}

	// Reactivate the type by ID; subtype statuses remain independent.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"status":"active"}`, map[string]string{"If-Match": `"5"`, "X-Request-ID": "req-type-reactivate"})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"6"` {
		t.Fatalf("reactivate type status = %d body=%s", rec.Code, rec.Body.String())
	}
	reactivatedType := decodeCardType(t, rec)
	if reactivatedType.Status != CardTypeStatusActive ||
		subtypeByID(t, reactivatedType, sidekick.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, reactivatedType, human.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected reactivated type: %+v", reactivatedType)
	}
	audits = f.repo.AuditEntries()
	lastAudit = audits[len(audits)-1]
	if lastAudit.Action != EventCardTypeUpdated || lastAudit.CorrelationID != "req-type-reactivate" ||
		len(lastAudit.ChangedFields) != 1 || lastAudit.ChangedFields[0] != "status" {
		t.Fatalf("unexpected reactivation audit: %+v", lastAudit)
	}
	// Reactivated type's active subtype is selectable again; archived subtype is not.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Archived Subtype Card","typeId":%q,"subtypeId":%q,"properties":{"status":"active"}}`,
			cardType.ID, human.ID), nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "subtypeId") {
		t.Fatalf("create card with archived subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Active Subtype Card","typeId":%q,"subtypeId":%q,"properties":{"status":"active"}}`,
			cardType.ID, sidekick.ID), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create card with reactivated type status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Existing Card can now switch to the active subtype.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"subtypeId":%q}`, sidekick.ID), map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("switch to active subtype status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Reactivate an archived subtype by including its ID in the complete active set.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Sidekick"},{"id":%q,"name":"Champion"}]}`, sidekick.ID, human.ID),
		map[string]string{"If-Match": `"6"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"7"` {
		t.Fatalf("reactivate subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	updatedType = decodeCardType(t, rec)
	if subtypeByID(t, updatedType, human.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, updatedType, sidekick.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, updatedType, elf.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected subtype statuses after reactivation: %+v", updatedType.Subtypes)
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Reactivated Subtype Card","typeId":%q,"subtypeId":%q,"properties":{"status":"active"}}`,
			cardType.ID, human.ID), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create card with reactivated subtype status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Duplicate active subtype names conflict with 409 and do not bump the version.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Sidekick"},{"name":"sidekick"}]}`, sidekick.ID),
		map[string]string{"If-Match": `"7"`})
	if rec.Code != http.StatusConflict || !hasCardFieldError(decodeCardError(t, rec), "subtypes[1].name") {
		t.Fatalf("duplicate active subtype name status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "viewer", "", nil)
	if decodeCardType(t, rec).Version != 7 {
		t.Fatalf("duplicate subtype conflict changed version: %s", rec.Body.String())
	}

	// Duplicate active type names conflict with 409 on update.
	otherActive := f.createType("admin", `{"name":"Other Active"}`)
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"name":"other active"}`, map[string]string{"If-Match": `"7"`})
	if rec.Code != http.StatusConflict || !hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("duplicate active type name update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "viewer", "", nil)
	if decodeCardType(t, rec).Version != 7 {
		t.Fatalf("duplicate type conflict changed version: %s", rec.Body.String())
	}
	_ = otherActive

	// Role gating and not-found/invalid IDs.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "editor",
		`{"name":"Nope"}`, map[string]string{"If-Match": `"7"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor type update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "viewer", "",
		map[string]string{"If-Match": `"7"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer type archive status = %d body=%s", rec.Code, rec.Body.String())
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

func TestHTTPCardTypeArchivedNameReuseAndReactivationConflict(t *testing.T) {
	f := newCardFixture(t)

	// Archived type names become available for reuse by active types.
	original := f.createType("admin", `{"name":"Reusable","subtypes":[{"name":"Old"}]}`)
	oldSubtype := original.Subtypes[0]
	rec := f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive original type status = %d body=%s", rec.Code, rec.Body.String())
	}
	replacement := f.createType("admin", `{"name":"reusable"}`)
	if replacement.Name != "reusable" || replacement.Status != CardTypeStatusActive {
		t.Fatalf("unexpected replacement type: %+v", replacement)
	}
	// Reactivating the archived type while the replacement is active conflicts.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin",
		`{"status":"active"}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict || !hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("reactivation name conflict status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "viewer", "", nil)
	if decodeCardType(t, rec).Version != 2 || decodeCardType(t, rec).Status != CardTypeStatusArchived {
		t.Fatalf("failed reactivation mutated type: %s", rec.Body.String())
	}
	// Archiving the replacement frees the name for reactivation.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+replacement.ID, "admin", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive replacement status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin",
		`{"status":"active"}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("reactivation after name reuse status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Archived subtype names can be reused by a new active subtype, while the
	// archived ID remains reserved and reactivatable.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin",
		`{"subtypes":[]}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("archive subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	archived := decodeCardType(t, rec)
	if len(archived.Subtypes) != 1 || archived.Subtypes[0].ID != oldSubtype.ID ||
		archived.Subtypes[0].Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected archived subtype: %+v", archived.Subtypes)
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin",
		`{"subtypes":[{"name":"Old"}]}`, map[string]string{"If-Match": `"4"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"5"` {
		t.Fatalf("reuse archived subtype name status = %d body=%s", rec.Code, rec.Body.String())
	}
	reused := decodeCardType(t, rec)
	if len(reused.Subtypes) != 2 {
		t.Fatalf("expected archived and active subtype with reused name: %+v", reused.Subtypes)
	}
	var newSubtype CardSubtype
	for _, subtype := range reused.Subtypes {
		if subtype.ID != oldSubtype.ID {
			newSubtype = subtype
		}
	}
	if newSubtype.ID == "" || newSubtype.ID == oldSubtype.ID || newSubtype.Name != "Old" ||
		newSubtype.Status != CardSubtypeStatusActive ||
		subtypeByID(t, reused, oldSubtype.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected reused subtype state: %+v", reused.Subtypes)
	}
	// Reactivating the archived ID while the new active subtype keeps the same
	// name conflicts.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Old"},{"id":%q,"name":"Old"}]}`, newSubtype.ID, oldSubtype.ID),
		map[string]string{"If-Match": `"5"`})
	if rec.Code != http.StatusConflict || !hasCardFieldError(decodeCardError(t, rec), "subtypes[1].name") {
		t.Fatalf("duplicate reactivation name status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Omitting the new active subtype archives it and allows reactivating the old ID.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+original.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Old"}]}`, oldSubtype.ID),
		map[string]string{"If-Match": `"5"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"6"` {
		t.Fatalf("reactivate old subtype status = %d body=%s", rec.Code, rec.Body.String())
	}
	final := decodeCardType(t, rec)
	if subtypeByID(t, final, oldSubtype.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, final, newSubtype.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected final subtype state: %+v", final.Subtypes)
	}
}

func TestHTTPCardTypeUpdatePreservesHistoricalCardProperties(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	card := f.createCard("editor", fmt.Sprintf(
		`{"name":"Archival","typeId":%q,"properties":{"title":"Keep"}}`, cardType.ID,
	), nil)
	stored, err := f.repo.GetCard(context.Background(), cardWorldID, card.ID)
	if err != nil {
		t.Fatalf("get seeded card: %v", err)
	}
	stored.Properties["legacy"] = "old"
	f.repo.SeedCard(stored)

	// A historical unknown value does not block compatible definition updates.
	rec := f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[
			{"key":"title","label":"Title","kind":"text","required":true},
			{"key":"power","label":"Power","kind":"number","required":false},
			{"key":"born","label":"Born","kind":"dateTime","required":false},
			{"key":"alive","label":"Alive","kind":"boolean","required":false},
			{"key":"tier","label":"Tier","kind":"option","required":false,"options":["S","A"]},
			{"key":"mentor","label":"Mentor","kind":"cardReference","required":false},
			{"key":"extra","label":"Extra","kind":"text","required":false}
		]}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("compatible definition update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("historical card get status = %d body=%s", rec.Code, rec.Body.String())
	}
	got := decodeCard(t, rec)
	if got.Properties["legacy"] != "old" || got.Properties["title"] != "Keep" || got.Version != 1 {
		t.Fatalf("historical values changed after definition update: %+v", got)
	}

	// Removing a definition still used by a Card remains a conflict.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"propertyDefinitions":[
			{"key":"power","label":"Power","kind":"number","required":false},
			{"key":"extra","label":"Extra","kind":"text","required":false}
		]}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("removing used definition status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardTypeManagementListAndPatchReactivation(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.createType("admin", `{"name":"Managed","subtypes":[{"name":"Active"},{"name":"Retired"}]}`)
	activeSubtype := cardType.Subtypes[0]
	retiredSubtype := cardType.Subtypes[1]

	rec := f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		fmt.Sprintf(`{"subtypes":[{"id":%q,"name":"Active"}]}`, activeSubtype.ID),
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("archive subtype status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Normal list exposes only active types and active subtypes for selection.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types", "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer list status = %d body=%s", rec.Code, rec.Body.String())
	}
	items := decodeWorldCardTypeList(t, rec)
	if len(items) != 1 || len(items[0].Subtypes) != 1 || items[0].Subtypes[0].ID != activeSubtype.ID {
		t.Fatalf("normal list leaked archived subtypes: %+v", items)
	}
	// Viewers cannot opt into archived definitions.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types?includeArchived=true", "viewer", "", nil)
	if items := decodeWorldCardTypeList(t, rec); len(items) != 1 || len(items[0].Subtypes) != 1 {
		t.Fatalf("viewer management list leaked archived subtypes: %+v", items)
	}
	// Managers can include archived subtypes for administration.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types?includeArchived=true", "admin", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("manager list status = %d body=%s", rec.Code, rec.Body.String())
	}
	items = decodeWorldCardTypeList(t, rec)
	if len(items) != 1 || len(items[0].Subtypes) != 2 ||
		subtypeByID(t, items[0], retiredSubtype.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("manager list missing archived subtype: %+v", items)
	}

	// Archive the type, then verify management list includes it and reactivation works by ID.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin", "",
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/card-types?includeArchived=true", "admin", "", nil)
	items = decodeWorldCardTypeList(t, rec)
	if len(items) != 1 || items[0].ID != cardType.ID || items[0].Status != CardTypeStatusArchived {
		t.Fatalf("manager list missing archived type: %+v", items)
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"status":"active"}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("reactivate missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"status":"active"}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("reactivate stale If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/card-types/"+cardType.ID, "admin",
		`{"status":"active"}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"4"` {
		t.Fatalf("reactivate patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	reactivated := decodeCardType(t, rec)
	if reactivated.Status != CardTypeStatusActive || reactivated.Version != 4 ||
		subtypeByID(t, reactivated, activeSubtype.ID).Status != CardSubtypeStatusActive ||
		subtypeByID(t, reactivated, retiredSubtype.ID).Status != CardSubtypeStatusArchived {
		t.Fatalf("unexpected reactivated type: %+v", reactivated)
	}
}

func decodeWorldCardTypeList(t *testing.T, rec *httptest.ResponseRecorder) []CardType {
	t.Helper()
	result := make([]CardType, 0)
	for _, cardType := range decodeCardTypeList(t, rec) {
		if cardType.Scope == CardTypeScopeWorld {
			result = append(result, cardType)
		}
	}
	return result
}
