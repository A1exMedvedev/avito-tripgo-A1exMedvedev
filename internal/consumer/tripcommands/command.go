package tripcommands

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

var errInvalidMessage = errors.New("invalid message")

type command struct {
	CommandID  uuid.UUID `json:"command_id"  validate:"required"`
	UserID     uuid.UUID `json:"user_id"     validate:"required"`
	DriverID   uuid.UUID `json:"driver_id"   validate:"required"`
	StartPoint *point    `json:"start_point" validate:"required"`
	EndPoint   *point    `json:"end_point"   validate:"required"`
	Price      *int64    `json:"price"       validate:"required"`
	IssuedAt   time.Time `json:"issued_at"   validate:"required"`
}

type point struct {
	Latitude  *float64 `json:"latitude"  validate:"required"`
	Longitude *float64 `json:"longitude" validate:"required"`
}

var validate = newValidator()

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		return name
	})

	return v
}

func decode(value []byte) (command, error) {
	var cmd command

	if err := json.Unmarshal(value, &cmd); err != nil {
		return command{}, fmt.Errorf("%w: decode JSON: %w", errInvalidMessage, err)
	}

	if err := validate.Struct(cmd); err != nil {
		fieldErrs, ok := errors.AsType[validator.ValidationErrors](err)
		if !ok {
			return command{}, fmt.Errorf("validate command: %w", err)
		}

		missing := make([]string, 0, len(fieldErrs))
		for _, fe := range fieldErrs {
			_, field, _ := strings.Cut(fe.Namespace(), ".")
			missing = append(missing, field)
		}

		return command{}, fmt.Errorf("%w: required fields are missing: %s", errInvalidMessage, strings.Join(missing, ", "))
	}

	return cmd, nil
}

func (c command) input() model.CreateTripInput {
	return model.CreateTripInput{
		Params: trip.Params{
			UserID:   c.UserID,
			DriverID: c.DriverID,
			Start:    trip.Point{Latitude: *c.StartPoint.Latitude, Longitude: *c.StartPoint.Longitude},
			End:      trip.Point{Latitude: *c.EndPoint.Latitude, Longitude: *c.EndPoint.Longitude},
			Price:    *c.Price,
		},
		CommandID: &c.CommandID,
	}
}
