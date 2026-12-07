package list_test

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
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/position/list"
)

type mocks struct {
	usecase *Mockusecase
	log     *Mocklogger
}

func TestHandler_Handle(t *testing.T) {
	tripID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	recordedAt := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	route := []trip.Position{
		{ID: 1, TripID: tripID, Point: trip.Point{Latitude: 59.93, Longitude: 30.33}, RecordedAt: recordedAt},
		{ID: 2, TripID: tripID, Point: trip.Point{Latitude: 59.94, Longitude: 30.34}, RecordedAt: recordedAt.Add(5 * time.Second)},
	}
	req := &tripv1.ListPositionsRequest{TripId: tripID.String()}

	tests := []struct {
		name     string
		req      *tripv1.ListPositionsRequest
		setup    func(m mocks)
		want     *tripv1.ListPositionsResponse
		wantCode codes.Code
	}{
		{
			name: "успех, маршрут в том порядке, что отдал usecase",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(route, nil)
			},
			want: &tripv1.ListPositionsResponse{Positions: []*tripv1.Position{
				{Id: 1, TripId: tripID.String(), Coordinates: &tripv1.Coordinates{Latitude: 59.93, Longitude: 30.33}, RecordedAt: timestamppb.New(recordedAt)},
				{Id: 2, TripId: tripID.String(), Coordinates: &tripv1.Coordinates{Latitude: 59.94, Longitude: 30.34}, RecordedAt: timestamppb.New(recordedAt.Add(5 * time.Second))},
			}},
			wantCode: codes.OK,
		},
		{
			name: "успех, точек нет",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return([]trip.Position{}, nil)
			},
			want:     &tripv1.ListPositionsResponse{},
			wantCode: codes.OK,
		},
		{
			name:     "пустой trip_id → INVALID_ARGUMENT, usecase не вызывается",
			req:      &tripv1.ListPositionsRequest{},
			setup:    func(mocks) {},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "поездка не найдена → NOT_FOUND",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(nil, trip.ErrTripNotFound)
			},
			wantCode: codes.NotFound,
		},
		{
			name: "ошибка репозитория → INTERNAL без деталей, ошибка в логе",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), tripID).Return(nil, assert.AnError)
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

			got, err := list.New(m.usecase, m.log).Handle(context.Background(), tt.req)

			assert.Equal(t, tt.wantCode, status.Code(err))
			assert.NotContains(t, status.Convert(err).Message(), assert.AnError.Error())
			assert.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}
