package tripcommands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/domain/trip"
	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const (
	ResultOK        = "ok"
	ResultDuplicate = "duplicate"
	ResultDLQ       = "dlq"

	ReasonInvalidMessage   = "invalid_message"
	ReasonDriverBusy       = "driver_busy"
	ReasonProcessingFailed = "processing_failed"
)

type Handler struct {
	usecase  usecase
	dlq      producer
	dlqTopic string
	metrics  metrics
	log      logger
	now      func() time.Time
}

func New(u usecase, dlq producer, dlqTopic string, m metrics, log logger, now func() time.Time) *Handler {
	return &Handler{usecase: u, dlq: dlq, dlqTopic: dlqTopic, metrics: m, log: log, now: now}
}

func (h *Handler) Handle(ctx context.Context, m model.Message) error {
	result, err := h.process(ctx, m)
	if err == nil {
		h.metrics.CommandConsumed(ctx, result)
		return nil
	}

	reason := reasonOf(err)

	if dlqErr := h.dlq.Publish(ctx, h.deadLetter(m, reason, err)); dlqErr != nil {
		return fmt.Errorf("send message to DLQ: %w", errors.Join(dlqErr, err))
	}

	h.metrics.CommandConsumed(ctx, ResultDLQ)
	h.log.ErrorContext(ctx, "command sent to DLQ",
		slog.String("topic", m.Topic),
		slog.Int("partition", int(m.Partition)),
		slog.Int64("offset", m.Offset),
		slog.String("reason", reason),
		slog.Any("error", err),
	)

	return nil
}

func (h *Handler) process(ctx context.Context, m model.Message) (string, error) {
	cmd, err := decode(m.Value)
	if err != nil {
		return "", err
	}

	if key, err := uuid.ParseBytes(m.Key); err != nil || key != cmd.DriverID {
		h.log.WarnContext(ctx, "command key does not match driver_id",
			slog.String("key", string(m.Key)),
			slog.String("driver_id", cmd.DriverID.String()),
			slog.String("command_id", cmd.CommandID.String()),
		)
	}

	res, err := h.usecase.Do(ctx, cmd.input())
	if err != nil {
		return "", err
	}

	if res.Replayed {
		h.log.InfoContext(ctx, "duplicate command skipped",
			slog.String("command_id", cmd.CommandID.String()),
			slog.String("trip_id", res.Trip.ID.String()),
		)

		return ResultDuplicate, nil
	}

	return ResultOK, nil
}

func (h *Handler) deadLetter(m model.Message, reason string, err error) model.Message {
	headers := make([]model.Header, 0, len(m.Headers)+6)
	headers = append(headers, m.Headers...)
	headers = append(headers,
		model.Header{Key: "dlq.reason", Value: []byte(reason)},
		model.Header{Key: "dlq.error", Value: []byte(err.Error())},
		model.Header{Key: "dlq.original_topic", Value: []byte(m.Topic)},
		model.Header{Key: "dlq.original_partition", Value: []byte(strconv.Itoa(int(m.Partition)))},
		model.Header{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(m.Offset, 10))},
		model.Header{Key: "dlq.occurred_at", Value: []byte(h.now().UTC().Format(time.RFC3339))},
	)

	return model.Message{Topic: h.dlqTopic, Key: m.Key, Value: m.Value, Headers: headers}
}

func reasonOf(err error) string {
	if _, ok := errors.AsType[*trip.ValidationError](err); ok || errors.Is(err, errInvalidMessage) {
		return ReasonInvalidMessage
	}

	if errors.Is(err, trip.ErrDriverBusy) {
		return ReasonDriverBusy
	}

	return ReasonProcessingFailed
}
