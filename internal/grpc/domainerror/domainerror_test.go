package domainerror_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/domainerror"
)

func TestStatus(t *testing.T) {
	validationErr := &trip.ValidationError{Fields: []trip.FieldError{{Field: "price", Message: "must be >= 0"}}}

	tests := []struct {
		name        string
		err         error
		wantCode    codes.Code
		wantMessage string
	}{
		{name: "validation", err: validationErr, wantCode: codes.InvalidArgument, wantMessage: "price: must be >= 0"},
		{name: "not found", err: trip.ErrTripNotFound, wantCode: codes.NotFound, wantMessage: trip.ErrTripNotFound.Error()},
		{name: "completed", err: trip.ErrTripCompleted, wantCode: codes.FailedPrecondition, wantMessage: trip.ErrTripCompleted.Error()},
		{name: "driver busy", err: trip.ErrDriverBusy, wantCode: codes.AlreadyExists, wantMessage: trip.ErrDriverBusy.Error()},
		{name: "wrapped domain error", err: fmt.Errorf("finish trip: %w", trip.ErrTripCompleted), wantCode: codes.FailedPrecondition, wantMessage: trip.ErrTripCompleted.Error()},
		{name: "wrapped validation error", err: fmt.Errorf("create trip: %w", validationErr), wantCode: codes.InvalidArgument, wantMessage: "price: must be >= 0"},
		{name: "unknown error hides details", err: errors.New(`insert trip: ERROR: relation "trips" does not exist`), wantCode: codes.Internal, wantMessage: "internal error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := domainerror.Status(tt.err)

			assert.Equal(t, tt.wantCode, st.Code())
			assert.Equal(t, tt.wantMessage, st.Message())
		})
	}
}

func TestError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		setup    func(log *Mocklogger)
		wantCode codes.Code
	}{
		{
			name:     "ошибка клиента не логируется",
			err:      trip.ErrTripNotFound,
			setup:    func(*Mocklogger) {},
			wantCode: codes.NotFound,
		},
		{
			name: "внутренняя ошибка только в логе",
			err:  assert.AnError,
			setup: func(log *Mocklogger) {
				log.EXPECT().ErrorContext(gomock.Any(), "request failed", gomock.Any())
			},
			wantCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := NewMocklogger(gomock.NewController(t))
			tt.setup(log)

			err := domainerror.Error(context.Background(), log, tt.err)

			assert.Equal(t, tt.wantCode, status.Code(err))
			assert.NotContains(t, status.Convert(err).Message(), assert.AnError.Error())
		})
	}
}
