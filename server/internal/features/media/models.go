package media

import "time"

// Status represents the lifecycle state of a media asset.
type Status string

const (
	StatusActive  Status = "active"
	StatusDeleted Status = "deleted"
)

// Kind identifies the type of media asset. The gallery currently supports
// images only; the field exists so other kinds can be added later.
type Kind string

const KindImage Kind = "image"

const (
	ResourceTypeCard         = "card"
	ResourceTypeCardTemplate = "cardTemplate"
	UsageRoleCover           = "cover"
	UsageRoleContentBlock    = "contentBlock"
)

// MediaAsset is the canonical World-scoped media asset metadata returned by the API.
type MediaAsset struct {
	ID               string     `json:"id"`
	WorldID          string     `json:"worldId"`
	Name             string     `json:"name"`
	Tags             []string   `json:"tags"`
	Kind             Kind       `json:"kind"`
	MimeType         string     `json:"mimeType"`
	ByteSize         int64      `json:"byteSize"`
	Width            int        `json:"width"`
	Height           int        `json:"height"`
	OriginalFilename string     `json:"originalFilename"`
	Status           Status     `json:"status"`
	UsageCount       int        `json:"usageCount"`
	CreatedBy        string     `json:"createdBy"`
	UpdatedBy        string     `json:"updatedBy"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	DeletedAt        *time.Time `json:"deletedAt"`
	Version          int        `json:"version"`

	// Internal storage and integrity fields are never returned by the API.
	Sha256            string `json:"-"`
	ThumbnailSha256   string `json:"-"`
	StorageKey        string `json:"-"`
	ThumbnailKey      string `json:"-"`
	ThumbnailMimeType string `json:"-"`
}

// MediaUsage describes one reference to a media asset from a Card or template.
type MediaUsage struct {
	ResourceType string  `json:"resourceType"`
	ResourceID   string  `json:"resourceId"`
	ResourceName string  `json:"resourceName"`
	Role         string  `json:"role"`
	BlockID      *string `json:"blockId"`
}

// TagCount summarizes how many active assets use a tag.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Page is a cursor-paginated media asset list response.
type Page struct {
	Items      []MediaAsset `json:"items"`
	NextCursor *string      `json:"nextCursor"`
}

// TagList is the response for listing media tags.
type TagList struct {
	Items []TagCount `json:"items"`
}

// UsagePage is a cursor-paginated media usage response.
type UsagePage struct {
	Items      []MediaUsage `json:"items"`
	NextCursor *string      `json:"nextCursor"`
}

// Capabilities describes the media operations the caller may perform in a World.
type Capabilities struct {
	CanManage bool
}

// ListRequest is the query input for listing media assets.
type ListRequest struct {
	Query  string
	Tags   []string
	Usage  string
	Status string
	Cursor string
	Limit  int
}

// AssetListFilter is the repository-level media asset query.
type AssetListFilter struct {
	WorldID string
	Status  Status
	Query   string
	Tags    []string
}

// UpdateRequest is the merge-patch payload for PATCH media endpoints.
type UpdateRequest struct {
	Name    *string
	Tags    []string
	TagsSet bool
}

// UploadInput contains the streamed upload file and metadata collected by the handler.
type UploadInput struct {
	FilePath       string
	Filename       string
	Name           string
	NameSet        bool
	Tags           []string
	IdempotencyKey string
}

// AuditEntry captures one media mutation for the audit trail.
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

// UploadIdempotency records the outcome of an upload keyed by World, actor,
// and Idempotency-Key.
type UploadIdempotency struct {
	WorldID   string
	ActorID   string
	Key       string
	AssetID   string
	Sha256    string
	CreatedAt time.Time
}

// Event type constants map directly to audit actions accepted by the schema.
const (
	EventMediaUploaded = "media.uploaded"
	EventMediaUpdated  = "media.updated"
	EventMediaDeleted  = "media.deleted"
	EventMediaRestored = "media.restored"
)

func cloneAsset(asset MediaAsset) MediaAsset {
	clone := asset
	clone.Tags = append([]string{}, asset.Tags...)
	if asset.DeletedAt != nil {
		value := *asset.DeletedAt
		clone.DeletedAt = &value
	}
	return clone
}

func optionStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	normalized := normalizeID(*value)
	return &normalized
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}
