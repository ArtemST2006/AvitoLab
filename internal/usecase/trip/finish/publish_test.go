package finish_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	"github.com/ArtemST2006/AvitoLab/internal/model"
	"github.com/ArtemST2006/AvitoLab/internal/usecase/trip/finish"
)

func TestPublishTripCompletedAfterCommit(t *testing.T) {
	for _, test := range []struct {
		name       string
		commitErr  error
		publishErr error
	}{
		{name: "published"},
		{name: "broker failed", publishErr: errors.New("broker unavailable")},
		{name: "commit failed", commitErr: errors.New("commit failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			publisher := NewMockcompletionPublisher(gomock.NewController(t))
			committed := false
			f.tx.EXPECT().Do(f.ctx, gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
				if err := fn(ctx); err != nil {
					return err
				}
				committed = test.commitErr == nil
				return test.commitErr
			})
			f.trips.EXPECT().GetForUpdate(f.ctx, f.id).Return(f.entity, nil)
			f.trips.EXPECT().Update(f.ctx, f.entity).Return(nil)
			f.trips.EXPECT().AppendStatus(f.ctx, f.id, gomock.Any(), trip.StatusCompleted, gomock.Any()).Return(nil)
			if test.commitErr == nil {
				publisher.EXPECT().PublishTripCompleted(f.ctx, gomock.Any()).
					DoAndReturn(func(_ context.Context, completed model.Trip) error {
						require.True(t, committed)
						require.Equal(t, model.FromDomain(f.entity), completed)
						return test.publishErr
					})
			}

			var logs bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&logs, nil))
			usecase := finish.WithEventPublishing(finish.New(f.trips, f.tx), publisher, log)
			completed, err := usecase.Execute(f.ctx, f.id)
			require.ErrorIs(t, err, test.commitErr)
			if test.commitErr == nil {
				require.Equal(t, model.FromDomain(f.entity), completed)
			}
			if test.publishErr != nil {
				require.Contains(t, logs.String(), `"level":"ERROR"`)
				require.Contains(t, logs.String(), test.publishErr.Error())
			} else {
				require.Empty(t, logs.String())
			}
		})
	}
}
