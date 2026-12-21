package save_test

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
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/position/save"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type mocks struct {
	usecase *Mockusecase
	log     *Mocklogger
}

func TestHandler_Handle(t *testing.T) {
	tripID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	recordedAt := time.Date(2026, 8, 24, 12, 0, 5, 0, time.UTC)
	point := trip.Point{Latitude: 59.93, Longitude: 30.33}

	req := &tripv1.AddPositionRequest{
		TripId:      tripID.String(),
		Coordinates: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.33},
		RecordedAt:  timestamppb.New(recordedAt),
	}
	in := model.SavePositionInput{TripID: tripID, Point: point, RecordedAt: recordedAt}
	saved := trip.Position{ID: 7, TripID: tripID, Point: point, RecordedAt: recordedAt}

	tests := []struct {
		name     string
		req      *tripv1.AddPositionRequest
		setup    func(m mocks)
		want     *tripv1.Position
		wantCode codes.Code
	}{
		{
			name: "успех",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(saved, nil)
			},
			want: &tripv1.Position{
				Id:          7,
				TripId:      tripID.String(),
				Coordinates: req.Coordinates,
				RecordedAt:  timestamppb.New(recordedAt),
			},
			wantCode: codes.OK,
		},
		{
			name:     "нет координат и recorded_at → INVALID_ARGUMENT, usecase не вызывается",
			req:      &tripv1.AddPositionRequest{TripId: tripID.String()},
			setup:    func(mocks) {},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "невалидный timestamp → INVALID_ARGUMENT",
			req: &tripv1.AddPositionRequest{
				TripId:      tripID.String(),
				Coordinates: req.Coordinates,
				RecordedAt:  &timestamppb.Timestamp{Nanos: -1},
			},
			setup:    func(mocks) {},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "координаты вне диапазона → INVALID_ARGUMENT",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(trip.Position{}, &trip.ValidationError{
					Fields: []trip.FieldError{{Field: "coordinates.latitude", Message: "must be <= 90"}},
				})
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "поездка не найдена → NOT_FOUND",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(trip.Position{}, trip.ErrTripNotFound)
			},
			wantCode: codes.NotFound,
		},
		{
			name: "поездка завершена → FAILED_PRECONDITION",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(trip.Position{}, trip.ErrTripCompleted)
			},
			wantCode: codes.FailedPrecondition,
		},
		{
			name: "ошибка репозитория → INTERNAL без деталей, ошибка в логе",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(trip.Position{}, assert.AnError)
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

			got, err := save.New(m.usecase, m.log).Handle(context.Background(), tt.req)

			assert.Equal(t, tt.wantCode, status.Code(err))
			assert.NotContains(t, status.Convert(err).Message(), assert.AnError.Error())
			assert.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}
