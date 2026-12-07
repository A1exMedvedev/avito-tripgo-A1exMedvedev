package request_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/request"
)

const msgRequired = "must not be empty"

func TestFields(t *testing.T) {
	id := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	recordedAt := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		parse      func(f *request.Fields) any
		want       any
		wantFields []trip.FieldError
	}{
		{
			name:  "uuid",
			parse: func(f *request.Fields) any { return f.UUID("trip_id", id.String()) },
			want:  id,
		},
		{
			name:       "пустой uuid",
			parse:      func(f *request.Fields) any { return f.UUID("trip_id", "") },
			want:       uuid.Nil,
			wantFields: []trip.FieldError{{Field: "trip_id", Message: msgRequired}},
		},
		{
			name:       "невалидный uuid",
			parse:      func(f *request.Fields) any { return f.UUID("trip_id", "abc") },
			want:       uuid.Nil,
			wantFields: []trip.FieldError{{Field: "trip_id", Message: "must be a valid UUID"}},
		},
		{
			name: "координаты",
			parse: func(f *request.Fields) any {
				return f.Point("coordinates", &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.33})
			},
			want: trip.Point{Latitude: 59.93, Longitude: 30.33},
		},
		{
			name:       "nil-координаты",
			parse:      func(f *request.Fields) any { return f.Point("coordinates", nil) },
			want:       trip.Point{},
			wantFields: []trip.FieldError{{Field: "coordinates", Message: msgRequired}},
		},
		{
			name:  "время",
			parse: func(f *request.Fields) any { return f.Time("recorded_at", timestamppb.New(recordedAt)) },
			want:  recordedAt,
		},
		{
			name:  "нулевое время Unix допустимо",
			parse: func(f *request.Fields) any { return f.Time("recorded_at", &timestamppb.Timestamp{}) },
			want:  time.Unix(0, 0).UTC(),
		},
		{
			name:       "nil-время",
			parse:      func(f *request.Fields) any { return f.Time("recorded_at", nil) },
			want:       time.Time{},
			wantFields: []trip.FieldError{{Field: "recorded_at", Message: msgRequired}},
		},
		{
			name:       "время вне диапазона Timestamp",
			parse:      func(f *request.Fields) any { return f.Time("recorded_at", &timestamppb.Timestamp{Nanos: -1}) },
			want:       time.Time{},
			wantFields: []trip.FieldError{{Field: "recorded_at", Message: "must be a valid timestamp"}},
		},
		{
			name: "ошибки по нескольким полям собираются вместе",
			parse: func(f *request.Fields) any {
				f.UUID("user_id", "")
				return f.Point("start_point", nil)
			},
			want: trip.Point{},
			wantFields: []trip.FieldError{
				{Field: "user_id", Message: msgRequired},
				{Field: "start_point", Message: msgRequired},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var f request.Fields

			got := tt.parse(&f)
			err := f.Err()

			assert.Equal(t, tt.want, got)

			if tt.wantFields == nil {
				assert.NoError(t, err)
				return
			}

			var validationErr *trip.ValidationError
			if assert.ErrorAs(t, err, &validationErr) {
				assert.Equal(t, tt.wantFields, validationErr.Fields)
			}
		})
	}
}
