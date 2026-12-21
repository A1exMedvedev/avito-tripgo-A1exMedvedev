package response

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
)

func Trip(t trip.Trip) *tripv1.Trip {
	return &tripv1.Trip{
		Id:             t.ID.String(),
		UserId:         t.UserID.String(),
		DriverId:       t.DriverID.String(),
		StartPoint:     coordinates(t.Start),
		EndPoint:       coordinates(t.End),
		Price:          t.Price,
		Status:         status(t.Status),
		StartedAt:      timestamppb.New(t.StartedAt),
		FinishedAt:     optionalTimestamp(t.FinishedAt),
		LastPositionAt: optionalTimestamp(t.LastPositionAt),
	}
}

func status(s trip.Status) tripv1.TripStatus {
	switch s {
	case trip.StatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func coordinates(p trip.Point) *tripv1.Coordinates {
	return &tripv1.Coordinates{Latitude: p.Latitude, Longitude: p.Longitude}
}

func optionalTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}

	return timestamppb.New(*t)
}
