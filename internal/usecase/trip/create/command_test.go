package create_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	"github.com/ArtemST2006/AvitoLab/internal/usecase/trip/create"
)

func TestExecuteCommand(t *testing.T) {
	commitErr := errors.New("commit failed")
	for _, test := range []struct {
		name        string
		processed   bool
		recorded    bool
		commitErr   error
		isDuplicate bool
	}{
		{name: "new command", recorded: true},
		{name: "already processed", processed: true, isDuplicate: true},
		{name: "concurrent duplicate rolls back", isDuplicate: true},
		{name: "commit failed", recorded: true, commitErr: commitErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			metrics := NewMocktripMetrics(gomock.NewController(t))
			commandID := uuid.New()
			txCtx, cancel := context.WithCancel(f.ctx)
			defer cancel()

			committed := false
			tx := f.tx.EXPECT().Do(f.ctx, gomock.Any()).DoAndReturn(
				func(_ context.Context, fn func(context.Context) error) error {
					err := fn(txCtx)
					if test.isDuplicate {
						require.Error(t, err, "duplicate must leave the transaction without committing")
						return err
					}
					require.NoError(t, err)
					committed = test.commitErr == nil
					return test.commitErr
				},
			)
			lookup := f.trips.EXPECT().HasProcessedCommand(txCtx, commandID).After(tx).Return(test.processed, nil)
			if !test.processed {
				var saved trip.State
				insert := f.trips.EXPECT().Insert(txCtx, gomock.Any()).After(lookup).
					DoAndReturn(func(_ context.Context, entity *trip.Trip) error {
						saved = entity.Snapshot()
						require.Equal(t, f.input.Data.DriverID, saved.DriverID)
						return nil
					})
				history := f.trips.EXPECT().AppendStatus(txCtx, gomock.Any(), nil, trip.StatusActive, gomock.Any()).After(insert).
					DoAndReturn(func(_ context.Context, tripID uuid.UUID, _ *trip.Status, _ trip.Status, _ time.Time) error {
						require.Equal(t, saved.ID, tripID)
						return nil
					})
				f.trips.EXPECT().RecordProcessedCommand(txCtx, commandID, gomock.Any()).After(history).
					DoAndReturn(func(_ context.Context, _, tripID uuid.UUID) (bool, error) {
						require.Equal(t, saved.ID, tripID)
						return test.recorded, nil
					})
			}
			if !test.isDuplicate && test.commitErr == nil {
				metrics.EXPECT().Created(f.ctx).Do(func(context.Context) {
					require.True(t, committed)
				})
			}

			duplicate, err := create.New(f.trips, f.keys, f.tx, metrics).ExecuteCommand(f.ctx, commandID, f.input.Data)
			require.ErrorIs(t, err, test.commitErr)
			require.Equal(t, test.isDuplicate, duplicate)
		})
	}
}

func TestExecuteCommandDistinguishesBusyDriverFromDuplicate(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		f := newFixture(t)
		commandID := uuid.New()
		txCtx, cancel := context.WithCancel(f.ctx)
		f.tx.EXPECT().Do(f.ctx, gomock.Any()).DoAndReturn(
			func(_ context.Context, fn func(context.Context) error) error { return fn(txCtx) },
		)
		gomock.InOrder(
			f.trips.EXPECT().HasProcessedCommand(txCtx, commandID).Return(false, nil),
			f.trips.EXPECT().Insert(txCtx, gomock.Any()).Return(trip.ErrDriverBusy),
			f.trips.EXPECT().HasProcessedCommand(f.ctx, commandID).Return(recorded, nil),
		)

		duplicate, err := create.New(f.trips, f.keys, f.tx).ExecuteCommand(f.ctx, commandID, f.input.Data)
		cancel()
		require.Equal(t, recorded, duplicate)
		if recorded {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, trip.ErrDriverBusy)
		}
	}
}
