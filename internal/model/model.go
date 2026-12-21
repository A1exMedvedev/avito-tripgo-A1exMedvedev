package model

import (
	"time"

	"github.com/google/uuid"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
)

type CreateTripInput struct {
	Params         trip.Params
	IdempotencyKey *uuid.UUID
	CommandID      *uuid.UUID
}

type CreateTripResult struct {
	Trip     trip.Trip
	Replayed bool
}

type StatusChange struct {
	TripID    uuid.UUID
	From      *trip.Status
	To        trip.Status
	Reason    string
	ChangedAt time.Time
}

type IdempotencyKey struct {
	Key         uuid.UUID
	RequestHash []byte
	TripID      uuid.UUID
	CreatedAt   time.Time
}

type SavePositionInput struct {
	TripID     uuid.UUID
	Point      trip.Point
	RecordedAt time.Time
}

type StaleTrip struct {
	ID         uuid.UUID
	DriverID   uuid.UUID
	LastSeenAt time.Time
}

type Message struct {
	Topic     string
	Partition int32
	Offset    int64
	Key       []byte
	Value     []byte
	Headers   []Header
}

type Header struct {
	Key   string
	Value []byte
}

type OutboxEvent struct {
	ID            uuid.UUID
	AggregateType string
	AggregateID   uuid.UUID
	EventType     string
	Payload       []byte
	CreatedAt     time.Time
	Attempts      int
}
