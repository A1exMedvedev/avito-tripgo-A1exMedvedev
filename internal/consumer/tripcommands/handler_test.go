package tripcommands_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/consumer/tripcommands"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const (
	commandsTopic = "trip.commands.v1"
	dlqTopic      = "trip.commands.v1.dlq"

	validCommand = `{
		"command_id": "3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73",
		"user_id": "5cb72c04-7650-45c9-a79b-bcdba0631e0c",
		"driver_id": "8860b315-ec86-42eb-a17c-7c163d721ff5",
		"start_point": {"latitude": 59.9398, "longitude": 30.3146},
		"end_point": {"latitude": 59.9290, "longitude": 30.3626},
		"price": 1450,
		"issued_at": "2026-08-24T12:00:00Z",
		"unknown_field": "ignored"
	}`
)

type mocks struct {
	usecase *Mockusecase
	dlq     *Mockproducer
	metrics *Mockmetrics
	log     *Mocklogger
}

func TestHandler_Handle(t *testing.T) {
	now := time.Date(2026, 8, 24, 12, 0, 1, 0, time.UTC)
	commandID := uuid.MustParse("3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73")
	driverID := uuid.MustParse("8860b315-ec86-42eb-a17c-7c163d721ff5")
	created := trip.Trip{ID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), DriverID: driverID}

	wantInput := model.CreateTripInput{
		Params: trip.Params{
			UserID:   uuid.MustParse("5cb72c04-7650-45c9-a79b-bcdba0631e0c"),
			DriverID: driverID,
			Start:    trip.Point{Latitude: 59.9398, Longitude: 30.3146},
			End:      trip.Point{Latitude: 59.9290, Longitude: 30.3626},
			Price:    1450,
		},
		CommandID: &commandID,
	}

	message := func(value string) model.Message {
		return model.Message{
			Topic:     commandsTopic,
			Partition: 2,
			Offset:    42,
			Key:       []byte(driverID.String()),
			Value:     []byte(value),
			Headers:   []model.Header{{Key: "content-type", Value: []byte("application/json")}},
		}
	}

	deadLetter := func(value, reason, errText string) model.Message {
		return model.Message{
			Topic: dlqTopic,
			Key:   []byte(driverID.String()),
			Value: []byte(value),
			Headers: []model.Header{
				{Key: "content-type", Value: []byte("application/json")},
				{Key: "dlq.reason", Value: []byte(reason)},
				{Key: "dlq.error", Value: []byte(errText)},
				{Key: "dlq.original_topic", Value: []byte(commandsTopic)},
				{Key: "dlq.original_partition", Value: []byte("2")},
				{Key: "dlq.original_offset", Value: []byte("42")},
				{Key: "dlq.occurred_at", Value: []byte("2026-08-24T12:00:01Z")},
			},
		}
	}

	sentToDLQ := func(m mocks, value, reason, errText string) {
		m.dlq.EXPECT().Publish(gomock.Any(), deadLetter(value, reason, errText)).Return(nil)
		m.metrics.EXPECT().CommandConsumed(gomock.Any(), "dlq")
		m.log.EXPECT().ErrorContext(gomock.Any(), "command sent to DLQ", gomock.Any())
	}

	tests := []struct {
		name    string
		in      model.Message
		setup   func(m mocks)
		wantErr assert.ErrorAssertionFunc
	}{
		{
			name: "успех, поездка создана по валидной команде, неизвестные поля игнорируются",
			in:   message(validCommand),
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), wantInput).Return(model.CreateTripResult{Trip: created}, nil)
				m.metrics.EXPECT().CommandConsumed(gomock.Any(), "ok")
			},
			wantErr: assert.NoError,
		},
		{
			name: "ключ не совпадает с driver_id — Warn в лог, команда обработана",
			in: func() model.Message {
				m := message(validCommand)
				m.Key = []byte("5cb72c04-7650-45c9-a79b-bcdba0631e0c")

				return m
			}(),
			setup: func(m mocks) {
				m.log.EXPECT().WarnContext(gomock.Any(), "command key does not match driver_id", gomock.Any())
				m.usecase.EXPECT().Do(gomock.Any(), wantInput).Return(model.CreateTripResult{Trip: created}, nil)
				m.metrics.EXPECT().CommandConsumed(gomock.Any(), "ok")
			},
			wantErr: assert.NoError,
		},
		{
			name: "повторная доставка того же command_id — duplicate, в DLQ не уходит",
			in:   message(validCommand),
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), wantInput).Return(model.CreateTripResult{Trip: created, Replayed: true}, nil)
				m.log.EXPECT().InfoContext(gomock.Any(), "duplicate command skipped", gomock.Any())
				m.metrics.EXPECT().CommandConsumed(gomock.Any(), "duplicate")
			},
			wantErr: assert.NoError,
		},
		{
			name: "битый JSON — в DLQ с заголовками, usecase не вызывается",
			in:   message(`{"command_id":`),
			setup: func(m mocks) {
				sentToDLQ(m, `{"command_id":`, "invalid_message", "invalid message: decode JSON: unexpected end of JSON input")
			},
			wantErr: assert.NoError,
		},
		{
			name: "невалидный UUID — в DLQ",
			in:   message(`{"command_id": "not-a-uuid"}`),
			setup: func(m mocks) {
				sentToDLQ(m, `{"command_id": "not-a-uuid"}`, "invalid_message", "invalid message: decode JSON: invalid UUID length: 10")
			},
			wantErr: assert.NoError,
		},
		{
			name: "нет обязательных полей — в DLQ",
			in:   message(`{"command_id": "3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73", "start_point": {"latitude": 1}}`),
			setup: func(m mocks) {
				sentToDLQ(m, `{"command_id": "3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73", "start_point": {"latitude": 1}}`, "invalid_message",
					"invalid message: required fields are missing: user_id, driver_id, start_point.longitude, end_point, price, issued_at")
			},
			wantErr: assert.NoError,
		},
		{
			name: "доменная валидация не прошла — в DLQ",
			in:   message(validCommand),
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), wantInput).Return(model.CreateTripResult{}, &trip.ValidationError{
					Fields: []trip.FieldError{{Field: "price", Message: "must be >= 0"}},
				})
				sentToDLQ(m, validCommand, "invalid_message", "price: must be >= 0")
			},
			wantErr: assert.NoError,
		},
		{
			name: "новая команда, но водитель занят — в DLQ",
			in:   message(validCommand),
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), wantInput).Return(model.CreateTripResult{}, trip.ErrDriverBusy)
				sentToDLQ(m, validCommand, "driver_busy", trip.ErrDriverBusy.Error())
			},
			wantErr: assert.NoError,
		},
		{
			name: "ошибка бд — в DLQ, ретраев нет",
			in:   message(validCommand),
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), wantInput).Return(model.CreateTripResult{}, assert.AnError)
				sentToDLQ(m, validCommand, "processing_failed", assert.AnError.Error())
			},
			wantErr: assert.NoError,
		},
		{
			name: "в DLQ записать не удалось — ошибка возвращается",
			in:   message(`{"command_id":`),
			setup: func(m mocks) {
				m.dlq.EXPECT().Publish(gomock.Any(), gomock.Any()).Return(assert.AnError)
			},
			wantErr: func(t assert.TestingT, err error, msgAndArgs ...any) bool {
				return assert.ErrorIs(t, err, assert.AnError, msgAndArgs...)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			m := mocks{
				usecase: NewMockusecase(ctrl),
				dlq:     NewMockproducer(ctrl),
				metrics: NewMockmetrics(ctrl),
				log:     NewMocklogger(ctrl),
			}
			tt.setup(m)

			h := tripcommands.New(m.usecase, m.dlq, dlqTopic, m.metrics, m.log, func() time.Time { return now })

			tt.wantErr(t, h.Handle(context.Background(), tt.in))
		})
	}
}
