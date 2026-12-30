package convert_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArtemST2006/AvitoLab/internal/grpc/trip/convert"
	"github.com/ArtemST2006/AvitoLab/internal/model"
)

func TestTimestampConversion(t *testing.T) {
	absent, err := convert.ParseTime("time", nil)
	require.NoError(t, err)
	require.Nil(t, absent)

	zero := time.Time{}
	parsed, err := convert.ParseTime("time", timestamppb.New(zero))
	require.NoError(t, err)
	require.NotNil(t, parsed)
	require.True(t, parsed.IsZero())

	result := convert.Trip(model.Trip{FinishedAt: &zero})
	require.Nil(t, result.GetStartedAt())
	require.Nil(t, result.GetFinishedAt())
	require.Nil(t, result.GetLastPositionAt())
	require.Nil(t, convert.Position(model.Position{}).GetRecordedAt())
}
