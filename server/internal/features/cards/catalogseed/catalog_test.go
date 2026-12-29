package catalogseed

import (
	"strings"
	"testing"
)

func TestDefinitionsMatchStarterCatalogCounts(t *testing.T) {
	definitions := Definitions()
	wantCounts := map[string]int{
		"Character": 12,
		"Ecology":   5,
		"Event":     21,
		"Faction":   20,
		"Item":      18,
		"Location":  25,
		"Lore":      14,
		"Species":   0,
	}
	if len(definitions) != len(wantCounts) {
		t.Fatalf("definitions = %d, want %d", len(definitions), len(wantCounts))
	}
	for _, definition := range definitions {
		want, ok := wantCounts[definition.Name]
		if !ok {
			t.Fatalf("unexpected starter type %q", definition.Name)
		}
		if len(definition.Entries) != want {
			t.Fatalf("%s entries = %d, want %d", definition.Name, len(definition.Entries), want)
		}
		seen := map[string]bool{}
		for _, entry := range definition.Entries {
			if strings.TrimSpace(entry) == "" {
				t.Fatalf("%s contains a blank entry", definition.Name)
			}
			key := strings.ToLower(entry)
			if seen[key] {
				t.Fatalf("%s contains duplicate entry %q", definition.Name, entry)
			}
			seen[key] = true
		}
	}

	definitions[0].Name = "Mutated"
	if Definitions()[0].Name != "Character" {
		t.Fatal("Definitions returned mutable catalog data")
	}
}

func TestBuildMaterializesDeterministicUniqueIDs(t *testing.T) {
	worldID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	first := Build(worldID)
	second := Build("  " + strings.ToUpper(worldID) + "  ")
	if first.WorldID != worldID || second.WorldID != worldID {
		t.Fatalf("world IDs = %q / %q", first.WorldID, second.WorldID)
	}
	if len(first.Types) != 8 {
		t.Fatalf("types = %d, want 8", len(first.Types))
	}

	seen := map[string]string{}
	add := func(kind, id string) {
		t.Helper()
		if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
			t.Fatalf("%s ID %q is not a UUID", kind, id)
		}
		if id[14] != '5' || (id[19] != '8' && id[19] != '9' && id[19] != 'a' && id[19] != 'b') {
			t.Fatalf("%s ID %q is not a v5-style UUID", kind, id)
		}
		if previous, exists := seen[id]; exists {
			t.Fatalf("%s and %s share ID %q", previous, kind, id)
		}
		seen[id] = kind
	}

	totalSubtypes := 0
	for index, cardType := range first.Types {
		add("type:"+cardType.Name, cardType.ID)
		if cardType.ID != second.Types[index].ID {
			t.Fatalf("type %s ID is not deterministic", cardType.Name)
		}
		if cardType.SystemKey == "" || cardType.SystemKey != second.Types[index].SystemKey {
			t.Fatalf("type %s system key = %q", cardType.Name, cardType.SystemKey)
		}
		for _, subtype := range cardType.Subtypes {
			add("subtype:"+cardType.Name+"/"+subtype.Name, subtype.ID)
			if subtype.Key == "" {
				t.Fatalf("subtype %s/%s has no stable key", cardType.Name, subtype.Name)
			}
			totalSubtypes++
		}
	}
	if totalSubtypes != 115 {
		t.Fatalf("total subtypes = %d, want 115", totalSubtypes)
	}

	other := Build("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	for index, cardType := range first.Types {
		if cardType.ID == other.Types[index].ID {
			t.Fatalf("type %s ID is shared across Worlds", cardType.Name)
		}
		if cardType.SystemKey != other.Types[index].SystemKey {
			t.Fatalf("type %s system key is not stable across Worlds", cardType.Name)
		}
		if len(cardType.Subtypes) > 0 && cardType.Subtypes[0].ID == other.Types[index].Subtypes[0].ID {
			t.Fatalf("type %s subtype ID is shared across Worlds", cardType.Name)
		}
	}

	if AuditID(worldID, "card-type", "Character") !=
		AuditID(strings.ToUpper(worldID), "card-type", "Character") {
		t.Fatal("audit IDs are not deterministic")
	}
	if AuditID(worldID, "card-type", "Character") == AuditID(worldID, "card-type", "Item") {
		t.Fatal("audit IDs collide across keys")
	}
}

func TestSystemTemplatesAreGlobalStableAndKeyed(t *testing.T) {
	first := SystemTemplates()
	second := SystemTemplates()
	if len(first) != 115 {
		t.Fatalf("system templates = %d, want 115", len(first))
	}
	seen := map[string]bool{}
	for index, template := range first {
		if seen[template.ID] {
			t.Fatalf("duplicate system template ID %q", template.ID)
		}
		seen[template.ID] = true
		if template.TypeKey == "" || template.SubtypeKey == "" || template.Version < 1 || template.Name == "" {
			t.Fatalf("incomplete system template: %+v", template)
		}
		if template != second[index] {
			t.Fatalf("system template %d is not stable", index)
		}
		resolvedTypeKey, ok := SystemTemplateByID(template.ID)
		if !ok || resolvedTypeKey != template {
			t.Fatalf("SystemTemplateByID(%q) = %+v, %v", template.ID, resolvedTypeKey, ok)
		}
		subtypeID, ok := ResolveSubtypeID(
			"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", template.TypeKey, template.SubtypeKey,
		)
		if !ok || subtypeID == "" {
			t.Fatalf("could not resolve subtype for %+v", template)
		}
	}
	if _, ok := SystemTemplateByID("00000000-0000-4000-8000-000000000000"); ok {
		t.Fatal("unknown system template resolved")
	}
}
