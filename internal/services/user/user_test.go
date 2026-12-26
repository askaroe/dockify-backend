package user

import (
	"context"
	"errors"
	"testing"

	"github.com/askaroe/dockify-backend/internal/entity"
	"github.com/askaroe/dockify-backend/internal/models"
	"github.com/askaroe/dockify-backend/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type fakeUserRepo struct {
	created models.User
	stored  models.User
	err     error
}

func (f *fakeUserRepo) CreateUser(_ context.Context, u models.User) (int, error) {
	f.created = u
	return 42, f.err
}

func (f *fakeUserRepo) GetUserByEmail(_ context.Context, email string) (models.User, error) {
	if f.err != nil {
		return models.User{}, f.err
	}
	if email != f.stored.Email {
		return models.User{}, errors.New("no rows")
	}
	return f.stored, nil
}

func (f *fakeUserRepo) GetUserByID(context.Context, int) (models.User, error) {
	return f.stored, f.err
}

func TestRegisterStoresHashNotPassword(t *testing.T) {
	repo := &fakeUserRepo{}
	svc := NewUserService(&repository.Repository{User: repo})

	id, err := svc.Register(context.Background(), entity.UserRegisterRequest{
		Username: "aru", FirstName: "Aru", LastName: "Test", Email: "aru@example.com", Password: "example-pass",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if id != 42 {
		t.Errorf("id = %d, want 42", id)
	}
	if repo.created.Username != "aru" || repo.created.FirstName != "Aru" ||
		repo.created.LastName != "Test" || repo.created.Email != "aru@example.com" {
		t.Errorf("profile fields not passed through: %+v", repo.created)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(repo.created.PasswordHash), []byte("example-pass")); err != nil {
		t.Errorf("stored value is not a bcrypt hash of the password: %v", err)
	}
}

func TestRegisterReturnsRepositoryError(t *testing.T) {
	want := errors.New("duplicate email")
	svc := NewUserService(&repository.Repository{User: &fakeUserRepo{err: want}})

	if _, err := svc.Register(context.Background(), entity.UserRegisterRequest{Password: "x"}); !errors.Is(err, want) {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func TestLogin(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("example-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	stored := models.User{ID: 7, Email: "aru@example.com", PasswordHash: string(hash)}

	tests := []struct {
		name, email, password string
		wantErr               bool
	}{
		{"correct credentials", "aru@example.com", "example-pass", false},
		{"wrong password", "aru@example.com", "other-pass", true},
		{"unknown email", "nobody@example.com", "example-pass", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewUserService(&repository.Repository{User: &fakeUserRepo{stored: stored}})
			got, err := svc.Login(context.Background(), entity.UserLoginRequest{Email: tt.email, Password: tt.password})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && got.ID != 0 {
				t.Errorf("failed login returned user %d", got.ID)
			}
			if !tt.wantErr && got.ID != 7 {
				t.Errorf("user id = %d, want 7", got.ID)
			}
		})
	}
}
