package mindspore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/askaroe/dockify-backend/config"
)

func newTestClient(t *testing.T, h http.HandlerFunc) MindSpore {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewMindSporeService(&config.Config{MindsporeModelURL: srv.URL})
}

func TestPredictSleep(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != PredictSleepEndpoint {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var req PredictSleepRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.HeartRate != 61 || req.SleepDurationHours != 7.5 {
			t.Errorf("request = %+v, err %v", req, err)
		}
		fmt.Fprint(w, `{"sleep_quality_score":82.5,"sleep_stage":"deep","interpretation":"Good sleep."}`)
	})

	got, err := client.PredictSleep(context.Background(), PredictSleepRequest{HeartRate: 61, SleepDurationHours: 7.5})
	if err != nil {
		t.Fatalf("PredictSleep: %v", err)
	}
	if got.SleepQualityScore != 82.5 || got.SleepStage != "deep" || got.Interpretation != "Good sleep." {
		t.Errorf("response = %+v", got)
	}
}

func TestPredictLifestyle(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PredictLifestyleEndpoint {
			t.Errorf("path = %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"lifestyle_category":"active","interpretation":"Keep going."}`)
	})

	got, err := client.PredictLifestyle(context.Background(), PredictLifestyleRequest{Age: 30})
	if err != nil || got.LifestyleCategory != "active" || got.Interpretation != "Keep going." {
		t.Errorf("PredictLifestyle = %+v, %v", got, err)
	}
}

func TestPredictErrors(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
	}{
		{"server error", "boom", http.StatusInternalServerError},
		{"invalid JSON", "{", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			})
			if _, err := client.PredictSleep(context.Background(), PredictSleepRequest{}); err == nil {
				t.Error("PredictSleep: expected an error")
			}
			if _, err := client.PredictLifestyle(context.Background(), PredictLifestyleRequest{}); err == nil {
				t.Error("PredictLifestyle: expected an error")
			}
		})
	}
}
