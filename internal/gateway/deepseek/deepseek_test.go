package deepseek

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/askaroe/dockify-backend/config"
)

func newTestClient(t *testing.T, h http.HandlerFunc) DeepSeek {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewDeepSeekService(&config.Config{DeepseekBaseURL: srv.URL, DeepseekAPIKey: "test-key"})
}

func TestChatSendsRequestAndReadsReply(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != ChatCompletionsEndpoint {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		var req ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
		}
		if req.Stream || len(req.Messages) != 1 || req.Messages[0].Content != "hi" {
			t.Errorf("request = %+v", req)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hello"}}]}`)
	})

	got, err := client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "hi"}})
	if err != nil || got != "hello" {
		t.Errorf("Chat = %q, %v", got, err)
	}
}

func TestChatErrors(t *testing.T) {
	tests := []struct {
		name, body, wantIn string
		status             int
	}{
		{"non-200 status", "quota exceeded", "429", http.StatusTooManyRequests},
		{"no choices", `{"choices":[]}`, "empty response", http.StatusOK},
		{"invalid JSON", `{`, "decode response", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			})
			_, err := client.Chat(context.Background(), nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantIn) {
				t.Errorf("err = %v, want it to mention %q", err, tt.wantIn)
			}
		})
	}
}

func TestChatStreamParsesEvents(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, strings.Join([]string{
			`: keep-alive`,
			`data: {"choices":[{"delta":{"role":"assistant"}}]}`,
			`data: {"choices":[{"delta":{"content":"hel"}}]}`,
			`data: not json`,
			`data: {"choices":[{"delta":{"content":"lo"}}]}`,
			`data: [DONE]`,
			`data: {"choices":[{"delta":{"content":"ignored"}}]}`,
		}, "\n\n"))
	})

	out := make(chan string, 8)
	if err := client.ChatStream(context.Background(), nil, out); err != nil {
		t.Fatalf("ChatStream: %v", err)
	}
	var got []string
	for c := range out { // also proves the channel is closed
		got = append(got, c)
	}
	if strings.Join(got, "|") != "hel|lo" {
		t.Errorf("chunks = %q", got)
	}
}

func TestChatStreamClosesChannelOnError(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})

	out := make(chan string)
	if err := client.ChatStream(context.Background(), nil, out); err == nil {
		t.Error("expected an error")
	}
	if _, open := <-out; open {
		t.Error("channel should be closed")
	}
}
