// Package catalogseed defines the platform-owned system Card types, subtypes,
// and templates shared by every World.
package catalogseed

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
)

// TypeDefinition is one system Card type and its subtype names.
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

// Type is one published system Card type.
type Type struct {
	ID        string
	SystemKey string
	Name      string
	Subtypes  []Subtype
}

// Subtype is one published system subtype.
type Subtype struct {
	ID   string
	Key  string
	Name string
}

// SystemTemplate is one immutable platform-owned template. IDs and keys are
// stable across Worlds and releases; SystemTemplate records never reference a
// World.
type SystemTemplate struct {
	ID         string
	Name       string
	TypeKey    string
	SubtypeKey string
	Version    int
}

// TypeCatalogVersion versions the published type definitions. Increment it
// when adding a subtype to an existing type or changing a published definition.
// Older servers then leave the newer catalog rows intact.
const TypeCatalogVersion = 1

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

// TypeKey returns the stable platform key for a starter type name. A published
// name that needs a rename must retain its original key and identifiers.
func TypeKey(name string) string {
	return slugify(name)
}

// SubtypeKey returns the stable platform key for a starter subtype name.
func SubtypeKey(name string) string {
	return slugify(name)
}

func slugify(value string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			builder.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && builder.Len() > 0 {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(builder.String(), "-")
}

// SystemTypes returns the platform type catalog, with stable shared IDs.
func SystemTypes() []Type {
	types := make([]Type, 0, len(starterDefinitions))
	for _, definition := range starterDefinitions {
		typeKey := TypeKey(definition.Name)
		typeEntry := Type{
			ID:        SystemTypeID(typeKey),
			SystemKey: typeKey,
			Name:      definition.Name,
			Subtypes:  make([]Subtype, 0, len(definition.Entries)),
		}
		for _, entryName := range definition.Entries {
			subtypeKey := SubtypeKey(entryName)
			typeEntry.Subtypes = append(typeEntry.Subtypes, Subtype{
				ID:   SystemSubtypeID(typeKey, subtypeKey),
				Key:  subtypeKey,
				Name: entryName,
			})
		}
		types = append(types, typeEntry)
	}
	return types
}

// SystemTypeID returns the canonical identifier for the given platform key.
func SystemTypeID(typeKey string) string {
	return deterministicID("system-card-type:" + typeKey)
}

// SystemSubtypeID returns the canonical identifier for a platform subtype key.
func SystemSubtypeID(typeKey, subtypeKey string) string {
	return deterministicID("system-card-subtype:" + typeKey + ":" + subtypeKey)
}

// SystemTemplates returns the immutable platform system template catalog. The
// returned slice is freshly built and safe for callers to retain.
func SystemTemplates() []SystemTemplate {
	result := make([]SystemTemplate, 0)
	for _, definition := range starterDefinitions {
		typeKey := TypeKey(definition.Name)
		for _, entryName := range definition.Entries {
			subtypeKey := SubtypeKey(entryName)
			result = append(result, SystemTemplate{
				ID:         deterministicID("system-card-template:" + typeKey + ":" + subtypeKey),
				Name:       entryName,
				TypeKey:    typeKey,
				SubtypeKey: subtypeKey,
				Version:    1,
			})
		}
	}
	return result
}

// SystemTemplateByID returns one immutable platform system template.
func SystemTemplateByID(id string) (SystemTemplate, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, definition := range starterDefinitions {
		typeKey := TypeKey(definition.Name)
		for _, entryName := range definition.Entries {
			subtypeKey := SubtypeKey(entryName)
			candidateID := deterministicID("system-card-template:" + typeKey + ":" + subtypeKey)
			if candidateID == id {
				return SystemTemplate{
					ID:         candidateID,
					Name:       entryName,
					TypeKey:    typeKey,
					SubtypeKey: subtypeKey,
					Version:    1,
				}, true
			}
		}
	}
	return SystemTemplate{}, false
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
