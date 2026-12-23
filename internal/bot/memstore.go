package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/samber/lo"
)

// MemStore is an in-memory Store, for tests; the bot runs on internal/store.
//
// Conversations are kept as JSON, as the conversations table's jsonb column
// keeps them, so anything that would not survive the database fails here
// first.
type MemStore struct {
	// Now is the store's clock, as now() is the database's; nil means
	// time.Now.
	Now func() time.Time

	mu     sync.Mutex
	users  map[int64]User
	convs  map[int64]savedConv
	trips  map[int64][]Trip // trips not cancelled, by Telegram user ID
	lastID int64
}

// NewMemStore returns an empty store.
func NewMemStore() *MemStore {
	return &MemStore{users: map[int64]User{}, convs: map[int64]savedConv{}, trips: map[int64][]Trip{}}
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
	s.convs[telegramID] = savedConv{raw: raw, savedAt: s.now()}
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

func (s *MemStore) UpcomingTrips(_ context.Context, telegramID int64, now time.Time) ([]Trip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	trips := lo.FilterMap(s.trips[telegramID], func(t Trip, _ int) (Trip, bool) { return copyTrip(t), t.ArriveBy.After(now) })
	slices.SortStableFunc(trips, func(a, b Trip) int { return a.Plan.LatestDeparture.Compare(b.Plan.LatestDeparture) })
	return trips, nil
}

func (s *MemStore) Trip(_ context.Context, telegramID, tripID int64) (Trip, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := lo.Find(s.trips[telegramID], func(t Trip) bool { return t.ID == tripID })
	return copyTrip(t), ok, nil
}

func (s *MemStore) ScheduleTrip(_ context.Context, telegramID int64, t Trip) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[telegramID]; !ok {
		return 0, fmt.Errorf("no user with Telegram ID %d", telegramID)
	}
	now := s.now()
	if lo.CountBy(s.trips[telegramID], func(t Trip) bool { return t.Plan.LatestDeparture.After(now) }) >= MaxScheduledTrips {
		return 0, ErrTooManyTrips
	}
	s.lastID++
	t.ID = s.lastID
	s.trips[telegramID] = append(s.trips[telegramID], copyTrip(t))
	return t.ID, nil
}

func (s *MemStore) CancelTrip(_ context.Context, telegramID, tripID int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	trips := s.trips[telegramID]
	left := lo.Reject(trips, func(t Trip, _ int) bool { return t.ID == tripID })
	s.trips[telegramID] = left
	return len(left) < len(trips), nil
}

func (s *MemStore) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// copyTrip copies t's stations, so callers never share them with the store.
func copyTrip(t Trip) Trip {
	t.Plan.RailStations = slices.Clone(t.Plan.RailStations)
	return t
}

// copyUser copies u's home, so callers never share it with the store.
func copyUser(u User) User {
	if u.Home != nil {
		h := *u.Home
		u.Home = &h
	}
	return u
}
