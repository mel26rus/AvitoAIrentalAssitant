package jsonstore

import (
	"path/filepath"
	"testing"
	"time"

	"avito-ai-host/internal/model"
	"avito-ai-host/internal/userstate"
)

func TestStorePersistenceAndDedup(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "state.json")

	s, err := New(stateFile, time.Hour)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	sess := model.Session{
		ChatID:    "u2i-chat-1",
		GuestName: "Маргарита",
		State:     userstate.StateWaitingPIN,
	}
	if err := s.UpsertSession(sess); err != nil {
		t.Fatalf("UpsertSession failed: %v", err)
	}
	if err := s.MarkProcessed("msg-101"); err != nil {
		t.Fatalf("MarkProcessed failed: %v", err)
	}
	if err := s.BindTelegramMessage(555, "u2i-chat-1"); err != nil {
		t.Fatalf("BindTelegramMessage failed: %v", err)
	}

	// Перезагружаем с диска и проверяем сохранность данных
	reloaded, err := New(stateFile, time.Hour)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}

	got, ok := reloaded.GetSession("u2i-chat-1")
	if !ok || got.GuestName != "Маргарита" || got.State != userstate.StateWaitingPIN {
		t.Fatalf("unexpected reloaded session: %+v (ok=%v)", got, ok)
	}
	if !reloaded.IsProcessed("msg-101") {
		t.Fatalf("expected msg-101 to be marked processed")
	}
	chatID, ok := reloaded.ResolveChatByTelegramMessage(555)
	if !ok || chatID != "u2i-chat-1" {
		t.Fatalf("unexpected telegram map: %q (ok=%v)", chatID, ok)
	}
}
