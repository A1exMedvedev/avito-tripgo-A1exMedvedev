package tripevents_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/producer/tripevents"
)

func TestRecorder_TripCompleted(t *testing.T) {
	eventID := uuid.MustParse("9f1d2c8e-4b3a-4c1f-8e2d-77c0b5a1e934")
	startedAt := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	finishedAt := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	occurredAt := time.Date(2026, 8, 24, 12, 18, 1, 0, time.UTC)

	completed := trip.Trip{
		ID:         uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111"),
		UserID:     uuid.MustParse("5cb72c04-7650-45c9-a79b-bcdba0631e0c"),
		DriverID:   uuid.MustParse("8860b315-ec86-42eb-a17c-7c163d721ff5"),
		Price:      1450,
		Status:     trip.StatusCompleted,
		StartedAt:  startedAt,
		FinishedAt: &finishedAt,
	}

	wantPayload := `{
		"event_id": "9f1d2c8e-4b3a-4c1f-8e2d-77c0b5a1e934",
		"event_type": "trip.completed",
		"trip_id": "1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111",
		"user_id": "5cb72c04-7650-45c9-a79b-bcdba0631e0c",
		"driver_id": "8860b315-ec86-42eb-a17c-7c163d721ff5",
		"price": 1450,
		"started_at": "2026-08-24T12:00:00Z",
		"finished_at": "2026-08-24T12:18:00Z",
		"occurred_at": "2026-08-24T12:18:01Z"
	}`

	tests := []struct {
		name    string
		in      trip.Trip
		setup   func(t *testing.T, o *Mockoutbox)
		wantErr assert.ErrorAssertionFunc
	}{
		{
			name: "успех, событие записано с телом по контракту",
			in:   completed,
			setup: func(t *testing.T, o *Mockoutbox) {
				o.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, e model.OutboxEvent) error {
					assert.JSONEq(t, wantPayload, string(e.Payload))

					e.Payload = nil
					assert.Equal(t, model.OutboxEvent{
						ID:            eventID,
						AggregateType: "trip",
						AggregateID:   completed.ID,
						EventType:     tripevents.EventTypeTripCompleted,
						CreatedAt:     occurredAt,
					}, e)

					return nil
				})
			},
			wantErr: assert.NoError,
		},
		{
			name: "ошибка записи возвращается, чтобы транзакция откатилась",
			in:   completed,
			setup: func(_ *testing.T, o *Mockoutbox) {
				o.EXPECT().Save(gomock.Any(), gomock.Any()).Return(assert.AnError)
			},
			wantErr: errorIs(assert.AnError),
		},
		{
			name:    "поездка без finished_at в outbox не пишется",
			in:      trip.Trip{ID: completed.ID, Status: trip.StatusActive, StartedAt: startedAt},
			setup:   func(*testing.T, *Mockoutbox) {},
			wantErr: assert.Error,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := NewMockoutbox(gomock.NewController(t))
			tt.setup(t, o)

			r := tripevents.NewRecorder(o,
				func() (uuid.UUID, error) { return eventID, nil },
				func() time.Time { return occurredAt },
			)

			tt.wantErr(t, r.TripCompleted(context.Background(), tt.in))
		})
	}
}

func errorIs(target error) assert.ErrorAssertionFunc {
	return func(t assert.TestingT, err error, msgAndArgs ...any) bool {
		return assert.ErrorIs(t, err, target, msgAndArgs...)
	}
}
