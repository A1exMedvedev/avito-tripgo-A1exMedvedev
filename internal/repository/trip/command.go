package trip

import (
	"context"
	"errors"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const tableProcessedCommands = "processed_commands"

func (r *Repo) ClaimCommand(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	query, args, err := r.psql.Insert(tableProcessedCommands).
		Columns("command_id", "trip_id").
		Values(commandID, tripID).
		Suffix("ON CONFLICT (command_id) DO NOTHING RETURNING command_id").
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build claim command: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	var id uuid.UUID

	err = r.querier.Querier(ctx).QueryRow(ctx, query, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("claim command: %w", err)
	}

	return true, nil
}

func (r *Repo) FetchCommandTripID(ctx context.Context, commandID uuid.UUID) (uuid.UUID, error) {
	query, args, err := r.psql.Select("trip_id").
		From(tableProcessedCommands).
		Where(sq.Eq{"command_id": commandID}).
		ToSql()
	if err != nil {
		return uuid.Nil, fmt.Errorf("build select command: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	var tripID uuid.UUID

	if err := r.querier.Querier(ctx).QueryRow(ctx, query, args...).Scan(&tripID); err != nil {
		return uuid.Nil, fmt.Errorf("select command: %w", err)
	}

	return tripID, nil
}
