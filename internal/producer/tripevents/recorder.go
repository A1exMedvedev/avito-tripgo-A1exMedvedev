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

	aggregateTrip = "trip"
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

type Recorder struct {
	outbox outbox
	newID  func() (uuid.UUID, error)
	now    func() time.Time
}

func NewRecorder(o outbox, newID func() (uuid.UUID, error), now func() time.Time) *Recorder {
	return &Recorder{outbox: o, newID: newID, now: now}
}

func (r *Recorder) TripCompleted(ctx context.Context, t trip.Trip) error {
	if t.FinishedAt == nil {
		return fmt.Errorf("trip %s is not finished", t.ID)
	}

	eventID, err := r.newID()
	if err != nil {
		return fmt.Errorf("generate event id: %w", err)
	}

	occurredAt := r.now().UTC()

	payload, err := json.Marshal(tripCompletedEvent{
		EventID:    eventID,
		EventType:  EventTypeTripCompleted,
		TripID:     t.ID,
		UserID:     t.UserID,
		DriverID:   t.DriverID,
		Price:      t.Price,
		StartedAt:  t.StartedAt.UTC(),
		FinishedAt: t.FinishedAt.UTC(),
		OccurredAt: occurredAt,
	})
	if err != nil {
		return fmt.Errorf("marshal trip completed event: %w", err)
	}

	return r.outbox.Save(ctx, model.OutboxEvent{
		ID:            eventID,
		AggregateType: aggregateTrip,
		AggregateID:   t.ID,
		EventType:     EventTypeTripCompleted,
		Payload:       payload,
		CreatedAt:     occurredAt,
	})
}
