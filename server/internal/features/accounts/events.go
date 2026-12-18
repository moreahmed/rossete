package accounts

import (
	"context"
	"encoding/json"
	"log"
)

// EventPublisher publishes account domain events after a transaction commits.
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
		logger.Printf("publish account event: %v", err)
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
