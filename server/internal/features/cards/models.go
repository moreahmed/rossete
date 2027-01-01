package cards

import "time"

// CardStatus represents the lifecycle state of a Card.
type CardStatus string

const (
	CardStatusActive  CardStatus = "active"
	CardStatusDeleted CardStatus = "deleted"
)

// CardTypeStatus represents the lifecycle state of a Card type.
type CardTypeStatus string

const (
	CardTypeStatusActive   CardTypeStatus = "active"
	CardTypeStatusArchived CardTypeStatus = "archived"
)

// CardTemplateStatus represents the lifecycle state of a reusable Card template.
type CardTemplateStatus string

const (
	CardTemplateStatusActive   CardTemplateStatus = "active"
	CardTemplateStatusArchived CardTemplateStatus = "archived"
)

// PropertyKind is the supported set of typed Card property values.
type PropertyKind string

const (
	PropertyKindText          PropertyKind = "text"
	PropertyKindNumber        PropertyKind = "number"
	PropertyKindDateTime      PropertyKind = "dateTime"
	PropertyKindBoolean       PropertyKind = "boolean"
	PropertyKindOption        PropertyKind = "option"
	PropertyKindCardReference PropertyKind = "cardReference"
)

// CardReference is the canonical shape of a cardReference property value.
type CardReference struct {
	CardID string `json:"cardId"`
}

// CardSubtypeStatus shares the active/archived lifecycle vocabulary with Card
// types while keeping subtype status independent from the parent type status.
type CardSubtypeStatus = CardTypeStatus

const (
	CardSubtypeStatusActive   = CardTypeStatusActive
	CardSubtypeStatusArchived = CardTypeStatusArchived
)

// CardSubtype classifies Cards within a Card type.
type CardSubtype struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Status CardSubtypeStatus `json:"status"`
}

// CardSubtypeRequest is a subtype entry in a Card type create/update payload.
// ID is omitted for a new subtype and supplied when retaining/renaming one.
type CardSubtypeRequest struct {
	ID   *string
	Name string
}

// CardPropertyDefinition describes one typed Card property.
type CardPropertyDefinition struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Kind     PropertyKind `json:"kind"`
	Required bool         `json:"required"`
	Options  []string     `json:"options,omitempty"`
}

type CardTypeScope string

const (
	CardTypeScopeSystem CardTypeScope = "system"
	CardTypeScopeWorld  CardTypeScope = "world"
)

// CardType is a shared system or World-owned category with subtypes and properties.
type CardType struct {
	ID                  string                   `json:"id"`
	WorldID             *string                  `json:"worldId"`
	Scope               CardTypeScope            `json:"scope"`
	SystemKey           *string                  `json:"systemKey"`
	Name                string                   `json:"name"`
	Subtypes            []CardSubtype            `json:"subtypes"`
	PropertyDefinitions []CardPropertyDefinition `json:"propertyDefinitions"`
	Status              CardTypeStatus           `json:"status"`
	Version             int                      `json:"version"`
}

// Crop describes a normalized crop rectangle within a cover image.
type Crop struct {
	X      *float64 `json:"x,omitempty"`
	Y      *float64 `json:"y,omitempty"`
	Width  *float64 `json:"width,omitempty"`
	Height *float64 `json:"height,omitempty"`
}

// CoverImage references a World media asset with optional crop/rotation metadata.
type CoverImage struct {
	MediaID  string `json:"mediaId"`
	Crop     *Crop  `json:"crop,omitempty"`
	Rotation int    `json:"rotation"`
}

// ContentBlock is one ordered, registered content block on a Card.
type ContentBlock struct {
	ID            string         `json:"id"`
	Type          string         `json:"type"`
	SchemaVersion int            `json:"schemaVersion"`
	Data          map[string]any `json:"data"`
}

// Card is the canonical World-scoped Card entity.
type Card struct {
	ID               string         `json:"id"`
	WorldID          string         `json:"worldId"`
	ParentDocumentID *string        `json:"parentDocumentId"`
	Name             string         `json:"name"`
	Aliases          []string       `json:"aliases"`
	TypeID           *string        `json:"typeId"`
	SubtypeID        *string        `json:"subtypeId"`
	CoverImage       *CoverImage    `json:"coverImage"`
	Properties       map[string]any `json:"properties"`
	ContentBlocks    []ContentBlock `json:"contentBlocks"`
	Status           CardStatus     `json:"status"`
	CreatedBy        string         `json:"createdBy"`
	UpdatedBy        string         `json:"updatedBy"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	DeletedAt        *time.Time     `json:"deletedAt"`
	Version          int            `json:"version"`
}

// CardPage is the cursor-paginated Card list response.
type CardPage struct {
	Items      []Card  `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// FieldError describes a single validation failure for an API field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ErrorResponse is the canonical API error envelope.
type ErrorResponse struct {
	Code              string       `json:"code"`
	Message           string       `json:"message"`
	FieldErrors       []FieldError `json:"fieldErrors,omitempty"`
	RetryAfterSeconds *int         `json:"retryAfterSeconds,omitempty"`
}

// CreateCardRequest is the payload for POST /api/v1/worlds/{worldId}/cards.
type CreateCardRequest struct {
	ParentDocumentID *string
	Name             string
	Aliases          []string
	TypeID           *string
	SubtypeID        *string
	CoverImage       *CoverImage
	Properties       map[string]any
	ContentBlocks    []ContentBlock
}

// UpdateCardRequest is the merge-patch payload for PATCH Cards. Set flags
// distinguish an omitted nullable field from an explicit null.
type UpdateCardRequest struct {
	ParentDocumentID    *string
	ParentDocumentIDSet bool
	Name                *string
	Aliases             []string
	AliasesSet          bool
	TypeID              *string
	TypeIDSet           bool
	SubtypeID           *string
	SubtypeIDSet        bool
	CoverImage          *CoverImage
	CoverImageSet       bool
	Properties          map[string]any
	PropertiesSet       bool
}

func (r UpdateCardRequest) Empty() bool {
	return r.ParentDocumentID == nil && !r.ParentDocumentIDSet &&
		r.Name == nil &&
		r.Aliases == nil && !r.AliasesSet &&
		r.TypeID == nil && !r.TypeIDSet &&
		r.SubtypeID == nil && !r.SubtypeIDSet &&
		r.CoverImage == nil && !r.CoverImageSet &&
		r.Properties == nil && !r.PropertiesSet
}

// ListCardsRequest contains filters and pagination for listing Cards.
type ListCardsRequest struct {
	Query            string
	TypeID           string
	ParentDocumentID string
	Cursor           string
	Limit            int
}

// CreateCardTypeRequest is the payload for POST /worlds/{worldId}/card-types.
type CreateCardTypeRequest struct {
	Name                string
	Subtypes            []CardSubtypeRequest
	PropertyDefinitions []CardPropertyDefinition
}

// UpdateCardTypeRequest is the merge-patch payload for PATCH Card types.
// Status is optional: setting it to active reactivates an archived type.
type UpdateCardTypeRequest struct {
	Name                   *string
	Status                 *CardTypeStatus
	Subtypes               []CardSubtypeRequest
	SubtypesSet            bool
	PropertyDefinitions    []CardPropertyDefinition
	PropertyDefinitionsSet bool
}

func (r UpdateCardTypeRequest) Empty() bool {
	return r.Name == nil && r.Status == nil && !r.SubtypesSet && !r.PropertyDefinitionsSet
}

// CardTemplate is a World-scoped reusable initial Card structure.
type CardTemplate struct {
	ID                          string             `json:"id"`
	WorldID                     string             `json:"worldId"`
	SourceSystemTemplateID      *string            `json:"sourceSystemTemplateId"`
	SourceSystemTemplateVersion *int               `json:"sourceSystemTemplateVersion"`
	Name                        string             `json:"name"`
	TypeID                      *string            `json:"typeId"`
	SubtypeID                   *string            `json:"subtypeId"`
	PropertyValues              map[string]any     `json:"propertyValues"`
	ContentBlocks               []ContentBlock     `json:"contentBlocks"`
	Status                      CardTemplateStatus `json:"status"`
	CreatedAt                   time.Time          `json:"createdAt"`
	UpdatedAt                   time.Time          `json:"updatedAt"`
	Version                     int                `json:"version"`
}

// SystemCardTemplate is an immutable platform-owned template available to all
// Worlds. Typed templates reference stable platform keys rather than World IDs.
type SystemCardTemplate struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	TypeKey        *string        `json:"typeKey"`
	SubtypeKey     *string        `json:"subtypeKey"`
	PropertyValues map[string]any `json:"propertyValues"`
	ContentBlocks  []ContentBlock `json:"contentBlocks"`
	Version        int            `json:"version"`
}

// CreateCardTemplateRequest is the payload for POST /card-templates.
type CreateCardTemplateRequest struct {
	Name                   string
	TypeID                 *string
	TypeIDSet              bool
	SubtypeID              *string
	SubtypeIDSet           bool
	SourceSystemTemplateID *string
	PropertyValues         map[string]any
	PropertyValuesSet      bool
	ContentBlocks          []ContentBlock
	ContentBlocksSet       bool
}

// UpdateCardTemplateRequest is the merge-patch payload for PATCH Card templates.
type UpdateCardTemplateRequest struct {
	Name              *string
	Status            *CardTemplateStatus
	SubtypeID         *string
	SubtypeIDSet      bool
	PropertyValues    map[string]any
	PropertyValuesSet bool
	ContentBlocks     []ContentBlock
	ContentBlocksSet  bool
}

func (r UpdateCardTemplateRequest) Empty() bool {
	return r.Name == nil && r.Status == nil && !r.SubtypeIDSet && !r.PropertyValuesSet && !r.ContentBlocksSet
}

// CardTemplateListFilter is the repository-level template query.
type CardTemplateListFilter struct {
	WorldID         string
	TypeID          string
	IncludeArchived bool
}

// Template source values returned in apply results.
const (
	TemplateSourceSystem = "system"
	TemplateSourceWorld  = "world"
)

// CardTemplateApplyResult is the normalized Card seed returned by apply. It
// never claims a Card was created.
type CardTemplateApplyResult struct {
	TemplateID                          string         `json:"templateId"`
	TemplateVersion                     int            `json:"templateVersion"`
	TemplateSource                      string         `json:"templateSource"`
	TemplateSourceSystemTemplateID      *string        `json:"templateSourceSystemTemplateId"`
	TemplateSourceSystemTemplateVersion *int           `json:"templateSourceSystemTemplateVersion"`
	TypeID                              *string        `json:"typeId"`
	SubtypeID                           *string        `json:"subtypeId"`
	Properties                          map[string]any `json:"properties"`
	ContentBlocks                       []ContentBlock `json:"contentBlocks"`
}

// AuditEntry captures one Card or Card-type mutation for the audit trail.
type AuditEntry struct {
	ID            string
	ActorID       string
	WorldID       string
	ResourceType  string
	ResourceID    string
	Action        string
	ChangedFields []string
	CorrelationID string
	OccurredAt    time.Time
}

// IdempotencyRecord maps a create retry key to a persisted Card.
type IdempotencyRecord struct {
	WorldID   string
	ActorID   string
	Key       string
	CardID    string
	CreatedAt time.Time
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneIntPtr(value *int) *int {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneFloatPtr(value *float64) *float64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneCrop(crop *Crop) *Crop {
	if crop == nil {
		return nil
	}
	return &Crop{
		X:      cloneFloatPtr(crop.X),
		Y:      cloneFloatPtr(crop.Y),
		Width:  cloneFloatPtr(crop.Width),
		Height: cloneFloatPtr(crop.Height),
	}
}

func cloneCoverImage(cover *CoverImage) *CoverImage {
	if cover == nil {
		return nil
	}
	return &CoverImage{
		MediaID:  cover.MediaID,
		Crop:     cloneCrop(cover.Crop),
		Rotation: cover.Rotation,
	}
}

func cloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		cloned := make(map[string]any, len(typed))
		for key, entry := range typed {
			cloned[key] = cloneAny(entry)
		}
		return cloned
	case []any:
		cloned := make([]any, len(typed))
		for index, entry := range typed {
			cloned[index] = cloneAny(entry)
		}
		return cloned
	case []string:
		return append([]string(nil), typed...)
	case CardReference:
		return CardReference{CardID: typed.CardID}
	default:
		return value
	}
}

func cloneProperties(properties map[string]any) map[string]any {
	cloned := make(map[string]any, len(properties))
	for key, value := range properties {
		cloned[key] = cloneAny(value)
	}
	return cloned
}

func cloneContentBlocks(blocks []ContentBlock) []ContentBlock {
	cloned := make([]ContentBlock, len(blocks))
	for index, block := range blocks {
		cloned[index] = ContentBlock{
			ID:            block.ID,
			Type:          block.Type,
			SchemaVersion: block.SchemaVersion,
			Data:          cloneProperties(block.Data),
		}
		if cloned[index].SchemaVersion == 0 {
			cloned[index].SchemaVersion = 1
		}
	}
	return cloned
}

func normalizeCard(card Card) Card {
	card.ContentBlocks = cloneContentBlocks(card.ContentBlocks)
	if card.Aliases == nil {
		card.Aliases = []string{}
	}
	if card.Properties == nil {
		card.Properties = map[string]any{}
	}
	if card.ContentBlocks == nil {
		card.ContentBlocks = []ContentBlock{}
	}
	return card
}

func cloneCard(card Card) Card {
	card = normalizeCard(card)
	cloned := card
	cloned.ParentDocumentID = cloneStringPtr(card.ParentDocumentID)
	cloned.TypeID = cloneStringPtr(card.TypeID)
	cloned.SubtypeID = cloneStringPtr(card.SubtypeID)
	cloned.CoverImage = cloneCoverImage(card.CoverImage)
	cloned.Aliases = append([]string{}, card.Aliases...)
	cloned.Properties = cloneProperties(card.Properties)
	cloned.DeletedAt = cloneTimePtr(card.DeletedAt)
	return cloned
}

func normalizeSubtypeStatus(status CardSubtypeStatus) CardSubtypeStatus {
	if status == "" {
		return CardSubtypeStatusActive
	}
	return status
}

func cloneCardType(cardType CardType) CardType {
	cloned := cardType
	cloned.WorldID = cloneStringPtr(cardType.WorldID)
	cloned.Scope = CardTypeScopeWorld
	if cloned.WorldID == nil {
		cloned.Scope = CardTypeScopeSystem
	}
	cloned.SystemKey = cloneStringPtr(cardType.SystemKey)
	cloned.Subtypes = make([]CardSubtype, len(cardType.Subtypes))
	for index, subtype := range cardType.Subtypes {
		subtype.Status = normalizeSubtypeStatus(subtype.Status)
		cloned.Subtypes[index] = subtype
	}
	if cardType.PropertyDefinitions == nil {
		cloned.PropertyDefinitions = []CardPropertyDefinition{}
	}
	cloned.PropertyDefinitions = make([]CardPropertyDefinition, len(cardType.PropertyDefinitions))
	for index, definition := range cardType.PropertyDefinitions {
		cloned.PropertyDefinitions[index] = definition
		if definition.Options != nil {
			cloned.PropertyDefinitions[index].Options = append([]string(nil), definition.Options...)
		}
	}
	return cloned
}

func normalizeCardTemplate(template CardTemplate) CardTemplate {
	if template.PropertyValues == nil {
		template.PropertyValues = map[string]any{}
	}
	if template.ContentBlocks == nil {
		template.ContentBlocks = []ContentBlock{}
	}
	if template.Status == "" {
		template.Status = CardTemplateStatusActive
	}
	return template
}

func cloneCardTemplate(template CardTemplate) CardTemplate {
	template = normalizeCardTemplate(template)
	cloned := template
	cloned.SourceSystemTemplateID = cloneStringPtr(template.SourceSystemTemplateID)
	cloned.SourceSystemTemplateVersion = cloneIntPtr(template.SourceSystemTemplateVersion)
	cloned.TypeID = cloneStringPtr(template.TypeID)
	cloned.SubtypeID = cloneStringPtr(template.SubtypeID)
	cloned.PropertyValues = cloneProperties(template.PropertyValues)
	cloned.ContentBlocks = cloneContentBlocks(template.ContentBlocks)
	return cloned
}

func cloneSystemCardTemplate(template SystemCardTemplate) SystemCardTemplate {
	cloned := template
	cloned.TypeKey = cloneStringPtr(template.TypeKey)
	cloned.SubtypeKey = cloneStringPtr(template.SubtypeKey)
	if template.PropertyValues == nil {
		cloned.PropertyValues = map[string]any{}
	} else {
		cloned.PropertyValues = cloneProperties(template.PropertyValues)
	}
	if template.ContentBlocks == nil {
		cloned.ContentBlocks = []ContentBlock{}
	} else {
		cloned.ContentBlocks = cloneContentBlocks(template.ContentBlocks)
	}
	return cloned
}

func cloneAudit(entry AuditEntry) AuditEntry {
	cloned := entry
	cloned.ChangedFields = append([]string(nil), entry.ChangedFields...)
	return cloned
}
