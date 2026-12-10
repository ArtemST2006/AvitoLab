// Package tripcommands handles incoming trip commands.
package tripcommands

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// Handler decodes create-trip commands and calls the use case.
type Handler struct {
	usecase usecase
	timeout time.Duration
}

// New creates a command handler with a timeout for the use case.
func New(usecase usecase, timeout time.Duration) *Handler {
	return &Handler{usecase: usecase, timeout: timeout}
}

// Handle processes a command and reports whether it was already handled.
func (h *Handler) Handle(ctx context.Context, payload []byte) (bool, error) {
	var cmd createTripCommand
	if err := json.Unmarshal(payload, &cmd); err != nil {
		return false, fmt.Errorf("decode create trip command: %w", err)
	}

	data, err := cmd.tripData()
	if err != nil {
		return false, err
	}

	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	return h.usecase.ExecuteCommand(ctx, cmd.CommandID, data)
}

type createTripCommand struct {
	CommandID  uuid.UUID    `json:"command_id"`
	UserID     uuid.UUID    `json:"user_id"`
	DriverID   uuid.UUID    `json:"driver_id"`
	StartPoint *coordinates `json:"start_point"`
	EndPoint   *coordinates `json:"end_point"`
	Price      *int64       `json:"price"`
	IssuedAt   time.Time    `json:"issued_at"`
}

type coordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func (cmd createTripCommand) tripData() (model.TripData, error) {
	const requiredUUID = "must not be nil UUID"

	switch {
	case cmd.CommandID == uuid.Nil:
		return model.TripData{}, &trip.ValidationError{Field: "command_id", Reason: requiredUUID}
	case cmd.UserID == uuid.Nil:
		return model.TripData{}, &trip.ValidationError{Field: "user_id", Reason: requiredUUID}
	case cmd.DriverID == uuid.Nil:
		return model.TripData{}, &trip.ValidationError{Field: "driver_id", Reason: requiredUUID}
	case cmd.Price == nil:
		return model.TripData{}, &trip.ValidationError{Field: "price", Reason: "is required"}
	case cmd.IssuedAt.IsZero():
		return model.TripData{}, &trip.ValidationError{Field: "issued_at", Reason: "is required"}
	}

	start, err := cmd.StartPoint.toModel("start_point")
	if err != nil {
		return model.TripData{}, err
	}
	end, err := cmd.EndPoint.toModel("end_point")
	if err != nil {
		return model.TripData{}, err
	}

	return model.TripData{
		UserID: cmd.UserID, DriverID: cmd.DriverID,
		StartPoint: start, EndPoint: end, Price: *cmd.Price,
	}, nil
}

func (point *coordinates) toModel(field string) (model.Coordinates, error) {
	if point == nil || point.Latitude == nil || point.Longitude == nil {
		return model.Coordinates{}, &trip.ValidationError{Field: field, Reason: "latitude and longitude are required"}
	}
	return model.Coordinates{Latitude: *point.Latitude, Longitude: *point.Longitude}, nil
}
