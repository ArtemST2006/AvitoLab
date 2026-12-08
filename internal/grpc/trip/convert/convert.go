// Package convert translates between Trip Service protobuf and application types.
package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArtemST2006/AvitoLab/internal/domain/trip"
	tripv1 "github.com/ArtemST2006/AvitoLab/internal/generated/trip/v1"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// ParseID parses a UUID and identifies the field in any validation error.
func ParseID(field, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, &trip.ValidationError{Field: field, Reason: "must be a UUID"}
	}
	return id, nil
}

// ParseCoordinates converts a required protobuf point to application coordinates.
func ParseCoordinates(field string, value *tripv1.Coordinates) (model.Coordinates, error) {
	if value == nil {
		return model.Coordinates{}, &trip.ValidationError{Field: field, Reason: "is required"}
	}
	return model.Coordinates{Latitude: value.GetLatitude(), Longitude: value.GetLongitude()}, nil
}

// ParseTime validates a protobuf timestamp and returns nil when it is absent.
func ParseTime(field string, value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, &trip.ValidationError{Field: field, Reason: "must be a valid timestamp"}
	}
	result := value.AsTime()
	return &result, nil
}

// Trip converts a trip to protobuf and leaves absent or zero timestamps unset.
func Trip(value model.Trip) *tripv1.Trip {
	result := &tripv1.Trip{
		Id: value.ID.String(), UserId: value.UserID.String(), DriverId: value.DriverID.String(),
		Price: value.Price, StartPoint: coordinates(value.StartPoint), EndPoint: coordinates(value.EndPoint),
		StartedAt: timestamp(value.StartedAt),
	}
	switch value.Status {
	case trip.StatusActive:
		result.Status = tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		result.Status = tripv1.TripStatus_TRIP_STATUS_COMPLETED
	}
	if value.FinishedAt != nil {
		result.FinishedAt = timestamp(*value.FinishedAt)
	}
	if value.LastPositionAt != nil {
		result.LastPositionAt = timestamp(*value.LastPositionAt)
	}
	return result
}

// Position converts a route point to a protobuf position.
func Position(value model.Position) *tripv1.Position {
	return &tripv1.Position{
		Id: value.ID, TripId: value.TripID.String(),
		Coordinates: coordinates(value.Coordinates), RecordedAt: timestamp(value.RecordedAt),
	}
}

func coordinates(value model.Coordinates) *tripv1.Coordinates {
	return &tripv1.Coordinates{Latitude: value.Latitude, Longitude: value.Longitude}
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}
