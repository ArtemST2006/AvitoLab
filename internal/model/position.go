package model

import (
	"time"

	"github.com/google/uuid"
)

// SavePositionInput contains the trip and coordinates reported by a driver.
type SavePositionInput struct {
	TripID      uuid.UUID
	Coordinates Coordinates
	RecordedAt  time.Time
}

// Position is a saved point on a trip's route.
type Position struct {
	ID          int64
	TripID      uuid.UUID
	Coordinates Coordinates
	RecordedAt  time.Time
}
