package tripevents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const (
	EventTypeTripCompleted = "trip.completed"

	resultOK    = "ok"
	resultError = "error"

	contentTypeJSON = "application/json"
)

type tripCompletedEvent struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

type Publisher struct {
	producer producer
	topic    string
	metrics  metrics
	newID    func() (uuid.UUID, error)
	now      func() time.Time
}

func New(p producer, topic string, m metrics, newID func() (uuid.UUID, error), now func() time.Time) *Publisher {
	return &Publisher{producer: p, topic: topic, metrics: m, newID: newID, now: now}
}

func (p *Publisher) TripCompleted(ctx context.Context, t trip.Trip) error {
	err := p.publishTripCompleted(context.WithoutCancel(ctx), t)

	result := resultOK
	if err != nil {
		result = resultError
	}

	p.metrics.EventPublished(ctx, EventTypeTripCompleted, result)

	return err
}

func (p *Publisher) publishTripCompleted(ctx context.Context, t trip.Trip) error {
	if t.FinishedAt == nil {
		return fmt.Errorf("trip %s is not finished", t.ID)
	}

	eventID, err := p.newID()
	if err != nil {
		return fmt.Errorf("generate event id: %w", err)
	}

	body, err := json.Marshal(tripCompletedEvent{
		EventID:    eventID,
		EventType:  EventTypeTripCompleted,
		TripID:     t.ID,
		UserID:     t.UserID,
		DriverID:   t.DriverID,
		Price:      t.Price,
		StartedAt:  t.StartedAt.UTC(),
		FinishedAt: t.FinishedAt.UTC(),
		OccurredAt: p.now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("marshal trip completed event: %w", err)
	}

	return p.producer.Publish(ctx, model.Message{
		Topic: p.topic,
		Key:   []byte(t.ID.String()),
		Value: body,
		Headers: []model.Header{
			{Key: "event_type", Value: []byte(EventTypeTripCompleted)},
			{Key: "event_id", Value: []byte(eventID.String())},
			{Key: "content-type", Value: []byte(contentTypeJSON)},
		},
	})
}
