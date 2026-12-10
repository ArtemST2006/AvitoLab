package finish

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// PublishingUseCase publishes an event after the trip is committed.
type PublishingUseCase struct {
	finish    *UseCase
	publisher completionPublisher
	log       *slog.Logger
}

// WithEventPublishing adds event publication to the finish-trip use case.
func WithEventPublishing(
	finish *UseCase,
	publisher completionPublisher,
	log *slog.Logger,
) *PublishingUseCase {
	return &PublishingUseCase{finish: finish, publisher: publisher, log: log}
}

// Execute finishes a trip and attempts to publish its completion event.
func (u *PublishingUseCase) Execute(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	completed, err := u.finish.Execute(ctx, id)
	if err != nil {
		return completed, err
	}

	if err := u.publisher.PublishTripCompleted(ctx, completed); err != nil {
		u.log.ErrorContext(ctx, "publish trip.completed failed",
			slog.String("trip_id", id.String()),
			slog.Any("error", err),
		)
	}

	return completed, nil
}
