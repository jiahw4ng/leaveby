package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// MemStore is an in-memory Store, for tests; the bot runs on internal/store.
//
// Conversations are kept as JSON, as the conversations table's jsonb column
// keeps them, so anything that would not survive the database fails here
// first.
type MemStore struct {
	mu     sync.Mutex
	users  map[int64]User
	convs  map[int64][]byte
	trips  map[int64]Trip // scheduled trips, by Telegram user ID
	lastID int64
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore {
	return &MemStore{users: map[int64]User{}, convs: map[int64][]byte{}, trips: map[int64]Trip{}}
}

func (s *MemStore) User(_ context.Context, telegramID int64) (User, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[telegramID]
	return copyUser(u), ok, nil
}

func (s *MemStore) SaveUser(_ context.Context, u User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[u.TelegramID] = copyUser(u)
	return nil
}

func (s *MemStore) Conversation(_ context.Context, telegramID int64) (Conversation, bool, error) {
	s.mu.Lock()
	raw, ok := s.convs[telegramID]
	s.mu.Unlock()
	if !ok {
		return Conversation{}, false, nil
	}
	var c Conversation
	if err := json.Unmarshal(raw, &c); err != nil {
		return Conversation{}, false, err
	}
	return c, true, nil
}

func (s *MemStore) SaveConversation(_ context.Context, telegramID int64, c Conversation) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convs[telegramID] = raw
	return nil
}

func (s *MemStore) DeleteConversation(_ context.Context, telegramID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.convs, telegramID)
	return nil
}

func (s *MemStore) ScheduledTrip(_ context.Context, telegramID int64) (Trip, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.trips[telegramID]
	t.Plan.RailStations = slices.Clone(t.Plan.RailStations)
	return t, ok, nil
}

func (s *MemStore) ScheduleTrip(_ context.Context, telegramID int64, t Trip) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[telegramID]; !ok {
		return 0, fmt.Errorf("no user with Telegram ID %d", telegramID)
	}
	s.lastID++
	t.ID = s.lastID
	t.Plan.RailStations = slices.Clone(t.Plan.RailStations)
	s.trips[telegramID] = t
	return t.ID, nil
}

// copyUser copies u's home, so callers never share it with the store.
func copyUser(u User) User {
	if u.Home != nil {
		h := *u.Home
		u.Home = &h
	}
	return u
}
