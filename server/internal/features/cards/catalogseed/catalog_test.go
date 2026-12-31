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
		subtypes := map[string]bool{}
		for _, cardType := range SystemTypes() {
			for _, subtype := range cardType.Subtypes {
				subtypes[subtype.ID] = true
			}
		}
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

func TestSystemTypesMaterializeStableUniqueIDs(t *testing.T) {
	first := SystemTypes()
	second := SystemTypes()
	if len(first) != 8 {
		t.Fatalf("types = %d, want 8", len(first))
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
	for index, cardType := range first {
		add("type:"+cardType.Name, cardType.ID)
		if cardType.ID != second[index].ID {
			t.Fatalf("type %s ID is not deterministic", cardType.Name)
		}
		if cardType.SystemKey == "" || cardType.SystemKey != second[index].SystemKey {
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

	first[0].Subtypes[0].Name = "Changed"
	if SystemTypes()[0].Subtypes[0].Name != "Investigator" {
		t.Fatal("SystemTypes returned mutable catalog data")
	}
}

func TestSystemTemplatesAreGlobalStableAndKeyed(t *testing.T) {
	first := SystemTemplates()
	second := SystemTemplates()
	if len(first) != 115 {
		t.Fatalf("system templates = %d, want 115", len(first))
	}
	seen := map[string]bool{}
	subtypes := map[string]bool{}
	for _, cardType := range SystemTypes() {
		for _, subtype := range cardType.Subtypes {
			subtypes[subtype.ID] = true
		}
	}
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
		if !subtypes[SystemSubtypeID(template.TypeKey, template.SubtypeKey)] {
			t.Fatalf("could not resolve subtype for %+v", template)
		}
	}
	if _, ok := SystemTemplateByID("00000000-0000-4000-8000-000000000000"); ok {
		t.Fatal("unknown system template resolved")
	}
}
