package request

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	tripv1 "github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/generated/trip/v1"
)

const (
	msgRequired = "must not be empty"
	msgUUID     = "must be a valid UUID"
	msgTime     = "must be a valid timestamp"
)

type Fields struct {
	errs []trip.FieldError
}

func (f *Fields) UUID(field, value string) uuid.UUID {
	if value == "" {
		f.add(field, msgRequired)
		return uuid.Nil
	}

	id, err := uuid.Parse(value)
	if err != nil {
		f.add(field, msgUUID)
		return uuid.Nil
	}

	return id
}

func (f *Fields) Point(field string, c *tripv1.Coordinates) trip.Point {
	if c == nil {
		f.add(field, msgRequired)
		return trip.Point{}
	}

	return trip.Point{Latitude: c.GetLatitude(), Longitude: c.GetLongitude()}
}

func (f *Fields) Time(field string, ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		f.add(field, msgRequired)
		return time.Time{}
	}

	if err := ts.CheckValid(); err != nil {
		f.add(field, msgTime)
		return time.Time{}
	}

	return ts.AsTime()
}

func (f *Fields) Err() error {
	if len(f.errs) == 0 {
		return nil
	}

	return &trip.ValidationError{Fields: f.errs}
}

func (f *Fields) add(field, message string) {
	f.errs = append(f.errs, trip.FieldError{Field: field, Message: message})
}
