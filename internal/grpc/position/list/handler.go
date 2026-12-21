package list

import (
	"context"

	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/domainerror"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/request"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/grpc/response"
)

type Handler struct {
	usecase usecase
	log     logger
}

func New(u usecase, log logger) *Handler {
	return &Handler{usecase: u, log: log}
}

func (h *Handler) Handle(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	var f request.Fields

	tripID := f.UUID("trip_id", req.GetTripId())
	if err := f.Err(); err != nil {
		return nil, domainerror.Error(ctx, h.log, err)
	}

	positions, err := h.usecase.Do(ctx, tripID)
	if err != nil {
		return nil, domainerror.Error(ctx, h.log, err)
	}

	return response.Positions(positions), nil
}
