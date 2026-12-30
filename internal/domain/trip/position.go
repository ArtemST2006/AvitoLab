package trip

import "time"

// ValidatePosition checks a reported position before it is saved.
func ValidatePosition(point Coordinates, recordedAt, now time.Time) error {
	if recordedAt.After(now.Add(time.Minute)) {
		return &ValidationError{Field: "recorded_at", Reason: "must not be more than one minute in the future"}
	}
	return validateCoordinates("coordinates", point)
}
