# ROS-005/ROS-006: System Card Type and Template Catalog

The platform publishes one built-in catalog that is available in every World.
Publishing a new type, subtype, or template makes it available to existing and
new Worlds. Individual Cards and the definitions created by World members
remain World-owned.

- Source catalog: [Cards.txt](../Cards.txt)
- Custom type lifecycle: [ROS-005](./ROS-005-define-custom-card-types-and-subtypes.md)
- API contracts: [ROS-004 Cards and Card types](../contracts/openapi/ROS-004-cards.yaml) and [ROS-006 Card templates](../contracts/openapi/ROS-006-card-templates.yaml)

## Catalog

The initial publication contains these active Card types. Each named entry
under a type is both an active subtype and a separate reusable template that
selects that subtype by default.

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

The initial catalog defines names and classifications. Templates use empty
property values and empty initial content blocks until a release supplies
content. Species is available as a type without default subtypes or templates.
World managers may create custom templates for any active type, including
Species.

## Ownership and compatibility

| Definition | Ownership | Availability and lifecycle |
|---|---|---|
| System type and subtype | Platform | Stable UUIDs shared across Worlds. Read-only through World APIs. |
| World type and subtype | One World | Visible in that World. Managed under ROS-005. |
| System template | Platform | Stable UUID and published version. Read-only through World APIs. |
| World custom template | One World | Visible in that World. Can be created, edited, archived, and reactivated by authorized managers. |

The World Card type list and detail routes expose the system and World
definitions available to that World. The response uses `scope: system` with
`worldId: null` for platform definitions, and `scope: world` with the owning
UUID for World definitions. Subtypes inherit the ownership of their type.

Older Worlds may already have local copies of the starter types. Keep those IDs,
names, subtype state, property definitions, and existing Card and template
references. These definitions remain World-owned, even when a historical
`systemKey` is present. The client distinguishes them from the shared definitions
when names coincide. A local rename or archive has no effect on the shared catalog.

## Resolution and persistence

- A typed system template stores a stable platform `typeKey` and an optional
  `subtypeKey`. Apply and duplicate resolve these keys to the canonical system
  UUIDs. The same template returns the same classification in every authorized
  World, regardless of its legacy or custom type definitions.
- Blank Cards and World custom templates can use an available system type or
  a type owned by their World. A selected subtype must belong to the selected
  type. Untyped drafts and templates use null type/subtype IDs and empty property
  values.
- Preserve database integrity so a Card or World template can reference a shared
  type or its own World's type. Same-World constraints still apply to parent
  documents, media, and Card references in property values.
- Publishing the system catalog is a platform release operation. Persist each
  canonical system type once and keep its IDs stable across releases. Synchronize
  the shared catalog independently of World creation and keep legacy World
  definitions intact. System template records can live in platform-owned storage
  or a versioned package. Increment the bundled type catalog version when
  changing an existing system type, including publishing a subtype beneath it.
  Keep existing keys stable when extending the catalog.
- Treat type availability, property validation, and authorization as server
  decisions. Cached definitions can support offline display. Card creation
  revalidates every submitted value through ROS-004.

## Template workflows

Apply returns a draft containing classification, properties, and content blocks.
The normal Card creation endpoint saves the Card in the chosen World. A
template version or provenance record does not create a live link to Card values.

**Duplicate to this World** creates an independent, editable custom template
with its own ID and version. Its type/subtype may still reference the shared
classification. Record the source system template ID and version for attribution.
The source template and previous duplicates retain independent lifecycles.

- `GET /system/card-templates` lists published system templates.
- `POST /system/card-templates/{templateId}/apply?worldId=...` prepares a draft
  for the selected World.
- `GET/POST /worlds/{worldId}/card-templates` lists and creates World custom
  templates. A create request with `sourceSystemTemplateId` duplicates a
  system template.
- `POST /worlds/{worldId}/card-templates/{templateId}/apply` prepares a draft
  from a custom template.
- World mutations of system types return `403 system_card_type_read_only`.
  System templates have no World edit or archive operation.

System catalog visibility does not grant World access. Listing World
definitions, applying templates, duplicating templates, and creating Cards
continue to require the respective World capabilities. Document and Card
permissions are checked by the relevant operations.

## Client behavior

- List shared and World-owned types in the World context and indicate their
  source. Shared entries expose read-only type details. World definitions
  expose lifecycle controls according to the caller's capability.
- Keep system templates discoverable in the chooser without a matching World
  type. Selecting a system template initializes its classification. Treat
  template selection and subtype changes as separate actions.
- Label system and World custom templates. Open a World custom template for
  editing once the server confirms duplication.
- Preserve entered values and surface errors on failed operations. Stale
  cached data should be identified and refreshed on reconnection.

## Verification

- The same published types, subtype IDs, and templates appear in Worlds
  created before or after publication.
- Existing World definitions and references retain their IDs and behavior.
  Renaming or archiving a legacy type does not affect system template apply.
- Applying a system template in two Worlds resolves identical type/subtype
  IDs. Each resulting Card and each custom duplicate belongs to the selected
  World.
- World API callers can create and edit local definitions under their existing
  permissions. System type mutation and cross-World local assignments fail.
