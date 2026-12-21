package create_test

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
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/trip/create"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type mocks struct {
	usecase *Mockusecase
	log     *Mocklogger
}

func TestHandler_Handle(t *testing.T) {
	tripID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	userID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	driverID := uuid.MustParse("00000000-0000-4000-8000-000000000003")
	startedAt := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)

	req := &tripv1.CreateTripRequest{
		UserId:     userID.String(),
		DriverId:   driverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.9398, Longitude: 30.3146},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.9290, Longitude: 30.3626},
		Price:      1450,
	}
	in := model.CreateTripInput{Params: trip.Params{
		UserID:   userID,
		DriverID: driverID,
		Start:    trip.Point{Latitude: 59.9398, Longitude: 30.3146},
		End:      trip.Point{Latitude: 59.9290, Longitude: 30.3626},
		Price:    1450,
	}}
	created := trip.Trip{
		ID:        tripID,
		UserID:    userID,
		DriverID:  driverID,
		Start:     in.Params.Start,
		End:       in.Params.End,
		Price:     1450,
		Status:    trip.StatusActive,
		StartedAt: startedAt,
	}

	tests := []struct {
		name     string
		req      *tripv1.CreateTripRequest
		setup    func(m mocks)
		want     *tripv1.Trip
		wantCode codes.Code
	}{
		{
			name: "успех",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(model.CreateTripResult{Trip: created}, nil)
			},
			want: &tripv1.Trip{
				Id:         tripID.String(),
				UserId:     userID.String(),
				DriverId:   driverID.String(),
				StartPoint: req.StartPoint,
				EndPoint:   req.EndPoint,
				Price:      1450,
				Status:     tripv1.TripStatus_TRIP_STATUS_ACTIVE,
				StartedAt:  timestamppb.New(startedAt),
			},
			wantCode: codes.OK,
		},
		{
			name:     "невалидный uuid и нет координат → INVALID_ARGUMENT, usecase не вызывается",
			req:      &tripv1.CreateTripRequest{UserId: "abc", DriverId: driverID.String(), Price: 1},
			setup:    func(mocks) {},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "доменная валидация → INVALID_ARGUMENT",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(model.CreateTripResult{}, &trip.ValidationError{
					Fields: []trip.FieldError{{Field: "price", Message: "must be >= 0"}},
				})
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "водитель занят → ALREADY_EXISTS",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(model.CreateTripResult{}, trip.ErrDriverBusy)
			},
			wantCode: codes.AlreadyExists,
		},
		{
			name: "ошибка репозитория → INTERNAL без деталей, ошибка в логе",
			req:  req,
			setup: func(m mocks) {
				m.usecase.EXPECT().Do(gomock.Any(), in).Return(model.CreateTripResult{}, assert.AnError)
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

			got, err := create.New(m.usecase, m.log).Handle(context.Background(), tt.req)

			assert.Equal(t, tt.wantCode, status.Code(err))
			assert.NotContains(t, status.Convert(err).Message(), assert.AnError.Error())
			assert.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}
