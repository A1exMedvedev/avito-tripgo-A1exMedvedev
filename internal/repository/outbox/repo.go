package outbox

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"

	"github.com/A1exMedvedev/avito-tripgo-A1exMedvedev/internal/model"
)

const (
	tableOutbox = "outbox_events"

	noEarlierPending = `NOT EXISTS (
		SELECT 1 FROM outbox_events p
		WHERE p.published_at IS NULL
			AND p.aggregate_type = e.aggregate_type
			AND p.aggregate_id = e.aggregate_id
			AND (p.created_at, p.id) < (e.created_at, e.id)
	)`
)

type Repo struct {
	querier      querierProvider
	psql         sq.StatementBuilderType
	queryTimeout time.Duration
}

func New(querier querierProvider, queryTimeout time.Duration) *Repo {
	return &Repo{
		querier:      querier,
		psql:         sq.StatementBuilder.PlaceholderFormat(sq.Dollar),
		queryTimeout: queryTimeout,
	}
}

func (r *Repo) Save(ctx context.Context, e model.OutboxEvent) error {
	return r.exec(ctx, "insert outbox event", r.psql.Insert(tableOutbox).
		Columns("id", "aggregate_type", "aggregate_id", "event_type", "payload", "created_at", "next_attempt_at").
		Values(e.ID, e.AggregateType, e.AggregateID, e.EventType, e.Payload, e.CreatedAt, e.CreatedAt))
}

func (r *Repo) LockPending(ctx context.Context, now time.Time, limit int) ([]model.OutboxEvent, error) {
	query, args, err := r.psql.
		Select("e.id", "e.aggregate_type", "e.aggregate_id", "e.event_type", "e.payload", "e.created_at", "e.attempts").
		From(tableOutbox+" e").
		Where("e.published_at IS NULL").
		Where(sq.LtOrEq{"e.next_attempt_at": now}).
		Where(noEarlierPending).
		OrderBy("e.next_attempt_at", "e.created_at").
		Suffix("LIMIT ? FOR UPDATE OF e SKIP LOCKED", limit).
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("build select pending outbox events: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	rows, err := r.querier.Querier(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("select pending outbox events: %w", err)
	}
	defer rows.Close()

	var events []model.OutboxEvent

	for rows.Next() {
		var e model.OutboxEvent
		if err := rows.Scan(&e.ID, &e.AggregateType, &e.AggregateID, &e.EventType, &e.Payload, &e.CreatedAt, &e.Attempts); err != nil {
			return nil, fmt.Errorf("scan outbox event: %w", err)
		}

		events = append(events, e)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read pending outbox events: %w", err)
	}

	return events, nil
}

func (r *Repo) MarkPublished(ctx context.Context, ids []uuid.UUID, at time.Time) error {
	return r.exec(ctx, "mark outbox events published", r.psql.Update(tableOutbox).
		Set("published_at", at).
		Set("attempts", sq.Expr("attempts + 1")).
		Set("last_error", nil).
		Where(sq.Eq{"id": ids}))
}

func (r *Repo) MarkFailed(ctx context.Context, id uuid.UUID, reason string, nextAttemptAt time.Time) error {
	return r.exec(ctx, "mark outbox event failed", r.psql.Update(tableOutbox).
		Set("attempts", sq.Expr("attempts + 1")).
		Set("last_error", reason).
		Set("next_attempt_at", nextAttemptAt).
		Where(sq.Eq{"id": id}))
}

func (r *Repo) CountPending(ctx context.Context) (int64, error) {
	var count int64

	err := r.scanPending(ctx, "count(*)", &count)

	return count, err
}

func (r *Repo) OldestPending(ctx context.Context) (*time.Time, error) {
	var oldest *time.Time

	err := r.scanPending(ctx, "min(created_at)", &oldest)

	return oldest, err
}

func (r *Repo) scanPending(ctx context.Context, aggregate string, dest any) error {
	query, args, err := r.psql.Select(aggregate).From(tableOutbox).Where("published_at IS NULL").ToSql()
	if err != nil {
		return fmt.Errorf("build select %s of pending outbox events: %w", aggregate, err)
	}

	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	if err := r.querier.Querier(ctx).QueryRow(ctx, query, args...).Scan(dest); err != nil {
		return fmt.Errorf("select %s of pending outbox events: %w", aggregate, err)
	}

	return nil
}

func (r *Repo) exec(ctx context.Context, action string, builder sq.Sqlizer) error {
	query, args, err := builder.ToSql()
	if err != nil {
		return fmt.Errorf("build %s: %w", action, err)
	}

	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	if _, err := r.querier.Querier(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}

	return nil
}
