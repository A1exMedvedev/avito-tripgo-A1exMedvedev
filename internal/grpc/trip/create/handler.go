package create

import (
	"context"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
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

func (h *Handler) Handle(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	in, err := toInput(req)
	if err != nil {
		return nil, domainerror.Error(ctx, h.log, err)
	}

	result, err := h.usecase.Do(ctx, in)
	if err != nil {
		return nil, domainerror.Error(ctx, h.log, err)
	}

	return response.Trip(result.Trip), nil
}

func toInput(req *tripv1.CreateTripRequest) (model.CreateTripInput, error) {
	var f request.Fields

	params := trip.Params{
		UserID:   f.UUID("user_id", req.GetUserId()),
		DriverID: f.UUID("driver_id", req.GetDriverId()),
		Start:    f.Point("start_point", req.GetStartPoint()),
		End:      f.Point("end_point", req.GetEndPoint()),
		Price:    req.GetPrice(),
	}

	return model.CreateTripInput{Params: params}, f.Err()
}
