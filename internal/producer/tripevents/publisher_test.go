package tripevents_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/producer/tripevents"
)

const topic = "trip.events.v1"

type mocks struct {
	producer *Mockproducer
	metrics  *Mockmetrics
}

func TestPublisher_Publish(t *testing.T) {
	events := []model.OutboxEvent{
		{ID: uuid.New(), AggregateID: uuid.New(), EventType: tripevents.EventTypeTripCompleted, Payload: []byte(`{"price":1}`)},
		{ID: uuid.New(), AggregateID: uuid.New(), EventType: tripevents.EventTypeTripCompleted, Payload: []byte(`{"price":2}`)},
	}

	messages := make([]model.Message, 0, len(events))
	for _, e := range events {
		messages = append(messages, model.Message{
			Topic: topic,
			Key:   []byte(e.AggregateID.String()),
			Value: e.Payload,
			Headers: []model.Header{
				{Key: "event_type", Value: []byte(tripevents.EventTypeTripCompleted)},
				{Key: "event_id", Value: []byte(e.ID.String())},
				{Key: "content-type", Value: []byte("application/json")},
			},
		})
	}

	tests := []struct {
		name  string
		setup func(m mocks)
		want  []error
	}{
		{
			name: "успех, ключ trip_id и заголовки по контракту",
			setup: func(m mocks) {
				m.producer.EXPECT().PublishBatch(gomock.Any(), messages).Return([]error{nil, nil})
				m.metrics.EXPECT().EventPublished(gomock.Any(), tripevents.EventTypeTripCompleted, "ok").Times(2)
			},
			want: []error{nil, nil},
		},
		{
			name: "ошибка одного события не задевает второе",
			setup: func(m mocks) {
				m.producer.EXPECT().PublishBatch(gomock.Any(), messages).Return([]error{assert.AnError, nil})
				m.metrics.EXPECT().EventPublished(gomock.Any(), tripevents.EventTypeTripCompleted, "error")
				m.metrics.EXPECT().EventPublished(gomock.Any(), tripevents.EventTypeTripCompleted, "ok")
			},
			want: []error{assert.AnError, nil},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			m := mocks{producer: NewMockproducer(ctrl), metrics: NewMockmetrics(ctrl)}
			tt.setup(m)

			got := tripevents.NewPublisher(m.producer, topic, m.metrics).Publish(context.Background(), events)

			assert.Equal(t, tt.want, got)
		})
	}
}
