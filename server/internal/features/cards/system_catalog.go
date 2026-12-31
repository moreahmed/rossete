package cards

import "rossete/internal/features/cards/catalogseed"

func publishedSystemCardTypes() []CardType {
	definitions := catalogseed.SystemTypes()
	types := make([]CardType, 0, len(definitions))
	for _, definition := range definitions {
		subtypes := make([]CardSubtype, 0, len(definition.Subtypes))
		for _, subtype := range definition.Subtypes {
			subtypes = append(subtypes, CardSubtype{
				ID: subtype.ID, Name: subtype.Name, Status: CardSubtypeStatusActive,
			})
		}
		types = append(types, CardType{
			ID: definition.ID, Scope: CardTypeScopeSystem, SystemKey: &definition.SystemKey,
			Name: definition.Name, Subtypes: subtypes, PropertyDefinitions: []CardPropertyDefinition{},
			Status: CardTypeStatusActive, Version: catalogseed.TypeCatalogVersion,
		})
	}
	return types
}
