package location

import (
	"context"
	"errors"
	"testing"

	"github.com/askaroe/dockify-backend/internal/entity"
	"github.com/askaroe/dockify-backend/internal/models"
	"github.com/askaroe/dockify-backend/internal/repository"
	"github.com/shopspring/decimal"
)

type fakeLocationRepo struct {
	inserted models.Location
	nearest  []models.Location
	radius   int
	err      error
}

func (f *fakeLocationRepo) Insert(_ context.Context, l models.Location) error {
	f.inserted = l
	return f.err
}

func (f *fakeLocationRepo) GetNearestUsers(_ context.Context, _, _ float64, radius int) ([]models.Location, error) {
	f.radius = radius
	return f.nearest, f.err
}

func TestCreateLocationMapsRequest(t *testing.T) {
	repo := &fakeLocationRepo{}
	svc := NewLocationService(&repository.Repository{Location: repo})
	lat, lon := decimal.RequireFromString("43.222015"), decimal.RequireFromString("76.851248")

	err := svc.CreateLocation(context.Background(), entity.HealthMetricsRequest{
		UserId: 5, Location: entity.Location{Latitude: lat, Longitude: lon},
	})
	if err != nil {
		t.Fatalf("CreateLocation: %v", err)
	}
	if repo.inserted.UserId != 5 || !repo.inserted.Latitude.Equal(lat) || !repo.inserted.Longitude.Equal(lon) {
		t.Errorf("inserted %+v", repo.inserted)
	}
}

func TestGetNearestUsersExcludesRequester(t *testing.T) {
	repo := &fakeLocationRepo{nearest: []models.Location{{UserId: 1}, {UserId: 2}, {UserId: 3}}}
	svc := NewLocationService(&repository.Repository{Location: repo})

	got, err := svc.GetNearestUsers(context.Background(), entity.NearestUsersRequest{UserId: 2, Radius: 5000})
	if err != nil {
		t.Fatalf("GetNearestUsers: %v", err)
	}
	if len(got) != 2 || got[0].UserID != 1 || got[1].UserID != 3 {
		t.Errorf("got %+v, want users 1 and 3", got)
	}
	if repo.radius != 5000 {
		t.Errorf("radius = %d, want 5000", repo.radius)
	}
}

func TestErrorsAreWrapped(t *testing.T) {
	want := errors.New("db down")
	svc := NewLocationService(&repository.Repository{Location: &fakeLocationRepo{err: want}})

	if err := svc.CreateLocation(context.Background(), entity.HealthMetricsRequest{}); !errors.Is(err, want) {
		t.Errorf("CreateLocation err = %v", err)
	}
	if _, err := svc.GetNearestUsers(context.Background(), entity.NearestUsersRequest{}); !errors.Is(err, want) {
		t.Errorf("GetNearestUsers err = %v", err)
	}
}
