package create

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

var errDuplicateCommand = errors.New("trip command already processed")

// ExecuteCommand creates a trip from a broker command and reports duplicate delivery.
func (u *UseCase) ExecuteCommand(ctx context.Context, commandID uuid.UUID, data model.TripData) (bool, error) {
	if commandID == uuid.Nil {
		return false, &trip.ValidationError{Field: "command_id", Reason: "must not be nil UUID"}
	}

	err := u.tx.Do(ctx, func(txCtx context.Context) error {
		processed, err := u.trips.HasProcessedCommand(txCtx, commandID)
		if err != nil {
			return err
		}
		if processed {
			return errDuplicateCommand
		}

		entity, err := newTrip(data, u.now().UTC())
		if err != nil {
			return err
		}
		if saveErr := u.saveTrip(txCtx, entity); saveErr != nil {
			return saveErr
		}

		recorded, err := u.trips.RecordProcessedCommand(txCtx, commandID, entity.Snapshot().ID)
		if err != nil {
			return err
		}
		if !recorded {
			// A concurrent transaction recorded the command. Roll back this trip.
			return errDuplicateCommand
		}
		return nil
	})

	switch {
	case errors.Is(err, errDuplicateCommand):
		return true, nil
	case errors.Is(err, trip.ErrDriverBusy):
		processed, lookupErr := u.trips.HasProcessedCommand(ctx, commandID)
		if lookupErr != nil {
			return false, lookupErr
		}
		if processed {
			return true, nil
		}
		return false, err
	case err != nil:
		return false, err
	}

	if u.metrics != nil {
		u.metrics.Created(ctx)
	}
	return false, nil
}
