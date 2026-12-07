package server

import (
	"context"
	"log/slog"

	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
)

type (
	createHandler interface {
		Handle(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error)
	}

	getHandler interface {
		Handle(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error)
	}

	finishHandler interface {
		Handle(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error)
	}

	savePositionHandler interface {
		Handle(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error)
	}

	listPositionsHandler interface {
		Handle(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error)
	}

	logger interface {
		ErrorContext(ctx context.Context, msg string, args ...any)
		LogAttrs(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr)
	}
)
