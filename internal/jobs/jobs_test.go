package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/jobs"
)

const (
	tripID = 7
	chatID = 4242
)

// at returns hh:mm on 17 Dec 2026 in SGT.
func at(hh, mm int) time.Time { return time.Date(2026, 12, 17, hh, mm, 0, 0, clock.SGT) }

// A trip leaving by 12:17 with the default 15 min lead: alert at 12:02.
func newTrip() jobs.Trip {
	return jobs.Trip{
		Trip: bot.Trip{
			ID:       tripID,
			From:     core.Place{Name: "Bartley"},
			To:       core.Place{Name: "Oasis"},
			ArriveBy: at(13, 0),
			Plan: core.TripPlan{
				RouteKey: "BUS:158:62071>62139|MRT:NE:NE12>NE17", LatestDeparture: at(12, 17),
				SafeDeparture: at(12, 7), FirstBoardAt: at(12, 20),
			},
			AlertAt: at(12, 2),
		},
		Status:     jobs.StatusScheduled,
		TelegramID: 42,
		ChatID:     chatID,
		LeadMin:    15,
	}
}

type harness struct {
	t      *testing.T
	store  *fakeStore
	sender *fakeSender
	clock  *clock.Fake
	worker *jobs.Worker
}

func newHarness(t *testing.T, now time.Time) *harness {
	h := &harness{t: t, store: &fakeStore{trips: map[int64]jobs.Trip{}}, sender: &fakeSender{}, clock: clock.NewFake(now)}
	h.store.trips[tripID] = newTrip()
	h.worker = &jobs.Worker{Store: h.store, Sender: h.sender, Clock: h.clock, Log: slog.New(slog.DiscardHandler)}
	return h
}

func (h *harness) work() error {
	return h.worker.Work(context.Background(), &river.Job[jobs.RecheckTripArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   jobs.RecheckTripArgs{TripID: tripID},
	})
}

// snoozed fails unless err snoozes the job for want.
func snoozed(t *testing.T, err error, want time.Duration) {
	t.Helper()
	var s *rivertype.JobSnoozeError
	require.ErrorAs(t, err, &s)
	assert.Equal(t, want, s.Duration)
}

func TestFirstRun(t *testing.T) {
	p := core.TripPlan{LatestDeparture: at(12, 17)}
	// Leads up to 30 min first run 30 min before, then wait for the alert
	// time, so a longer lead set in /prefs meanwhile still applies.
	assert.Equal(t, at(11, 47), jobs.FirstRun(p, at(12, 2)), "a 15 min lead")
	assert.Equal(t, at(11, 47), jobs.FirstRun(p, at(12, 12)), "a 5 min lead")
	assert.Equal(t, at(11, 17), jobs.FirstRun(p, at(11, 17)), "a 60 min lead: at the alert time")
}

func TestWork_WaitsForTheAlertTime(t *testing.T) {
	h := newHarness(t, at(11, 47))
	snoozed(t, h.work(), 5*time.Minute) // at most 5 min, to pick up a new lead time
	h.clock.Set(at(11, 59))
	snoozed(t, h.work(), 3*time.Minute)
	assert.Empty(t, h.sender.sent)
}

func TestWork_SendsTheAlert(t *testing.T) {
	h := newHarness(t, at(12, 2))
	snoozed(t, h.work(), 15*time.Minute) // until the latest departure, to expire the trip

	require.Len(t, h.sender.sent, 1)
	m := h.sender.sent[0]
	assert.Equal(t, int64(chatID), m.chat)
	assert.Equal(t, bot.AlertMessage(newTrip().Trip, at(12, 2)), m.msg)
	tr := h.store.trips[tripID]
	assert.Equal(t, at(12, 2), tr.AlertSentAt)
	assert.Equal(t, 1, h.store.messageID)

	// A later run, as after a retry, does not send it again.
	h.clock.Set(at(12, 10))
	snoozed(t, h.work(), 7*time.Minute)
	assert.Len(t, h.sender.sent, 1)
}

func TestWork_AlertTimePassedSendsAtOnce(t *testing.T) {
	h := newHarness(t, at(12, 10)) // saved after the alert time, or the bot was down
	snoozed(t, h.work(), 7*time.Minute)
	assert.Len(t, h.sender.sent, 1)
}

func TestWork_UsesTheCurrentLeadTime(t *testing.T) {
	h := newHarness(t, at(11, 47))
	tr := h.store.trips[tripID]
	tr.LeadMin = 30 // changed in /prefs after the trip was saved
	h.store.trips[tripID] = tr
	require.NoError(t, ignoreSnooze(h.work()))
	assert.Len(t, h.sender.sent, 1, "12:17 less 30 min is 11:47: due now")
}

func TestWork_ExpiresTheTripAtItsLatestDeparture(t *testing.T) {
	h := newHarness(t, at(12, 17))
	require.NoError(t, h.work())
	assert.True(t, h.store.expired)
	assert.Empty(t, h.sender.sent, "too late for an alert")
}

func TestWork_EndsForTripsNoLongerScheduled(t *testing.T) {
	for _, status := range []string{"cancelled", "expired", "on_the_way", "missed"} {
		t.Run(status, func(t *testing.T) {
			h := newHarness(t, at(12, 2))
			tr := h.store.trips[tripID]
			tr.Status = status
			h.store.trips[tripID] = tr
			require.NoError(t, h.work())
			assert.Empty(t, h.sender.sent)
		})
	}
	t.Run("deleted", func(t *testing.T) {
		h := newHarness(t, at(12, 2))
		delete(h.store.trips, tripID)
		require.NoError(t, h.work())
		assert.Empty(t, h.sender.sent)
	})
}

func TestWork_FailedSendRetries(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.sender.fail = true
	err := h.work()
	require.Error(t, err)
	var s *rivertype.JobSnoozeError
	require.NotErrorAs(t, err, &s, "an error, so river retries with backoff")
	assert.True(t, h.store.trips[tripID].AlertSentAt.IsZero())

	h.sender.fail = false
	snoozed(t, h.work(), 15*time.Minute)
	assert.Len(t, h.sender.sent, 1)
}

func TestWork_FailedRecordRetries(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.store.failMark = true
	require.Error(t, h.work())
	assert.Len(t, h.sender.sent, 1, "sent before recording: a retry may send it again, but it is never lost")
}

func ignoreSnooze(err error) error {
	var s *rivertype.JobSnoozeError
	if errors.As(err, &s) {
		return nil
	}
	return err
}

type fakeStore struct {
	trips     map[int64]jobs.Trip
	messageID int
	expired   bool
	failMark  bool
}

func (f *fakeStore) TripForRecheck(_ context.Context, id int64) (jobs.Trip, bool, error) {
	t, ok := f.trips[id]
	return t, ok, nil
}

func (f *fakeStore) MarkAlertSent(_ context.Context, id int64, messageID int, at time.Time) error {
	if f.failMark {
		return errors.New("database down")
	}
	t := f.trips[id]
	t.AlertSentAt = at
	f.trips[id] = t
	f.messageID = messageID
	return nil
}

func (f *fakeStore) ExpireTrip(_ context.Context, id int64) error {
	f.expired = true
	t := f.trips[id]
	t.Status = "expired"
	f.trips[id] = t
	return nil
}

type sent struct {
	chat int64
	msg  bot.Message
}

type fakeSender struct {
	sent []sent
	fail bool
}

func (f *fakeSender) Send(_ context.Context, chat int64, m bot.Message) (int, error) {
	if f.fail {
		return 0, errors.New("telegram down")
	}
	f.sent = append(f.sent, sent{chat, m})
	return len(f.sent), nil
}

func (f *fakeSender) Edit(context.Context, int64, int, bot.Message) error { return nil }

func (f *fakeSender) RemoveButtons(context.Context, int64, int) error { return nil }
