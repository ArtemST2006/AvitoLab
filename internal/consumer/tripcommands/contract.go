package tripcommands

import (
	"context"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=tripcommands
type usecase interface {
	ExecuteCommand(context.Context, uuid.UUID, model.TripData) (bool, error)
}

type deadLetterPublisher interface {
	PublishDeadLetter(context.Context, string, *kgo.Record, error) error
}
