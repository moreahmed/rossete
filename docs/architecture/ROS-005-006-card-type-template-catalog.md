# ROS-005/ROS-006: Starter Card Type and Template Catalog

## Status

Proposed - implementation-ready design, subject to backlog reconciliation

## Source

- Backlog:
  - [ROS-005 - Define custom Card types and subtypes](./ROS-005-define-custom-card-types-and-subtypes.md)
  - ROS-006 - Create reusable Card templates
- User-provided catalog: `Cards.txt`
- ClickUp discovery:
  - ROS-005 is complete.
  - ROS-006 is `to do`.
  - ROS-006 depends on ROS-005 and ROS-007.
- SRS:
  - [§4.3 Custom Types and Templates](../../Rossete_Software_Requirements_Specification.md)
  - [§14.3 World Info Panel](../../Rossete_Software_Requirements_Specification.md)
  - FR-004 and FR-007
- Existing API contract:
  - [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml)
  - [ROS-006-card-templates.yaml](../contracts/openapi/ROS-006-card-templates.yaml)

## Problem

New Worlds need useful starting classifications and reusable creation choices instead of an empty type configuration. The catalog supplied for this feature provides eight broadly usable Card types and a list of templates/subtypes for each type, while preserving the requirement that World data remain customizable.

The starter catalog is a platform-managed system catalog. System templates are globally owned and immutable; they are not copied into individual Worlds. World-specific custom templates remain separately owned and editable within their World.

## Catalog

When a new World is initialized, it starts with these active Card types:

| Main type | Starter subtypes and templates |
|---|---|
| Character | Investigator, Cultist, Medium, Student, Professor, Scholar, Survivor, Hunter, Medic, Inventor, Aristocrat, Airship Captain |
| Ecology | Flora, Fauna, Monster, Predator, Automaton |
| Event | Meeting, Festival, Mission, Ritual, Haunting, Contact, Incident, Treaty, Quest, Battle, Revolt, Prophecy, Coronation, Lecture, Ceremony, Storm, Hunt, Discovery, Exhibition, Voyage, Invention |
| Faction | Company, Agency, Corporation, Cult, Gang, Government, Order, Organization, Syndicate, Family, Coven, Guild, Empire, Noble House, Tribe, Society, Department, Community, Group, House |
| Item | Vehicle, Device, Weapon, Artifact, Document, Implant, Relic, Tech, Tome, Armor, Resource, Potion, Spell, Book, Manuscript, Tool, Supplies, Gadget |
| Location | Planet, Station, Town, Landmark, Ship, City, Country, Outpost, Colony, Village, Forest, Kingdom, Hamlet, Castle, Dungeon, Continent, University, Library, Archive, Region, Wilderness, Shelter, Camp, Factory, Airship |
| Lore | Culture, Curse, Law, Legend, Technology, History, Occult, Magic System, Religion, Theory, Secret, Technique, Knowledge, Science |
| Species | No starter subtypes or templates |

The UI must also provide `Create a new type`. `Create a new template` is available within every active type, including Species.

## Scope

### In scope

- Seed a starter catalog when a new active World is created.
- Display the eight starter types in the selected World's Types panel.
- Create the catalog entries as editable, World-owned active definitions.
- Seed each listed catalog name as both:
  - an active subtype of its main Card type, and
  - an active reusable template associated with that main type and subtype.
- Allow a new template to be created inside any active type.
- Allow templates to be created, viewed, updated, duplicated, archived, and reactivated.
- Apply a template to a new Card so that type, subtype, properties, and content-block seed data are initialized.
- Preserve each definition and template independently after renaming or archival.
- Provide loading, empty, validation, unavailable, forbidden, conflict, and offline states.

### Out of scope

- Server-enforced built-in-only catalog entries or globally shared catalog resources.
- New AI-generated template restructuring (ROS-016).
- Import/export of the starter catalog.
- A catalog marketplace or cross-World template sharing.
- Automatic synchronization when a template or property definition changes.
- Permanent deletion of catalog-created identities.
- Special property schemas for catalog entries. The supplied catalog contains names only.

## Relationship between types, subtypes, and templates

The same catalog name represents two linked resources rather than one duplicated definition:

| Resource | Purpose | Stable relation |
|---|---|---|
| Card type | Broad classification: Character, Ecology, Event, and so on | One Card type per main name |
| Subtype | Short-lived or durable classification for a Card | `subtype.typeId` points to the main type |
| Card template | Reusable initial Card structure | `template.typeId` and optional `template.subtypeId` |

For example, `Character / Investigator` seeds:

- Active Character Card type.
- Active Investigator subtype under Character.
- Active reusable template named Investigator under Character, associated with that subtype.

This relationship is a default pairing, not an identity merge:

- Renaming or archiving the Investigator subtype does not silently rename or archive the Investigator template.
- Renaming or archiving the template does not change the subtype.
- A template may later be updated to use a different subtype or no subtype.
- Existing Cards retain their subtype ID and template-applied values. They do not retain a live dependency on the template.

## Product decisions

1. **Catalog entries are local copies.**
   The catalog is seed data. Every type and template receives server-generated IDs within the target World. It can be renamed, archived, or reactivated independently by an authorized World manager.

2. **Catalog seeding is idempotent.**
   A new World receives the catalog exactly once. Failed seeding must not leave a partially initialized World. Retrying World creation or later repair must not duplicate names or IDs.

3. **The catalog is not the source of truth after seeding.**
   No update to static catalog code is automatically pushed into existing Worlds. Existing Worlds preserve local mutations.

4. **Existing Worlds receive no implicit migration.**
   Do not silently add, rename, archive, or overwrite catalog entries in existing Worlds. A separate catalog activation/import workflow would be required.

5. **Species has no starter subtype/template.**
   It is seeded as an active Card type only. Its Types panel allows the owner or an authorized manager to add a subtype and reusable template.

6. **Create a template within a type.**
   The template editor is type-scoped and defaults `typeId` to the active type. Subtype selection is optional and must belong to that type.

7. **Applying a template is a snapshot.**
   A successful apply operation initializes Card fields, property values, and content blocks only. Later template changes do not mutate existing Cards.

8. **Templates do not grant fields.**
   The supplied catalog contains no property definitions or content-block content. Seeded templates therefore start with the type's canonical property definitions and an empty content-block list unless future catalog content supplies values.

9. **Server state remains authoritative.**
   A template or subtype may be cached for offline display, but cannot grant access or bypass validation. Applying a template revalidates type, subtype, properties, and references on the server.

## Data model

### Card type

Reuse `card_types` from ROS-005 and ROS-004.

The starter catalog seeds:

- Eight active rows.
- Active subtypes for all catalog names except Species.
- Zero starter subtypes for Species.
- Empty `propertyDefinitions` because no property schema was supplied.

No catalog/source/version field is required for the first implementation. If catalog provenance is needed later, add it as optional metadata rather than identity.

### Card subtype

Reuse the existing subtype JSON representation within `card_types.subtypes`.

Catalog entries include a stable subtype ID, name, and `active` status.

### Card template

Add a World-scoped template aggregate:

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable template identifier |
| `worldId` | UUID | Immutable owning World |
| `name` | string | Required, 1-120 characters |
| `typeId` | UUID | Active or historically retained Card type |
| `subtypeId` | UUID/null | Subtype belonging to `typeId`, if selected |
| `propertyValues` | object | Initial values validated against `typeId` |
| `contentBlocks` | object[] | Optional initial registered blocks |
| `status` | enum | `active`, `archived` |
| `createdAt` / `updatedAt` | timestamps | RFC3339 |
| `version` | integer | ETag/version |

Template values are snapshots. They are not authoritative Card values after a Card is created.

Suggested persistence:

- `card_templates` table with `world_id`, `type_id`, `subtype_id`, `name`, `property_values`, `content_blocks`, `status`, timestamps, and version.
- Foreign-key composite constraints ensure type/subtype/template IDs belong to the same World.
- Add a unique active `(world_id, type_id, lower(name))` index.
- Archived templates retain their row and stable ID.
- Retired types/subtypes do not cascade-delete templates.

## API contract

Reuse existing type endpoints for catalog subtype definitions:

| Method | Path | Behavior |
|---|---|---|
| `GET` | `/worlds/{worldId}/card-types` | List seeded and custom types/subtypes |
| `POST` | `/worlds/{worldId}/card-types` | Create a custom type |
| `PATCH` | `/worlds/{worldId}/card-types/{typeId}` | Rename or maintain subtypes |
| `DELETE` | `/worlds/{worldId}/card-types/{typeId}` | Archive a type |

Add a dedicated [ROS-006-card-templates.yaml](../contracts/openapi/ROS-006-card-templates.yaml) contract with these World-scoped endpoints:

| Method | Path | Behavior |
|---|---|---|
| `GET` | `/worlds/{worldId}/card-templates` | List active templates, optionally filtered by `typeId` |
| `POST` | `/worlds/{worldId}/card-templates` | Create a template |
| `GET` | `/worlds/{worldId}/card-templates/{templateId}` | View one template |
| `PATCH` | `/worlds/{worldId}/card-templates/{templateId}` | Update name, subtype, property values, or content blocks |
| `DELETE` | `/worlds/{worldId}/card-templates/{templateId}` | Archive a template |
| `POST` | `/worlds/{worldId}/card-templates/{templateId}/apply` | Start or prepare a new Card with template seed data |

### Contract and consistency rules

- List results are World-scoped and include only templates visible to the caller.
- `GET` may include an `includeArchived=true` option for authorized managers.
- Create/update require active or accessible type/subtype assignments.
- Property values are validated against the Card type through ROS-007.
- Content blocks use the ROS-004 registered block contract.
- `PATCH` is merge-patch and requires `If-Match`.
- Missing `If-Match` returns `428`; stale versions return `412`.
- Archive is idempotent and retains the template row.
- Reactivation uses `PATCH { "status": "active" }` and requires the template ETag.
- `apply` must not create the Card itself. It returns a normalized draft or seed object consumed by `POST /cards`.
- The apply response must not claim that a Card was created.
- Unknown fields and cross-World/subtype mismatches are rejected.

## Card creation integration

The Card creation flow supports two entry modes:

1. **Blank Card:** choose a type and optional subtype, then use no template.
2. **Template:** choose an active template, initialize type/subtype/property/content-block fields, then allow editing before save.

The final `POST /worlds/{worldId}/cards` remains canonical. It revalidates every template-derived value and does not trust client-only template data.

Template application behavior:

- Set `typeId` from the template.
- Set `subtypeId` from the template if active.
- Initialize property values only where supplied by the template.
- Initialize registered content blocks only where supplied by the template.
- Preserve user edits made after applying the template.
- A template with an archived or unavailable subtype may still be viewed as a historical template, but it cannot initialize a new Card until reactivated or changed.

## Frontend design

Add the catalog to the selected World's Types panel and Card creation flow.

### Types panel

Display:

- Eight seeded main types.
- Each active subtype grouped under its main type.
- A `Create a new type` action.
- A `Create a new template` action for every active type.
- A separate archived view for authorized managers.
- `Species` with an empty subtype/template state and a clear create action.

### Card creation

Before Card creation, show a template chooser that is:

- Filtered to active templates in the selected type.
- Searchable by template name.
- Separate from subtype selection.
- Able to start with `Blank` or a named starter template.

The template and subtype controls must stay independent where possible:

- Selecting a template sets its default subtype, but the user may change it to another active subtype.
- Selecting a subtype does not automatically apply an unrelated template unless the UI explicitly offers one.

### UI states

- Loading: show non-blocking catalog/template loading.
- Empty: distinguish no custom types, no subtype/templates for Species, and no template matches.
- Invalid: retain all user edits and map field errors to exact template or Card fields.
- Unavailable: preserve drafts and offer retry.
- Forbidden/not found: hide inaccessible World/template data and provide a safe return path.
- Conflict: preserve the local draft and offer reload/compare/copy-draft recovery.
- Archive: confirm independent effects on subtypes/templates.
- Offline: cached templates may be viewed stale; template and subtype mutations require server confirmation.

## Authorization

All operations require an authenticated active account.

| Operation | Required authorization |
|---|---|
| View active types and templates | Active World access and `cards.read` |
| View archived definitions | Active World access and Card-type/template management capability |
| Create/update/archive/reactivate type/subtype | World-level Card-type management |
| Create/update/archive/reactivate template | World-level template management, normally owner/admin |
| Apply a template and create a Card | `cards.create` plus applicable document permissions |

Platform administrators do not bypass World membership. Super-admin access outside membership follows ROS-002 and is audited. If authorization is unavailable, mutations fail closed.

## Seeding and persistence

World creation and catalog seeding must commit in one transaction boundary:

1. Resolve the new World ID and owner membership.
2. Create the World row and ownership.
3. Create the eight type rows and catalog subtypes.
4. Create matching reusable template rows.
5. Create the World and catalog audit entries.
6. Publish a world-created event only after commit.

The transaction must reject partial catalog data. The repository should be idempotent in case of retry:

- Reuse an existing World ID.
- Skip only exactly matching seed definitions.
- Never overwrite a user-renamed or already-edited seed copy.
- Do not decrement versions or create duplicate audit entries.

Catalog seeding is an implementation concern for ROS-002's World-create service and the ROS-005/ROS-006 repositories. It must not use static process memory as a second source of truth.

PostgreSQL remains authoritative. Seed catalog events are notifications only and must not recreate templates or types.

## Error states

| Case | HTTP response |
|---|---|
| Malformed JSON or invalid UUID | `400` |
| Invalid name, subtype, property, block, or template state | `422` with field errors |
| No authentication or inactive account | `401` |
| Caller lacks World/template/management capability | `403` or non-disclosing `404` |
| Duplicate active name or invalid lifecycle change | `409` |
| Stale template/type ETag | `412` |
| Missing `If-Match` | `428` |
| Database or authorization unavailable | `503` |

All errors use the shared `{ code, message, fieldErrors? }` envelope.

## Acceptance criteria mapping

- **World context:** Every seeded type, subtype, and template belongs to the new World only.
- **Create/view/update/removal:** Main types and templates have normal create/view/update/archive/reactivate flows.
- **Persistent reuse:** Cards store their own values and stable IDs after applying a template.
- **Card context:** Applying a template initializes a Card draft and final creation uses the normal Card API.
- **Membership and permissions:** Catalog reads require World access; mutations require management capability.
- **Empty/error states:** Species has an explicit empty state; all catalog operations preserve drafts and report failures safely.

## Implementation work items

### Shared seed catalog

1. Add an immutable catalog-definition module containing only the eight main names and catalog subtypes/template names.
2. Copy the catalog into a World transactionally during World creation.
3. Generate stable server IDs and mark every seed type/subtype/template active.
4. Leave property definitions and template property values empty.
5. Make seed creation retry-safe and non-destructive to existing World edits.

### Backend

1. Reuse ROS-004/ROS-005 Card type and subtype repositories.
2. Add `card_templates` persistence and lifecycle operations.
3. Add template create/read/update/archive/reactivate/apply endpoints.
4. Validate template property values and content blocks against ROS-007/ROS-004.
5. Add atomic seeding, independent template/subtype archival, audits, and ETags.

### Frontend

1. Render starter types and grouped subtypes in the Types panel.
2. Render `Create a new type` and type-scoped `Create a new template`.
3. Add reusable template list/create/edit/archive/reactivate flows.
4. Add template selection to Card creation.
5. Preserve type, subtype, properties, blocks, and draft edits through failures.

### Contract

1. Add `docs/contracts/openapi/ROS-006-card-templates.yaml`.
2. Link the new contract from ROS-006 and this catalog design.
3. Validate `card-templates` responses, ETags, field errors, and lifecycle statuses.

## Verification

- Creating a World produces exactly eight active types and no duplicate catalog resources on retry.
- Character has 12 seeded subtype/template pairs.
- Ecology has 5 pairs.
- Event has 21 pairs.
- Faction has 20 pairs.
- Item has 18 pairs.
- Location has 25 pairs.
- Lore has 14 pairs.
- Species is active with no starter subtype or template.
- Renaming or archiving a subtype does not change a paired template.
- Renaming or archiving a template does not change a paired subtype.
- Custom templates can be created in Species and every active type.
- Applying a template initializes a Card draft without creating the Card.
- Saving the Card revalidates every template-derived value on the server.
- Existing Cards remain unchanged when a template changes.
- A failed World-create transaction leaves no partial catalog.
- New and existing World mutations are authorized, audited, ETag-safe, and free of cross-World references.

 
## Superseding architecture decision: global system templates and World custom templates

This section supersedes the earlier proposal in this document that catalog templates are copied into each World or become editable World-owned definitions.

### Ownership and visibility

Rossete has two template scopes:

1. **System templates**
   - Owned by the platform, stored once, and centrally curated.
   - Immutable to all World users, including World owners and administrators.
   - Globally available to every World, including Worlds created before the templates were introduced.
   - Never copied or seeded into a World as part of World creation or migration.
   - Have stable platform template IDs, stable `typeKey`/`subtypeKey` references, and a published version.
   - Platform publication/versioning is an operational release concern, not a World-user CRUD API.

2. **World custom templates**
   - Owned by exactly one World and managed under that World's authorization rules.
   - Can be created from scratch, edited, duplicated, archived, and reactivated by authorized World members.
   - May be typed (reference a World-specific type/subtype) or untyped (`typeId=null`, `subtypeId=null`).
   - Remain independent snapshots even if their source system template changes in a later platform release.

System templates are not editable in place. A user who wants to customize one must explicitly **Duplicate to this World**. The result is a new World-owned custom template, which can then be edited independently.

### Type resolution

System templates must not store World UUIDs. A typed system template stores stable platform `typeKey` and optional `subtypeKey` values. The target World exposes corresponding type definitions through stable keys. Applying or duplicating a typed system template resolves those keys to the target World's type/subtype IDs at request time.

- If the target World has no active matching type or subtype, return a conflict with a clear resolution path; do not silently create a type, fall back to another type, or apply partial properties.
- Untyped system templates use null type and subtype keys and resolve to `typeId=null` and `subtypeId=null`.
- A system template's property seed values must validate against the resolved type's current property definitions.
- Custom templates use World-local UUID references and cannot cross World boundaries.

### Applying and duplicating

Applying either source returns a normalized Card draft; it does not create a Card. The user may edit the draft before submitting it to ROS-004 Card creation.

- Applying a system template resolves its stable keys against the selected World and returns World-local type/subtype IDs.
- Applying a custom template resolves its World-local type/subtype IDs.
- Duplicating a system template creates a new custom template snapshot in the selected World. The duplicate records source provenance (system template ID and source version) for attribution only; it is not a live link and receives its own custom-template ID/version.
- Later system template releases do not mutate existing Cards, existing custom duplicates, or already-created drafts.
- Template application never mutates the template or a Card.

### Untyped template support

Both system and custom templates may be untyped. An untyped template has null type and subtype and an empty property-value object, but may seed a name, aliases where supported by the creation draft, and content blocks. Applying it produces an untyped Card draft. This allows users to create Cards without first creating a World-specific type.

### World creation and migration

World creation must not copy system templates. Existing Worlds immediately see the current published system template catalog through the global read API; no World migration or backfill is required to expose new system templates. World custom templates remain untouched.

### API and contract ownership

The authoritative contract is [ROS-006-card-templates.yaml](../contracts/openapi/ROS-006-card-templates.yaml).

- `GET /system/card-templates` lists immutable platform templates.
- `POST /system/card-templates/{templateId}/apply?worldId=...` resolves a system template for a target World and returns a draft.
- `GET/POST /worlds/{worldId}/card-templates` list and manage World-owned custom templates.
- A custom-template create request may include `sourceSystemTemplateId` to create an independent duplicate.
- `POST /worlds/{worldId}/card-templates/{templateId}/apply` applies a custom template.
- There are no system-template update, archive, or delete endpoints exposed to World users.

### Frontend behavior

- Show system and World templates together in the template chooser, clearly labeled by source.
- System templates are selectable but have no edit/archive controls.
- World custom templates expose actions according to World capabilities.
- Offer **Duplicate to this World** on system templates. Open the duplicate in the custom-template editor only after the server confirms creation.
- Make typed and untyped choices explicit. An untyped template can be applied without a type selection.
- Preserve draft values on type-resolution conflicts, validation errors, and network failures.

### Backend responsibilities

- Keep system catalog data in platform-owned storage or a versioned package; never add a World foreign key to system template records.
- Enforce immutability at the API and persistence boundary for World callers.
- Resolve stable type/subtype keys to World-local IDs inside the target World.
- Validate property values and content-block schemas at apply and duplicate time.
- Persist provenance for duplicates without coupling their lifecycle to the source.
- Return consistent template source/version metadata in apply results and audit custom-template duplication.
