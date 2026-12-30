package trip

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// HasProcessedCommand reports whether the command was already processed.
func (r *Repository) HasProcessedCommand(ctx context.Context, commandID uuid.UUID) (bool, error) {
	query, args, err := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Select("command_id").
		From("processed_commands").Where(squirrel.Eq{"command_id": commandID}).
		ToSql()
	if err != nil {
		return false, fmt.Errorf("build select processed command: %w", err)
	}

	var storedID uuid.UUID
	err = r.db(ctx).QueryRow(ctx, query, args...).Scan(&storedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("select processed command: %w", err)
	}
	return true, nil
}

// RecordProcessedCommand returns true if the command was recorded.
func (r *Repository) RecordProcessedCommand(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	query, args, err := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Insert("processed_commands").
		Columns("command_id", "trip_id").Values(commandID, tripID).
		Suffix("ON CONFLICT (command_id) DO NOTHING").ToSql()
	if err != nil {
		return false, fmt.Errorf("build insert processed command: %w", err)
	}

	tag, err := r.db(ctx).Exec(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("insert processed command: %w", err)
	}
	return tag.RowsAffected() != 0, nil
}
