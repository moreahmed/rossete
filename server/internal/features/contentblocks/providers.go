package contentblocks

import (
	"context"
	"encoding/json"
	"strings"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
)

// MediaAccess verifies that a media asset may be referenced by a content
// block. It must belong to the same active World and be visible to the caller.
type MediaAccess interface {
	ResolveContentMedia(ctx context.Context, actor accounts.Principal, worldID, mediaID string) (bool, error)
}

// CardAccess reuses ROS-004's active, World-scoped, permission-aware lookup.
type CardAccess interface {
	GetCard(ctx context.Context, actor accounts.Principal, worldID, cardID string) (cards.Card, *cards.ServiceError)
}

// ValidationContext carries the request context a provider needs to validate
// resource references and to compare an update against the existing payload.
type ValidationContext struct {
	Context      context.Context
	Actor        accounts.Principal
	WorldID      string
	PreviousData json.RawMessage
	Media        MediaAccess
	Cards        CardAccess
}

// Provider owns the stable type key, supported schema versions, and payload
// validation for one content-block type. Future specialized tool blocks
// register additional providers without changing the generic block service.
type Provider interface {
	Type() string
	SupportsVersion(version int) bool
	Validate(vc ValidationContext, schemaVersion int, data json.RawMessage) *ServiceError
}

// Registry maps stable block type keys to their registered providers.
type Registry struct {
	providers map[string]Provider
}

func NewRegistry(providers ...Provider) *Registry {
	registry := &Registry{providers: make(map[string]Provider)}
	for _, provider := range providers {
		registry.Register(provider)
	}
	return registry
}

func NewDefaultRegistry(media MediaAccess) *Registry {
	return NewRegistry(NewTextProvider(), NewMediaProvider(media))
}

func (r *Registry) Register(provider Provider) {
	if r == nil || provider == nil {
		return
	}
	key := strings.TrimSpace(provider.Type())
	if key == "" {
		return
	}
	if r.providers == nil {
		r.providers = make(map[string]Provider)
	}
	r.providers[key] = provider
}

func (r *Registry) Get(typeKey string) (Provider, bool) {
	if r == nil {
		return nil, false
	}
	provider, ok := r.providers[strings.TrimSpace(typeKey)]
	return provider, ok
}
