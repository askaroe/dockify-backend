package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/askaroe/dockify-backend/internal/entity"
	"github.com/askaroe/dockify-backend/internal/gateway"
	"github.com/askaroe/dockify-backend/internal/gateway/mindspore"
	"github.com/askaroe/dockify-backend/internal/handlers"
	"github.com/askaroe/dockify-backend/internal/models"
	"github.com/askaroe/dockify-backend/internal/services"
	"github.com/askaroe/dockify-backend/pkg/utils"
	"github.com/gin-gonic/gin"
)

// The fakes below stand in for the service layer, so these tests cover routing,
// request parsing and status codes without a database or external APIs.

type fakeUsers struct{ err error }

func (f fakeUsers) Register(context.Context, entity.UserRegisterRequest) (int, error) {
	return 42, f.err
}

func (f fakeUsers) Login(context.Context, entity.UserLoginRequest) (models.User, error) {
	return models.User{ID: 7, Email: "aru@example.com", PasswordHash: "secret-hash"}, f.err
}

type fakeHealth struct {
	metrics []models.HealthMetrics
	err     error
}

func (f fakeHealth) GetMetricsByUserId(context.Context, int) ([]models.HealthMetrics, error) {
	return f.metrics, f.err
}

func (f fakeHealth) CreateHealthMetric(context.Context, entity.HealthMetricsRequest) error {
	return f.err
}

type fakeLocations struct{ users []entity.NearestUsersResponse }

func (f fakeLocations) CreateLocation(context.Context, entity.HealthMetricsRequest) error { return nil }

func (f fakeLocations) GetNearestUsers(context.Context, entity.NearestUsersRequest) ([]entity.NearestUsersResponse, error) {
	return f.users, nil
}

type fakeDocuments struct {
	doc      *models.Document
	uploaded string
}

func (f *fakeDocuments) Upload(_ context.Context, userID int, name, contentType string, size int64, r io.Reader) (*models.Document, error) {
	b, err := io.ReadAll(r)
	f.uploaded = string(b)
	return &models.Document{ID: "doc-1", UserId: userID, FileName: name, FileSize: size}, err
}

func (f *fakeDocuments) ListByUser(context.Context, int) ([]models.Document, error) { return nil, nil }

func (f *fakeDocuments) GetByID(context.Context, string) (*models.Document, error) {
	if f.doc == nil {
		return nil, errors.New("no rows")
	}
	return f.doc, nil
}

func (f *fakeDocuments) Delete(context.Context, string, int) error { return nil }

type fakeChat struct{ chunks []string }

func (f fakeChat) SendMessage(context.Context, int, *string, string) (string, error) {
	return strings.Join(f.chunks, ""), nil
}

func (f fakeChat) SendMessageStream(_ context.Context, _ int, _ *string, _ string, out chan<- string) error {
	defer close(out)
	for _, c := range f.chunks {
		out <- c
	}
	return nil
}

func (f fakeChat) GetHistory(context.Context, int, *string) ([]models.ChatMessage, error) {
	return nil, nil
}

func (f fakeChat) ClearHistory(context.Context, int, *string) error { return nil }

type fakeMindSpore struct {
	sleep     mindspore.PredictSleepRequest
	lifestyle mindspore.PredictLifestyleRequest
	err       error
}

func (f *fakeMindSpore) PredictSleep(_ context.Context, r mindspore.PredictSleepRequest) (mindspore.PredictSleepResponse, error) {
	f.sleep = r
	return mindspore.PredictSleepResponse{Interpretation: "Sleep well."}, f.err
}

func (f *fakeMindSpore) PredictLifestyle(_ context.Context, r mindspore.PredictLifestyleRequest) (mindspore.PredictLifestyleResponse, error) {
	f.lifestyle = r
	return mindspore.PredictLifestyleResponse{Interpretation: "Keep moving."}, f.err
}

func newService() *services.Service {
	return &services.Service{
		User:     fakeUsers{},
		Health:   fakeHealth{},
		Location: fakeLocations{},
		Document: &fakeDocuments{},
		Chat:     fakeChat{},
		Gateway:  &gateway.Gateway{MindSpore: &fakeMindSpore{}},
	}
}

func newTestRouter(s *services.Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := utils.NewLogger("test")
	logger.SetOutput(io.Discard)
	return NewRouter(handlers.NewHandler(logger, s))
}

func do(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestStatusCodes(t *testing.T) {
	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"health check", "GET", "/health", "", 200},
		{"register", "POST", "/api/v1/register", `{"email":"aru@example.com","password":"x"}`, 201},
		{"login", "POST", "/api/v1/login", `{"email":"aru@example.com","password":"x"}`, 200},
		{"login, malformed JSON", "POST", "/api/v1/login", `{`, 400},
		{"create metrics", "POST", "/api/v1/metrics", `{"user_id":1,"location":{"longitude":"76.85","latitude":"43.22"}}`, 201},
		{"create metrics, malformed JSON", "POST", "/api/v1/metrics", `{`, 400},
		{"get metrics", "GET", "/api/v1/metrics?user_id=1", "", 200},
		{"get metrics, no user", "GET", "/api/v1/metrics", "", 400},
		{"recommendation, no user", "GET", "/api/v1/recommendation", "", 400},
		{"recommendation, bad user", "GET", "/api/v1/recommendation?user_id=abc", "", 400},
		{"nearest users, nobody near", "POST", "/api/v1/location/nearest", `{"user_id":1,"radius":10}`, 204},
		{"documents, no user", "GET", "/api/v1/documents", "", 400},
		{"documents, bad user", "GET", "/api/v1/documents?user_id=abc", "", 400},
		{"delete document", "DELETE", "/api/v1/documents/doc-1?user_id=1", "", 200},
		{"delete document, no user", "DELETE", "/api/v1/documents/doc-1", "", 400},
		{"download, unknown document", "GET", "/api/v1/documents/doc-1/download", "", 404},
		{"chat, no message", "POST", "/api/v1/chat", `{"user_id":1}`, 400},
		{"chat history, no user", "GET", "/api/v1/chat", "", 400},
		{"clear chat history", "DELETE", "/api/v1/chat?user_id=1", "", 200},
	}
	r := newTestRouter(newService())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if w := do(r, tt.method, tt.path, tt.body); w.Code != tt.want {
				t.Errorf("status = %d, want %d; body %s", w.Code, tt.want, w.Body)
			}
		})
	}
}

func TestLoginNeverReturnsPasswordHash(t *testing.T) {
	w := do(newTestRouter(newService()), "POST", "/api/v1/login", `{"email":"aru@example.com","password":"x"}`)
	if strings.Contains(w.Body.String(), "secret-hash") {
		t.Errorf("response leaks the password hash: %s", w.Body)
	}
}

func TestLoginFailureIsUnauthorized(t *testing.T) {
	s := newService()
	s.User = fakeUsers{err: errors.New("wrong password")}
	w := do(newTestRouter(s), "POST", "/api/v1/login", `{}`)
	if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "wrong password") {
		t.Errorf("status %d, body %s", w.Code, w.Body)
	}
}

// A second JSON object in the body would mean the handler carried on after rejecting the request.
func TestInvalidRequestsStopAtTheHandler(t *testing.T) {
	r := newTestRouter(newService())
	for _, w := range []*httptest.ResponseRecorder{
		do(r, "POST", "/api/v1/register", `{`),
		do(r, "GET", "/api/v1/metrics?user_id=abc", ""),
	} {
		if w.Code != http.StatusBadRequest || w.Body.String() != `{"message":"invalid request"}` {
			t.Errorf("status %d, body %s", w.Code, w.Body)
		}
	}
}

func TestEmptyListsAreArraysNotNull(t *testing.T) {
	r := newTestRouter(newService())
	for _, path := range []string{"/api/v1/documents?user_id=1", "/api/v1/chat?user_id=1"} {
		if w := do(r, "GET", path, ""); w.Body.String() != "[]" {
			t.Errorf("%s returned %s, want []", path, w.Body)
		}
	}
}

func TestRecommendation(t *testing.T) {
	metrics := []models.HealthMetrics{
		{MetricType: "AGE", MetricValue: "30"},
		{MetricType: "BMI", MetricValue: "22.4"},
		{MetricType: "HEART_RATE", MetricValue: "61"},
		{MetricType: "SLEEP_DURATION", MetricValue: "7.5"},
		{MetricType: "UNKNOWN", MetricValue: "1"},
	}
	recommend := func(t *testing.T, ml *fakeMindSpore) string {
		t.Helper()
		s := newService()
		s.Health = fakeHealth{metrics: metrics}
		s.Gateway = &gateway.Gateway{MindSpore: ml}
		w := do(newTestRouter(s), "GET", "/api/v1/recommendation?user_id=1", "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", w.Code, w.Body)
		}
		var resp entity.RecommendationResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Recommendation
	}

	t.Run("maps metrics to both models", func(t *testing.T) {
		ml := &fakeMindSpore{}
		if got := recommend(t, ml); got != "Keep moving. Sleep well." {
			t.Errorf("recommendation = %q", got)
		}
		if ml.lifestyle.Age != 30 || ml.lifestyle.Bmi != 22.4 {
			t.Errorf("lifestyle request = %+v", ml.lifestyle)
		}
		if ml.sleep.HeartRate != 61 || ml.sleep.SleepDurationHours != 7.5 {
			t.Errorf("sleep request = %+v", ml.sleep)
		}
	})

	t.Run("falls back when the ML service is down", func(t *testing.T) {
		if got := recommend(t, &fakeMindSpore{err: errors.New("unavailable")}); !strings.Contains(got, "Stay hydrated") {
			t.Errorf("recommendation = %q", got)
		}
	})
}

func TestUploadDocument(t *testing.T) {
	upload := func(r http.Handler, userID string, size int) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("user_id", userID)
		if size > 0 {
			part, _ := form.CreateFormFile("file", "result.txt")
			_, _ = part.Write(bytes.Repeat([]byte("a"), size))
		}
		_ = form.Close()
		req := httptest.NewRequest("POST", "/api/v1/documents/upload", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	docs := &fakeDocuments{}
	s := newService()
	s.Document = docs
	r := newTestRouter(s)

	if w := upload(r, "6", 5); w.Code != http.StatusCreated || docs.uploaded != "aaaaa" {
		t.Errorf("valid upload: status %d, stored %q", w.Code, docs.uploaded)
	}
	if w := upload(r, "", 5); w.Code != http.StatusBadRequest {
		t.Errorf("no user: status %d", w.Code)
	}
	if w := upload(r, "6", 0); w.Code != http.StatusBadRequest {
		t.Errorf("no file: status %d", w.Code)
	}
	if w := upload(r, "6", 10*1024*1024+1); w.Code != http.StatusBadRequest {
		t.Errorf("file over 10 MB: status %d", w.Code)
	}
}

func TestDownloadDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stored.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newService()
	s.Document = &fakeDocuments{doc: &models.Document{FileName: "result.txt", FilePath: path, ContentType: "text/plain"}}

	w := do(newTestRouter(s), "GET", "/api/v1/documents/doc-1/download", "")
	if w.Code != http.StatusOK || w.Body.String() != "hello" {
		t.Errorf("status %d, body %q", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Disposition"); !strings.Contains(got, "result.txt") {
		t.Errorf("Content-Disposition = %q", got)
	}
}

func TestChatStreamSendsServerSentEvents(t *testing.T) {
	s := newService()
	s.Chat = fakeChat{chunks: []string{"hel", "lo"}}
	// c.Stream needs a real connection, which httptest.NewRecorder does not provide.
	srv := httptest.NewServer(newTestRouter(s))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/chat/stream", "application/json", strings.NewReader(`{"user_id":1,"message":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Errorf("Content-Type = %q", got)
	}
	if got := string(body); got != "event:message\ndata:hel\n\nevent:message\ndata:lo\n\n" {
		t.Errorf("body = %q", got)
	}
}
