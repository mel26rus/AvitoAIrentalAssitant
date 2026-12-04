package jsonstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"avito-ai-host/internal/model"
)

// Store хранит активные сессии и дедупликацию в одном JSON-файле с атомарной записью.
type Store struct {
	mu       sync.RWMutex
	filePath string
	dedupTTL time.Duration
	snapshot model.StateSnapshot
}

func New(filePath string, dedupTTL time.Duration) (*Store, error) {
	if dedupTTL <= 0 {
		dedupTTL = 7 * 24 * time.Hour
	}
	s := &Store{
		filePath: filePath,
		dedupTTL: dedupTTL,
		snapshot: model.StateSnapshot{
			Sessions:        make(map[string]model.Session),
			ProcessedEvents: make(map[string]time.Time),
			TelegramMap:     make(map[int]string),
			ManualPINs:      make(map[string]model.ManualPIN),
		},
	}
	if err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read state file %s: %w", s.filePath, err)
	}

	var snap model.StateSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("unmarshal state file %s: %w", s.filePath, err)
	}
	if snap.Sessions == nil {
		snap.Sessions = make(map[string]model.Session)
	}
	if snap.ProcessedEvents == nil {
		snap.ProcessedEvents = make(map[string]time.Time)
	}
	if snap.TelegramMap == nil {
		snap.TelegramMap = make(map[int]string)
	}
	if snap.ManualPINs == nil {
		snap.ManualPINs = make(map[string]model.ManualPIN)
	}
	s.snapshot = snap
	return nil
}

func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	s.pruneProcessedLocked(time.Now())

	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}

	data, err := json.MarshalIndent(s.snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}

	tmpPath := s.filePath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open temp state file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync temp state file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpPath, s.filePath); err != nil {
		return fmt.Errorf("atomic rename state file: %w", err)
	}
	return nil
}

func (s *Store) pruneProcessedLocked(now time.Time) {
	cutoff := now.Add(-s.dedupTTL)
	for id, ts := range s.snapshot.ProcessedEvents {
		if ts.Before(cutoff) {
			delete(s.snapshot.ProcessedEvents, id)
		}
	}
}

func (s *Store) GetSession(chatID string) (model.Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.snapshot.Sessions[chatID]
	return sess, ok
}

func (s *Store) UpsertSession(sess model.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess.UpdatedAt = time.Now()
	s.snapshot.Sessions[sess.ChatID] = sess
	return s.saveLocked()
}

func (s *Store) ListSessions() []model.Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Session, 0, len(s.snapshot.Sessions))
	for _, sess := range s.snapshot.Sessions {
		out = append(out, sess)
	}
	return out
}

func (s *Store) IsProcessed(eventID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.snapshot.ProcessedEvents[eventID]
	return ok
}

func (s *Store) MarkProcessed(eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.ProcessedEvents[eventID] = time.Now()
	return s.saveLocked()
}

func (s *Store) BindTelegramMessage(tgMsgID int, chatID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.TelegramMap[tgMsgID] = chatID
	return s.saveLocked()
}

func (s *Store) ResolveChatByTelegramMessage(tgMsgID int) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	chatID, ok := s.snapshot.TelegramMap[tgMsgID]
	return chatID, ok
}

func (s *Store) UpsertManualPIN(pin model.ManualPIN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.ManualPINs[pin.ID] = pin
	return s.saveLocked()
}

func (s *Store) GetManualPIN(id string) (model.ManualPIN, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.snapshot.ManualPINs[id]
	return p, ok
}

func (s *Store) DeleteManualPIN(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.snapshot.ManualPINs, id)
	return s.saveLocked()
}

func (s *Store) ListManualPINs() []model.ManualPIN {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	out := make([]model.ManualPIN, 0, len(s.snapshot.ManualPINs))
	for _, p := range s.snapshot.ManualPINs {
		if p.InvalidTime.IsZero() || p.InvalidTime.After(now) {
			out = append(out, p)
		}
	}
	return out
}
