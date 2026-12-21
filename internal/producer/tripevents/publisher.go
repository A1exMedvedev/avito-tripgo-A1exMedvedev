package tripevents

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const (
	resultOK    = "ok"
	resultError = "error"

	contentTypeJSON = "application/json"
)

type Publisher struct {
	producer producer
	topic    string
	metrics  metrics
}

func NewPublisher(p producer, topic string, m metrics) *Publisher {
	return &Publisher{producer: p, topic: topic, metrics: m}
}

func (p *Publisher) Publish(ctx context.Context, events []model.OutboxEvent) []error {
	messages := make([]model.Message, 0, len(events))
	for _, e := range events {
		messages = append(messages, p.message(e))
	}

	errs := p.producer.PublishBatch(ctx, messages)

	for i, err := range errs {
		result := resultOK
		if err != nil {
			result = resultError
		}

		p.metrics.EventPublished(ctx, events[i].EventType, result)
	}

	return errs
}

func (p *Publisher) message(e model.OutboxEvent) model.Message {
	return model.Message{
		Topic: p.topic,
		Key:   []byte(e.AggregateID.String()),
		Value: e.Payload,
		Headers: []model.Header{
			{Key: "event_type", Value: []byte(e.EventType)},
			{Key: "event_id", Value: []byte(e.ID.String())},
			{Key: "content-type", Value: []byte(contentTypeJSON)},
		},
	}
}
