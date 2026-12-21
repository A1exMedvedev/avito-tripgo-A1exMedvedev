package save

import (
	"context"

	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/domainerror"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/request"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/response"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

type Handler struct {
	usecase usecase
	log     logger
}

func New(u usecase, log logger) *Handler {
	return &Handler{usecase: u, log: log}
}

func (h *Handler) Handle(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	in, err := toInput(req)
	if err != nil {
		return nil, domainerror.Error(ctx, h.log, err)
	}

	p, err := h.usecase.Do(ctx, in)
	if err != nil {
		return nil, domainerror.Error(ctx, h.log, err)
	}

	return response.Position(p), nil
}

func toInput(req *tripv1.AddPositionRequest) (model.SavePositionInput, error) {
	var f request.Fields

	in := model.SavePositionInput{
		TripID:     f.UUID("trip_id", req.GetTripId()),
		Point:      f.Point("coordinates", req.GetCoordinates()),
		RecordedAt: f.Time("recorded_at", req.GetRecordedAt()),
	}

	return in, f.Err()
}
