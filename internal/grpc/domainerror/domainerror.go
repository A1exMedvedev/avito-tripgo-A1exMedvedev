package domainerror

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
)

const internalMessage = "internal error"

func Status(err error) *status.Status {
	if validationErr, ok := errors.AsType[*trip.ValidationError](err); ok {
		return status.New(codes.InvalidArgument, validationErr.Error())
	}

	switch {
	case errors.Is(err, trip.ErrTripNotFound):
		return status.New(codes.NotFound, trip.ErrTripNotFound.Error())
	case errors.Is(err, trip.ErrTripCompleted):
		return status.New(codes.FailedPrecondition, trip.ErrTripCompleted.Error())
	case errors.Is(err, trip.ErrDriverBusy):
		return status.New(codes.AlreadyExists, trip.ErrDriverBusy.Error())
	default:
		return status.New(codes.Internal, internalMessage)
	}
}

func Error(ctx context.Context, log logger, err error) error {
	st := Status(err)

	if st.Code() == codes.Internal {
		log.ErrorContext(ctx, "request failed", slog.Any("error", err))
		trace.SpanFromContext(ctx).RecordError(err)
	}

	return st.Err()
}
