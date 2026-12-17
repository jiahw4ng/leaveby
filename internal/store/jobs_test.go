package store_test

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/store"
)

// scheduleTrip saves a user with a trip leaving at latest, alerting
// 15 min before.
func scheduleTrip(t *testing.T, s *store.Store, latest time.Time) (bot.Trip, int64) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	trip := bot.Trip{
		From: bartley, To: oasis, ArriveBy: latest.Add(40 * time.Minute),
		Plan: core.TripPlan{
			RouteKey: "BUS:158:62071>62139", LatestDeparture: latest,
			SafeDeparture: latest.Add(-10 * time.Minute), FirstBoardAt: latest.Add(3 * time.Minute),
		},
		AlertAt: latest.Add(-15 * time.Minute),
	}
	id, err := s.ScheduleTrip(ctx, 5, trip)
	require.NoError(t, err)
	trip.ID = id
	return trip, id
}

func TestScheduleTrip_InsertsItsJob(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	latest := time.Now().In(clock.SGT).Add(2 * time.Hour).Truncate(time.Second)
	_, id := scheduleTrip(t, s, latest)

	var args string
	var scheduledAt time.Time
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT args::text, scheduled_at FROM river_job WHERE kind = 'recheck_trip'`).Scan(&args, &scheduledAt))
	assert.JSONEq(t, `{"trip_id": `+itoa(id)+`}`, args)
	assert.WithinDuration(t, latest.Add(-30*time.Minute), scheduledAt, time.Second, "30 min before, the earlier of that and the alert time")

	// Replacing the trip adds the new trip's job; the old one's finds its
	// trip cancelled and ends.
	_, id2 := scheduleTrip(t, s, latest.Add(time.Hour))
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM river_job`))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM river_job WHERE args->>'trip_id' = $1`, itoa(id2)))
}

func TestTripForRecheck(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, ok, err := s.TripForRecheck(ctx, 99)
	require.NoError(t, err)
	assert.False(t, ok)

	latest := time.Now().In(clock.SGT).Add(time.Hour).Truncate(time.Second)
	trip, id := scheduleTrip(t, s, latest)
	got, ok, err := s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	require.True(t, ok)
	trip.Plan.RailStations = []string{}
	assert.Equal(t, jobs.Trip{Trip: trip, Status: "scheduled", TelegramID: 5, ChatID: 50, LeadMin: bot.DefaultLeadMin}, got)

	sentAt := latest.Add(-15 * time.Minute)
	require.NoError(t, s.MarkAlertSent(ctx, id, 321, sentAt))
	got, _, err = s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	assert.True(t, sentAt.Equal(got.AlertSentAt))
	assert.Equal(t, 321, count(t, pool, `SELECT alert_message_id FROM trips WHERE id = $1`, id))

	require.NoError(t, s.ExpireTrip(ctx, id))
	assert.Equal(t, "expired", status(t, pool, id))
	_, ok, err = s.ScheduledTrip(ctx, 5)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestExpireTrip_KeepsAnEndedTrip(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, id := scheduleTrip(t, s, time.Now().Add(time.Hour))
	_, err := pool.Exec(ctx, `UPDATE trips SET status = 'cancelled' WHERE id = $1`, id)
	require.NoError(t, err)
	require.NoError(t, s.ExpireTrip(ctx, id))
	assert.Equal(t, "cancelled", status(t, pool, id))
}

// TestAlert_EndToEnd runs the real river worker: a trip saved after its
// alert time gets its alert straight away.
func TestAlert_EndToEnd(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	sender := &recordingSender{sent: make(chan bot.Message, 1)}
	worker, err := jobs.NewClient(s.Pool(), &jobs.Worker{Store: s, Sender: sender, Clock: clock.Real{}, Log: quiet}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, worker.Start(ctx))
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })

	_, id := scheduleTrip(t, s, time.Now().Add(10*time.Minute)) // alert time 5 min ago
	select {
	case m := <-sender.sent:
		assert.Contains(t, m.Text, "⏰ <b>Leave by")
		assert.Contains(t, m.Text, "🚌 158")
	case <-time.After(15 * time.Second):
		t.Fatal("no alert sent")
	}
	require.Eventually(t, func() bool {
		return count(t, pool, `SELECT count(*) FROM trips WHERE id = $1 AND alert_sent_at IS NOT NULL`, id) == 1
	}, 5*time.Second, 50*time.Millisecond)
	require.Eventually(t, func() bool {
		return count(t, pool, `SELECT count(*) FROM river_job WHERE state = 'scheduled'`) == 1
	}, 5*time.Second, 50*time.Millisecond, "snoozed until the latest departure, to expire the trip")
}

type recordingSender struct {
	mu   sync.Mutex
	sent chan bot.Message
	n    int
}

func (r *recordingSender) Send(_ context.Context, chat int64, m bot.Message) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	r.sent <- m
	return r.n, nil
}

func (r *recordingSender) Edit(context.Context, int64, int, bot.Message) error { return nil }

func (r *recordingSender) RemoveButtons(context.Context, int64, int) error { return nil }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
