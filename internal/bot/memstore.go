package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"
)

// MemStore is an in-memory Store, for tests; the bot runs on internal/store.
//
// Conversations are kept as JSON, as the conversations table's jsonb column
// keeps them, so anything that would not survive the database fails here
// first.
type MemStore struct {
	// Now is when a conversation is saved, as updated_at records it; nil
	// means time.Now.
	Now func() time.Time

	mu     sync.Mutex
	users  map[int64]User
	convs  map[int64]savedConv
	trips  map[int64]Trip // scheduled trips, by Telegram user ID
	lastID int64
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore {
	return &MemStore{users: map[int64]User{}, convs: map[int64]savedConv{}, trips: map[int64]Trip{}}
}

type savedConv struct {
	raw     []byte
	savedAt time.Time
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
	saved, ok := s.convs[telegramID]
	s.mu.Unlock()
	if !ok {
		return Conversation{}, false, nil
	}
	var c Conversation
	if err := json.Unmarshal(saved.raw, &c); err != nil {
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
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	s.convs[telegramID] = savedConv{raw: raw, savedAt: now()}
	return nil
}

func (s *MemStore) DeleteConversation(_ context.Context, telegramID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.convs, telegramID)
	return nil
}

func (s *MemStore) DeleteIdleConversations(_ context.Context, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for id, c := range s.convs {
		if c.savedAt.Before(cutoff) {
			delete(s.convs, id)
			n++
		}
	}
	return n, nil
}

func (s *MemStore) CurrentTrip(_ context.Context, telegramID int64) (Trip, bool, error) {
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

func (s *MemStore) CancelTrip(_ context.Context, telegramID, tripID int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.trips[telegramID]; !ok || t.ID != tripID {
		return false, nil
	}
	delete(s.trips, telegramID)
	return true, nil
}

// copyUser copies u's home, so callers never share it with the store.
func copyUser(u User) User {
	if u.Home != nil {
		h := *u.Home
		u.Home = &h
	}
	return u
}
