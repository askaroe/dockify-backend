package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/askaroe/dockify-backend/internal/gateway"
	"github.com/askaroe/dockify-backend/internal/gateway/deepseek"
	"github.com/askaroe/dockify-backend/internal/models"
	"github.com/askaroe/dockify-backend/internal/repository"
	docrepo "github.com/askaroe/dockify-backend/internal/repository/document"
)

type fakeChatRepo struct {
	history []models.ChatMessage
	saved   chan models.ChatMessage
}

func (f *fakeChatRepo) Save(ctx context.Context, m models.ChatMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.saved <- m
	return nil
}

func (f *fakeChatRepo) GetHistory(context.Context, int, *string, int) ([]models.ChatMessage, error) {
	return f.history, nil
}

func (f *fakeChatRepo) DeleteHistory(context.Context, int, *string) error { return nil }

type fakeDocRepo struct {
	docrepo.Document // only GetByID is used here
	summary          string
}

func (f fakeDocRepo) GetByID(context.Context, string) (*models.Document, error) {
	return &models.Document{Summary: f.summary}, nil
}

type fakeDeepSeek struct {
	got    []deepseek.ChatMessage
	chunks []string
	err    error
}

func (f *fakeDeepSeek) AnalyzeDocument(context.Context, string) (string, error) { return "", nil }

func (f *fakeDeepSeek) Chat(_ context.Context, m []deepseek.ChatMessage) (string, error) {
	f.got = m
	return strings.Join(f.chunks, ""), f.err
}

func (f *fakeDeepSeek) ChatStream(_ context.Context, m []deepseek.ChatMessage, out chan<- string) error {
	defer close(out)
	f.got = m
	for _, c := range f.chunks {
		out <- c
	}
	return f.err
}

func newTestService(repo *fakeChatRepo, ai *fakeDeepSeek) Chat {
	return NewChatService(
		&repository.Repository{Chat: repo, Document: fakeDocRepo{summary: "iron is low"}},
		&gateway.Gateway{DeepSeek: ai},
	)
}

func nextSaved(t *testing.T, repo *fakeChatRepo) models.ChatMessage {
	t.Helper()
	select {
	case m := <-repo.saved:
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("message was not saved")
		return models.ChatMessage{}
	}
}

func TestSendMessageBuildsContextAndSavesBothTurns(t *testing.T) {
	repo := &fakeChatRepo{
		history: []models.ChatMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}},
		saved:   make(chan models.ChatMessage, 2),
	}
	ai := &fakeDeepSeek{chunks: []string{"eat lentils"}}
	docID := "doc-1"

	reply, err := newTestService(repo, ai).SendMessage(context.Background(), 3, &docID, "what now?")
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if reply != "eat lentils" {
		t.Errorf("reply = %q", reply)
	}

	if len(ai.got) != 4 {
		t.Fatalf("sent %d messages, want system + 2 history + user", len(ai.got))
	}
	if ai.got[0].Role != "system" || !strings.Contains(ai.got[0].Content, "iron is low") {
		t.Errorf("document summary missing from system prompt: %+v", ai.got[0])
	}
	if ai.got[1].Content != "hi" || ai.got[2].Content != "hello" || ai.got[3].Content != "what now?" {
		t.Errorf("messages out of order: %+v", ai.got[1:])
	}

	if m := nextSaved(t, repo); m.Role != "user" || m.Content != "what now?" || m.UserID != 3 || m.DocID != &docID {
		t.Errorf("first saved turn = %+v", m)
	}
	if m := nextSaved(t, repo); m.Role != "assistant" || m.Content != "eat lentils" {
		t.Errorf("second saved turn = %+v", m)
	}
}

func TestSendMessageDoesNotSaveWhenModelFails(t *testing.T) {
	want := errors.New("unavailable")
	repo := &fakeChatRepo{saved: make(chan models.ChatMessage, 2)}

	if _, err := newTestService(repo, &fakeDeepSeek{err: want}).SendMessage(context.Background(), 3, nil, "hi"); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if len(repo.saved) != 0 {
		t.Errorf("%d turns saved after a failure", len(repo.saved))
	}
}

func TestSendMessageStreamForwardsChunksAndSavesFullReply(t *testing.T) {
	repo := &fakeChatRepo{saved: make(chan models.ChatMessage, 2)}
	ai := &fakeDeepSeek{chunks: []string{"eat ", "len", "tils"}}
	out := make(chan string, 8)

	if err := newTestService(repo, ai).SendMessageStream(context.Background(), 3, nil, "what now?", out); err != nil {
		t.Fatalf("SendMessageStream: %v", err)
	}
	var got []string
	for c := range out {
		got = append(got, c)
	}
	if strings.Join(got, "|") != "eat |len|tils" {
		t.Errorf("chunks = %q", got)
	}
	if m := nextSaved(t, repo); m.Role != "user" || m.Content != "what now?" {
		t.Errorf("first saved turn = %+v", m)
	}
	if m := nextSaved(t, repo); m.Role != "assistant" || m.Content != "eat lentils" {
		t.Errorf("second saved turn = %+v", m)
	}
}

func TestSendMessageStreamSavesAfterRequestEnds(t *testing.T) {
	repo := &fakeChatRepo{saved: make(chan models.ChatMessage, 2)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the client has gone, and nobody reads from out
	out := make(chan string)

	if err := newTestService(repo, &fakeDeepSeek{chunks: []string{"eat ", "lentils"}}).SendMessageStream(ctx, 3, nil, "what now?", out); err != nil {
		t.Fatalf("SendMessageStream: %v", err)
	}
	if m := nextSaved(t, repo); m.Role != "user" {
		t.Errorf("first saved turn = %+v", m)
	}
	if m := nextSaved(t, repo); m.Role != "assistant" || m.Content != "eat lentils" {
		t.Errorf("second saved turn = %+v", m)
	}
}
