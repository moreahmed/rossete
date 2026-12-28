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

	totalTemplates := 0
	for index, cardType := range first.Types {
		add("type:"+cardType.Name, cardType.ID)
		if cardType.ID != second.Types[index].ID {
			t.Fatalf("type %s ID is not deterministic", cardType.Name)
		}
		if len(cardType.Subtypes) != len(cardType.Templates) {
			t.Fatalf("%s subtypes/templates mismatch: %d/%d", cardType.Name, len(cardType.Subtypes), len(cardType.Templates))
		}
		for subtypeIndex, subtype := range cardType.Subtypes {
			add("subtype:"+cardType.Name+"/"+subtype.Name, subtype.ID)
			template := cardType.Templates[subtypeIndex]
			add("template:"+cardType.Name+"/"+template.Name, template.ID)
			if subtype.Name != template.Name || template.TypeID != cardType.ID ||
				template.SubtypeID == nil || *template.SubtypeID != subtype.ID {
				t.Fatalf("unexpected paired template for %s/%s: %+v", cardType.Name, subtype.Name, template)
			}
			totalTemplates++
		}
	}
	if totalTemplates != 115 {
		t.Fatalf("total templates = %d, want 115", totalTemplates)
	}

	other := Build("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	for index, cardType := range first.Types {
		if cardType.ID == other.Types[index].ID {
			t.Fatalf("type %s ID is shared across Worlds", cardType.Name)
		}
		if len(cardType.Templates) == 0 {
			continue
		}
		if cardType.Templates[0].ID == other.Types[index].Templates[0].ID {
			t.Fatalf("type %s template ID is shared across Worlds", cardType.Name)
		}
	}

	if AuditID(worldID, "card-template", "Character:Investigator") !=
		AuditID(strings.ToUpper(worldID), "card-template", "Character:Investigator") {
		t.Fatal("audit IDs are not deterministic")
	}
	if AuditID(worldID, "card-type", "Character") == AuditID(worldID, "card-template", "Character") {
		t.Fatal("audit IDs collide across kinds")
	}
}
