package response_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/response"
)

func TestTrip(t *testing.T) {
	id := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	userID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	driverID := uuid.MustParse("00000000-0000-4000-8000-000000000003")
	startedAt := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	finishedAt := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	lastPositionAt := time.Date(2026, 8, 24, 12, 17, 30, 0, time.UTC)

	base := trip.Trip{
		ID:        id,
		UserID:    userID,
		DriverID:  driverID,
		Start:     trip.Point{Latitude: 59.9398, Longitude: 30.3146},
		End:       trip.Point{Latitude: 59.9290, Longitude: 30.3626},
		Price:     1450,
		StartedAt: startedAt,
	}

	want := func(status tripv1.TripStatus, finished, lastPosition *timestamppb.Timestamp) *tripv1.Trip {
		return &tripv1.Trip{
			Id:             id.String(),
			UserId:         userID.String(),
			DriverId:       driverID.String(),
			StartPoint:     &tripv1.Coordinates{Latitude: 59.9398, Longitude: 30.3146},
			EndPoint:       &tripv1.Coordinates{Latitude: 59.9290, Longitude: 30.3626},
			Price:          1450,
			Status:         status,
			StartedAt:      timestamppb.New(startedAt),
			FinishedAt:     finished,
			LastPositionAt: lastPosition,
		}
	}

	tests := []struct {
		name   string
		modify func(t *trip.Trip)
		want   *tripv1.Trip
	}{
		{
			name:   "активная поездка, nil-времена остаются nil",
			modify: func(t *trip.Trip) { t.Status = trip.StatusActive },
			want:   want(tripv1.TripStatus_TRIP_STATUS_ACTIVE, nil, nil),
		},
		{
			name: "завершённая поездка, все времена заполнены",
			modify: func(t *trip.Trip) {
				t.Status = trip.StatusCompleted
				t.FinishedAt = &finishedAt
				t.LastPositionAt = &lastPositionAt
			},
			want: want(tripv1.TripStatus_TRIP_STATUS_COMPLETED, timestamppb.New(finishedAt), timestamppb.New(lastPositionAt)),
		},
		{
			name:   "неизвестный статус → UNSPECIFIED",
			modify: func(t *trip.Trip) { t.Status = "unknown" },
			want:   want(tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED, nil, nil),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			tt.modify(&in)

			got := response.Trip(in)

			assert.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}

func TestPositions(t *testing.T) {
	tripID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	first := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	second := time.Date(2026, 8, 24, 12, 0, 5, 0, time.UTC)

	tests := []struct {
		name string
		in   []trip.Position
		want *tripv1.ListPositionsResponse
	}{
		{
			name: "позиций нет, в ответе пустой список",
			in:   nil,
			want: &tripv1.ListPositionsResponse{Positions: []*tripv1.Position{}},
		},
		{
			name: "позиции маппятся в том же порядке",
			in: []trip.Position{
				{ID: 1, TripID: tripID, Point: trip.Point{Latitude: 59.93, Longitude: 30.33}, RecordedAt: first},
				{ID: 2, TripID: tripID, Point: trip.Point{Latitude: 59.94, Longitude: 30.34}, RecordedAt: second},
			},
			want: &tripv1.ListPositionsResponse{Positions: []*tripv1.Position{
				{Id: 1, TripId: tripID.String(), Coordinates: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.33}, RecordedAt: timestamppb.New(first)},
				{Id: 2, TripId: tripID.String(), Coordinates: &tripv1.Coordinates{Latitude: 59.94, Longitude: 30.34}, RecordedAt: timestamppb.New(second)},
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := response.Positions(tt.in)

			assert.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}
