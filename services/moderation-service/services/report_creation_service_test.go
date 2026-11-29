package services

import (
	"context"
	"errors"
	"testing"

	"github.com/meloop/moderation-service/models"
	"github.com/meloop/moderation-service/repositories"
	"github.com/stretchr/testify/require"
)

type reportCreatorStub struct {
	called bool
	args   []string
	err    error
}

func (r *reportCreatorStub) Create(_ context.Context, reporter, kind, target, reason, detail string) (models.ReportStatusResult, error) {
	r.called = true
	r.args = []string{reporter, kind, target, reason, detail}
	if r.err != nil {
		return models.ReportStatusResult{}, r.err
	}
	return models.ReportStatusResult{ID: "report-1", Status: "pendiente"}, nil
}

func TestReportCreationValidatesAndNormalizesInput(t *testing.T) {
	repo := &reportCreatorStub{}
	result, err := NewReportCreationService(repo).Create(context.Background(), " user-1 ", " POST ", " post-1 ", " spam ", " detail ")
	require.NoError(t, err)
	require.Equal(t, models.ReportStatusResult{ID: "report-1", Status: "pendiente"}, result)
	require.Equal(t, []string{"user-1", "post", "post-1", "spam", "detail"}, repo.args)
	for _, input := range [][]string{
		{"", "post", "post-1", "spam", ""},
		{"user-1", "user", "post-1", "spam", ""},
		{"user-1", "comment", "", "spam", ""},
		{"user-1", "post", "post-1", "", ""},
	} {
		repo.called = false
		_, err = NewReportCreationService(repo).Create(context.Background(), input[0], input[1], input[2], input[3], input[4])
		require.ErrorIs(t, err, ErrInvalidReport)
		require.False(t, repo.called)
	}
}

func TestReportCreationReturnsDuplicateAndRepositoryErrors(t *testing.T) {
	for _, want := range []error{repositories.ErrDuplicateReport, errors.New("database unavailable")} {
		repo := &reportCreatorStub{err: want}
		_, err := NewReportCreationService(repo).Create(context.Background(), "user-1", "comment", "comment-1", "spam", "")
		require.ErrorIs(t, err, want)
		require.True(t, repo.called)
	}
}
