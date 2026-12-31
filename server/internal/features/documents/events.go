package documents

import (
	"context"
	"encoding/json"
	"log"
)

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
		logger.Printf("publish document event: %v", err)
		return
	}
	logger.Printf("domain_event %s", payload)
}
