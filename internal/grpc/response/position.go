package response

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
)

func Position(p trip.Position) *tripv1.Position {
	return &tripv1.Position{
		Id:          p.ID,
		TripId:      p.TripID.String(),
		Coordinates: coordinates(p.Point),
		RecordedAt:  timestamppb.New(p.RecordedAt),
	}
}

func Positions(positions []trip.Position) *tripv1.ListPositionsResponse {
	out := make([]*tripv1.Position, 0, len(positions))
	for _, p := range positions {
		out = append(out, Position(p))
	}

	return &tripv1.ListPositionsResponse{Positions: out}
}
