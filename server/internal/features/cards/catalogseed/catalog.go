// Package catalogseed defines the immutable starter Card Type and Template
// catalog copied into each newly created World. The catalog contains only
// names: property definitions, property values, and content blocks start empty.
package catalogseed

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
)

// TypeDefinition is one starter Card type and the subtype/template names
// seeded beneath it.
type TypeDefinition struct {
	Name    string
	Entries []string
}

// starterDefinitions is the single source of truth for the starter catalog.
// Keep it unexported so callers cannot mutate process-wide seed data.
var starterDefinitions = []TypeDefinition{
	{
		Name: "Character",
		Entries: []string{
			"Investigator", "Cultist", "Medium", "Student", "Professor", "Scholar",
			"Survivor", "Hunter", "Medic", "Inventor", "Aristocrat", "Airship Captain",
		},
	},
	{
		Name:    "Ecology",
		Entries: []string{"Flora", "Fauna", "Monster", "Predator", "Automaton"},
	},
	{
		Name: "Event",
		Entries: []string{
			"Meeting", "Festival", "Mission", "Ritual", "Haunting", "Contact", "Incident",
			"Treaty", "Quest", "Battle", "Revolt", "Prophecy", "Coronation", "Lecture",
			"Ceremony", "Storm", "Hunt", "Discovery", "Exhibition", "Voyage", "Invention",
		},
	},
	{
		Name: "Faction",
		Entries: []string{
			"Company", "Agency", "Corporation", "Cult", "Gang", "Government", "Order",
			"Organization", "Syndicate", "Family", "Coven", "Guild", "Empire", "Noble House",
			"Tribe", "Society", "Department", "Community", "Group", "House",
		},
	},
	{
		Name: "Item",
		Entries: []string{
			"Vehicle", "Device", "Weapon", "Artifact", "Document", "Implant", "Relic",
			"Tech", "Tome", "Armor", "Resource", "Potion", "Spell", "Book", "Manuscript",
			"Tool", "Supplies", "Gadget",
		},
	},
	{
		Name: "Location",
		Entries: []string{
			"Planet", "Station", "Town", "Landmark", "Ship", "City", "Country", "Outpost",
			"Colony", "Village", "Forest", "Kingdom", "Hamlet", "Castle", "Dungeon",
			"Continent", "University", "Library", "Archive", "Region", "Wilderness",
			"Shelter", "Camp", "Factory", "Airship",
		},
	},
	{
		Name: "Lore",
		Entries: []string{
			"Culture", "Curse", "Law", "Legend", "Technology", "History", "Occult",
			"Magic System", "Religion", "Theory", "Secret", "Technique", "Knowledge", "Science",
		},
	},
	{
		Name:    "Species",
		Entries: []string{},
	},
}

// Type is one materialized starter Card type for a specific World.
type Type struct {
	ID        string
	Name      string
	Subtypes  []Subtype
	Templates []Template
}

// Subtype is one materialized starter subtype.
type Subtype struct {
	ID   string
	Name string
}

// Template is one materialized starter reusable Card template.
type Template struct {
	ID        string
	Name      string
	TypeID    string
	SubtypeID *string
}

// Catalog is the complete starter catalog materialized for one World with
// deterministic server-generated identifiers.
type Catalog struct {
	WorldID string
	Types   []Type
}

// Definitions returns a copy of the immutable starter definitions.
func Definitions() []TypeDefinition {
	result := make([]TypeDefinition, len(starterDefinitions))
	for index, definition := range starterDefinitions {
		entries := make([]string, len(definition.Entries))
		copy(entries, definition.Entries)
		result[index] = TypeDefinition{Name: definition.Name, Entries: entries}
	}
	return result
}

// Build materializes the starter catalog for worldID. Identifiers are
// deterministic per World so retrying seeding reuses the same identities and
// never duplicates rows.
func Build(worldID string) Catalog {
	worldID = strings.ToLower(strings.TrimSpace(worldID))
	catalog := Catalog{
		WorldID: worldID,
		Types:   make([]Type, 0, len(starterDefinitions)),
	}
	for _, definition := range starterDefinitions {
		typeID := deterministicID("card-type:" + worldID + ":" + definition.Name)
		typeEntry := Type{
			ID:        typeID,
			Name:      definition.Name,
			Subtypes:  make([]Subtype, 0, len(definition.Entries)),
			Templates: make([]Template, 0, len(definition.Entries)),
		}
		for _, entryName := range definition.Entries {
			subtypeID := deterministicID("card-subtype:" + worldID + ":" + definition.Name + ":" + entryName)
			templateID := deterministicID("card-template:" + worldID + ":" + definition.Name + ":" + entryName)
			subtypeIDCopy := subtypeID
			typeEntry.Subtypes = append(typeEntry.Subtypes, Subtype{ID: subtypeID, Name: entryName})
			typeEntry.Templates = append(typeEntry.Templates, Template{
				ID:        templateID,
				Name:      entryName,
				TypeID:    typeID,
				SubtypeID: &subtypeIDCopy,
			})
		}
		catalog.Types = append(catalog.Types, typeEntry)
	}
	return catalog
}

// AuditID returns the deterministic audit identifier for one seeded resource,
// preventing duplicate audit entries when seeding is retried.
func AuditID(worldID, kind, key string) string {
	return deterministicID("audit:" + strings.ToLower(strings.TrimSpace(worldID)) + ":" + kind + ":" + key)
}

// deterministicID derives a stable RFC 4122 version-5 style UUID from key.
func deterministicID(key string) string {
	namespace := []byte("rossete-starter-catalog-v1:")
	hash := sha1.New()
	hash.Write(namespace)
	hash.Write([]byte(key))
	sum := hash.Sum(nil)
	var b [16]byte
	copy(b[:], sum[:16])
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(b[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}
