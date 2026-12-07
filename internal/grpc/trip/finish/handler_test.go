package finish_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/trip/finish"
)

type mocks struct {
	usecase *Mockusecase
	log     *Mocklogger
}

func TestHandler_Handle(t *testing.T) {
	tripID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	startedAt := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	finishedAt := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	found := trip.Trip{
		ID:         tripID,
		UserID:     uuid.MustParse("00000000-0000-4000-8000-000000000002"),
		DriverID:   uuid.MustParse("00000000-0000-4000-8000-000000000003"),
		Price:      1450,
		Status:     trip.StatusCompleted,
		StartedAt:  startedAt,
		FinishedAt: &finishedAt,
	}

	tests := []struct {
		name     string
		req      *tripv1.FinishTripRequest
		setup    func(m mocks)
		want     *tripv1.Trip
		wantCode codes.Code
	}{
		{
			name: "успех",
			req:  &tripv1.FinishTripRequest{TripId: tripID.String()},
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(found, nil)
			},
			want: &tripv1.Trip{
				Id:         tripID.String(),
				UserId:     found.UserID.String(),
				DriverId:   found.DriverID.String(),
				StartPoint: &tripv1.Coordinates{},
				EndPoint:   &tripv1.Coordinates{},
				Price:      1450,
				Status:     tripv1.TripStatus_TRIP_STATUS_COMPLETED,
				StartedAt:  timestamppb.New(startedAt),
				FinishedAt: timestamppb.New(finishedAt),
			},
			wantCode: codes.OK,
		},
		{
			name:     "невалидный trip_id → INVALID_ARGUMENT, usecase не вызывается",
			req:      &tripv1.FinishTripRequest{TripId: "abc"},
			setup:    func(mocks) {},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "поездка не найдена → NOT_FOUND",
			req:  &tripv1.FinishTripRequest{TripId: tripID.String()},
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(trip.Trip{}, trip.ErrTripNotFound)
			},
			wantCode: codes.NotFound,
		},
		{
			name: "поездка уже завершена → FAILED_PRECONDITION",
			req:  &tripv1.FinishTripRequest{TripId: tripID.String()},
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(trip.Trip{}, trip.ErrTripCompleted)
			},
			wantCode: codes.FailedPrecondition,
		},
		{
			name: "ошибка репозитория → INTERNAL без деталей, ошибка в логе",
			req:  &tripv1.FinishTripRequest{TripId: tripID.String()},
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(trip.Trip{}, assert.AnError)
				m.log.EXPECT().ErrorContext(gomock.Any(), "request failed", gomock.Any())
			},
			wantCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			m := mocks{usecase: NewMockusecase(ctrl), log: NewMocklogger(ctrl)}
			tt.setup(m)

			got, err := finish.New(m.usecase, m.log).Handle(context.Background(), tt.req)

			assert.Equal(t, tt.wantCode, status.Code(err))
			assert.NotContains(t, status.Convert(err).Message(), assert.AnError.Error())
			assert.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}
