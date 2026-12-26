package document

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/askaroe/dockify-backend/internal/gateway"
	"github.com/askaroe/dockify-backend/internal/gateway/deepseek"
	"github.com/askaroe/dockify-backend/internal/models"
	"github.com/askaroe/dockify-backend/internal/repository"
)

type fakeDocRepo struct {
	doc       *models.Document
	created   models.Document
	summary   string
	deletedID string
	err       error
}

func (f *fakeDocRepo) Create(_ context.Context, d models.Document) (string, error) {
	f.created = d
	return "doc-1", f.err
}

func (f *fakeDocRepo) GetByUserID(context.Context, int) ([]models.Document, error) {
	return nil, f.err
}

func (f *fakeDocRepo) GetByID(context.Context, string) (*models.Document, error) {
	if f.doc == nil {
		return nil, errors.New("no rows")
	}
	return f.doc, nil
}

func (f *fakeDocRepo) UpdateSummary(_ context.Context, _ string, s string) error {
	f.summary = s
	return nil
}

func (f *fakeDocRepo) Delete(_ context.Context, id string) error {
	f.deletedID = id
	return nil
}

type fakeDeepSeek struct {
	deepseek.DeepSeek // only AnalyzeDocument is used here
	text              string
	err               error
}

func (f *fakeDeepSeek) AnalyzeDocument(_ context.Context, text string) (string, error) {
	f.text = text
	return "short summary", f.err
}

func newTestService(t *testing.T, repo *fakeDocRepo, ai *fakeDeepSeek) *document {
	t.Helper()
	return &document{
		repo:    &repository.Repository{Document: repo},
		gw:      &gateway.Gateway{DeepSeek: ai},
		baseDir: t.TempDir(),
	}
}

func TestUploadStoresFileAndSummary(t *testing.T) {
	repo, ai := &fakeDocRepo{}, &fakeDeepSeek{}
	svc := newTestService(t, repo, ai)

	doc, err := svc.Upload(context.Background(), 6, "result.txt", "text/plain", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if doc.ID != "doc-1" || doc.Summary != "short summary" || repo.summary != "short summary" {
		t.Errorf("doc = %+v, stored summary %q", doc, repo.summary)
	}
	if ai.text != "hello" {
		t.Errorf("text sent for analysis = %q", ai.text)
	}
	if filepath.Dir(doc.FilePath) != filepath.Join(svc.baseDir, "6") || !strings.HasSuffix(doc.FilePath, "_result.txt") {
		t.Errorf("unexpected file path %q", doc.FilePath)
	}
	content, err := os.ReadFile(doc.FilePath)
	if err != nil || string(content) != "hello" {
		t.Errorf("file content = %q, err %v", content, err)
	}
}

func TestUploadSurvivesAnalysisFailure(t *testing.T) {
	repo := &fakeDocRepo{}
	svc := newTestService(t, repo, &fakeDeepSeek{err: errors.New("unavailable")})

	doc, err := svc.Upload(context.Background(), 6, "result.txt", "text/plain", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("Upload should not fail when analysis does: %v", err)
	}
	if doc.Summary != "" || repo.summary != "" {
		t.Errorf("summary = %q / %q, want empty", doc.Summary, repo.summary)
	}
}

func TestUploadLimitsTextSentForAnalysis(t *testing.T) {
	ai := &fakeDeepSeek{}
	svc := newTestService(t, &fakeDocRepo{}, ai)

	if _, err := svc.Upload(context.Background(), 6, "long.txt", "text/plain", 9000, strings.NewReader(strings.Repeat("a", 9000))); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if len(ai.text) != 8000 {
		t.Errorf("sent %d bytes, want 8000", len(ai.text))
	}
}

func TestUploadRemovesFileWhenDatabaseFails(t *testing.T) {
	want := errors.New("db down")
	svc := newTestService(t, &fakeDocRepo{err: want}, &fakeDeepSeek{})

	if _, err := svc.Upload(context.Background(), 6, "result.txt", "text/plain", 5, strings.NewReader("hello")); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	left, err := os.ReadDir(filepath.Join(svc.baseDir, "6"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("%d orphaned files left on disk", len(left))
	}
}

func TestDelete(t *testing.T) {
	setup := func(t *testing.T) (*document, *fakeDocRepo, string) {
		repo := &fakeDocRepo{}
		svc := newTestService(t, repo, &fakeDeepSeek{})
		path := filepath.Join(svc.baseDir, "file.txt")
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		repo.doc = &models.Document{ID: "doc-1", UserId: 6, FilePath: path}
		return svc, repo, path
	}

	t.Run("owner", func(t *testing.T) {
		svc, repo, path := setup(t)
		if err := svc.Delete(context.Background(), "doc-1", 6); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("file still on disk")
		}
		if repo.deletedID != "doc-1" {
			t.Errorf("row not deleted")
		}
	})

	t.Run("another user", func(t *testing.T) {
		svc, repo, path := setup(t)
		if err := svc.Delete(context.Background(), "doc-1", 7); err == nil {
			t.Fatal("expected an error")
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("file should be kept: %v", err)
		}
		if repo.deletedID != "" {
			t.Errorf("row should be kept")
		}
	})

	t.Run("file already gone", func(t *testing.T) {
		svc, repo, path := setup(t)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete(context.Background(), "doc-1", 6); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if repo.deletedID != "doc-1" {
			t.Errorf("row not deleted")
		}
	})
}
