package watchpositions

import (
	"context"

	"github.com/google/uuid"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

type tripGetter interface {
	Execute(context.Context, uuid.UUID) (model.Trip, error)
}
