package cards

import (
	"context"
	"encoding/json"
	"log"
	"time"
)

// Event is a Card lifecycle domain event published after commit.
type Event struct {
	Type           string    `json:"type"`
	WorldID        string    `json:"worldId"`
	ActorID        string    `json:"actorId,omitempty"`
	CardID         string    `json:"cardId,omitempty"`
	CardTypeID     string    `json:"cardTypeId,omitempty"`
	CardTemplateID string    `json:"cardTemplateId,omitempty"`
	Version        int       `json:"version"`
	ChangedFields  []string  `json:"changedFields,omitempty"`
	CorrelationID  string    `json:"correlationId,omitempty"`
	OccurredAt     time.Time `json:"occurredAt"`
}

const (
	EventCardCreated          = "card.created"
	EventCardUpdated          = "card.updated"
	EventCardDeleted          = "card.deleted"
	EventCardTypeCreated      = "card_type.created"
	EventCardTypeUpdated      = "card_type.updated"
	EventCardTypeArchived     = "card_type.archived"
	EventCardTemplateCreated  = "card_template.created"
	EventCardTemplateUpdated  = "card_template.updated"
	EventCardTemplateArchived = "card_template.archived"
)

// EventPublisher publishes Card domain events after a transaction commits.
type EventPublisher interface {
	Publish(ctx context.Context, event Event)
}

// LogEventPublisher writes events as JSON log lines.
type LogEventPublisher struct {
	Logger *log.Logger
}

func (p *LogEventPublisher) Publish(_ context.Context, event Event) {
	logger := p.Logger
	if logger == nil {
		logger = log.Default()
	}
	payload, err := json.Marshal(event)
	if err != nil {
		logger.Printf("publish card event: %v", err)
		return
	}
	logger.Printf("domain_event %s", payload)
}

// RecordingPublisher captures published events; useful for tests.
type RecordingPublisher struct {
	Events []Event
}

func (p *RecordingPublisher) Publish(_ context.Context, event Event) {
	p.Events = append(p.Events, event)
}
