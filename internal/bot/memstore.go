package bot

import (
	"context"
	"encoding/json"
	"sync"
)

// MemStore is an in-memory Store, used until the Postgres store exists.
// Everything is lost on restart.
//
// Conversations are kept as JSON, as the conversations table's jsonb column
// will keep them, so anything that would not survive the database fails here
// first.
type MemStore struct {
	mu    sync.Mutex
	users map[int64]User
	convs map[int64][]byte
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore {
	return &MemStore{users: map[int64]User{}, convs: map[int64][]byte{}}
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

// copyUser copies u's home, so callers never share it with the store.
func copyUser(u User) User {
	if u.Home != nil {
		h := *u.Home
		u.Home = &h
	}
	return u
}
