package health

import (
	"context"
	"errors"
	"testing"

	"github.com/askaroe/dockify-backend/internal/entity"
	"github.com/askaroe/dockify-backend/internal/models"
	"github.com/askaroe/dockify-backend/internal/repository"
)

type fakeHealthRepo struct {
	saved []models.HealthMetrics
	err   error
}

func (f *fakeHealthRepo) GetMetricsByUserId(context.Context, int) ([]models.HealthMetrics, error) {
	return f.saved, f.err
}

func (f *fakeHealthRepo) CreateHealthMetric(context.Context, models.HealthMetrics) (int, error) {
	return 0, f.err
}

func (f *fakeHealthRepo) CreateHealthMetrics(_ context.Context, m []models.HealthMetrics) error {
	f.saved = m
	return f.err
}

func TestCreateHealthMetricAttachesUserToEveryMetric(t *testing.T) {
	repo := &fakeHealthRepo{}
	svc := NewHealthService(&repository.Repository{Health: repo})

	err := svc.CreateHealthMetric(context.Background(), entity.HealthMetricsRequest{
		UserId: 9,
		Metrics: []entity.HealthMetric{
			{MetricType: "HEART_RATE", MetricValue: "61"},
			{MetricType: "SLEEP_DURATION", MetricValue: "7.5"},
		},
	})
	if err != nil {
		t.Fatalf("CreateHealthMetric: %v", err)
	}
	want := []models.HealthMetrics{
		{UserId: 9, MetricType: "HEART_RATE", MetricValue: "61"},
		{UserId: 9, MetricType: "SLEEP_DURATION", MetricValue: "7.5"},
	}
	if len(repo.saved) != len(want) {
		t.Fatalf("saved %d metrics, want %d", len(repo.saved), len(want))
	}
	for i := range want {
		if repo.saved[i] != want[i] {
			t.Errorf("metric %d = %+v, want %+v", i, repo.saved[i], want[i])
		}
	}
}

func TestCreateHealthMetricWrapsError(t *testing.T) {
	want := errors.New("db down")
	svc := NewHealthService(&repository.Repository{Health: &fakeHealthRepo{err: want}})

	if err := svc.CreateHealthMetric(context.Background(), entity.HealthMetricsRequest{}); !errors.Is(err, want) {
		t.Errorf("err = %v, want it to wrap %v", err, want)
	}
}
