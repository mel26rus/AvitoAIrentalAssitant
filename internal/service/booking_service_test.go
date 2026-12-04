package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"avito-ai-host/internal/config"
	"avito-ai-host/internal/model"
	"avito-ai-host/internal/userstate"
)

type memStoreStub struct {
	sessions  map[string]model.Session
	processed map[string]bool
	tgMap     map[int]string
	manual    map[string]model.ManualPIN
}

func newMemStoreStub() *memStoreStub {
	return &memStoreStub{
		sessions:  make(map[string]model.Session),
		processed: make(map[string]bool),
		tgMap:     make(map[int]string),
		manual:    make(map[string]model.ManualPIN),
	}
}

func (m *memStoreStub) GetSession(chatID string) (model.Session, bool) {
	s, ok := m.sessions[chatID]
	return s, ok
}
func (m *memStoreStub) UpsertSession(sess model.Session) error {
	m.sessions[sess.ChatID] = sess
	return nil
}
func (m *memStoreStub) ListSessions() []model.Session {
	out := make([]model.Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	return out
}
func (m *memStoreStub) IsProcessed(id string) bool              { return m.processed[id] }
func (m *memStoreStub) MarkProcessed(id string) error           { m.processed[id] = true; return nil }
func (m *memStoreStub) BindTelegramMessage(id int, c string) error { m.tgMap[id] = c; return nil }
func (m *memStoreStub) ResolveChatByTelegramMessage(id int) (string, bool) {
	c, ok := m.tgMap[id]
	return c, ok
}

func (m *memStoreStub) UpsertManualPIN(p model.ManualPIN) error { m.manual[p.ID] = p; return nil }
func (m *memStoreStub) GetManualPIN(id string) (model.ManualPIN, bool) { p, ok := m.manual[id]; return p, ok }
func (m *memStoreStub) DeleteManualPIN(id string) error { delete(m.manual, id); return nil }
func (m *memStoreStub) ListManualPINs() []model.ManualPIN {
	out := make([]model.ManualPIN, 0, len(m.manual))
	for _, p := range m.manual { out = append(out, p) }
	return out
}

type avitoStub struct {
	chats []model.AvitoChat
	sent  map[string][]string
}

func (a *avitoStub) GetChats(_ context.Context, _ int) ([]model.AvitoChat, error) {
	return a.chats, nil
}
func (a *avitoStub) SendMessage(_ context.Context, chatID, text string) error {
	if a.sent == nil {
		a.sent = make(map[string][]string)
	}
	a.sent[chatID] = append(a.sent[chatID], text)
	return nil
}

type aiStub struct {
	decision model.ScreeningDecision
}

func (a *aiStub) AnalyzeGuestMessage(_ context.Context, _ model.Session, _ model.AvitoMessage) (model.ScreeningDecision, error) {
	return a.decision, nil
}

func (a *aiStub) ParseOwnerPINRequest(_ context.Context, _ time.Time, _ string) (model.OwnerPINRequest, error) {
	return model.OwnerPINRequest{}, nil
}

type notifierStub struct {
	lastText string
}

func (n *notifierStub) NotifyOwner(_, htmlText string, _ bool) (int, error) {
	n.lastText = htmlText
	return 42, nil
}

func TestSendPINToGuest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		chatID  string
		pin     string
		wantErr error
		wantPIN string
	}{
		{name: "appends hash", chatID: "chat-1", pin: "87197081", wantPIN: "87197081#"},
		{name: "keeps hash", chatID: "chat-1", pin: "87197081#", wantPIN: "87197081#"},
		{name: "empty pin", chatID: "chat-1", pin: "   ", wantErr: ErrEmptyPIN},
		{name: "unknown chat", chatID: "missing", pin: "1234", wantErr: ErrSessionNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemStoreStub()
			_ = store.UpsertSession(model.Session{ChatID: "chat-1", GuestName: "Артём", State: userstate.StateWaitingPIN})
			av := &avitoStub{}
			cfg := &config.AppConfig{
				Avito:     config.AvitoConfig{DryRun: false},
				Apartment: config.ApartmentConfig{Address: "ул. Тухачевского 28/4", IntercomCode: "259В", CheckIn: "14:00", CheckOut: "12:00"},
				Templates: config.TemplatesConfig{CheckinWithPIN: "Адрес: {{.Address}}, PIN: {{.PIN}}"},
			}

			svc := NewBookingService(cfg, store, av, &aiStub{}, nil, &notifierStub{})
			err := svc.SendPINToGuest(context.Background(), tc.chatID, tc.pin)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				msgs := av.sent[tc.chatID]
				if len(msgs) != 1 || !strings.Contains(msgs[0], tc.wantPIN) {
					t.Fatalf("unexpected sent messages: %+v", msgs)
				}
				sess, _ := store.GetSession(tc.chatID)
				if sess.State != userstate.StateCheckedIn {
					t.Fatalf("state = %s, want %s", sess.State, userstate.StateCheckedIn)
				}
			}
		})
	}
}
