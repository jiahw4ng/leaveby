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

const busRoute = "BUS:158:62071>62139|MRT:NE:NE12>NE17"

// A trip leaving by 12:17 with the default 15 min lead: alert at 12:02,
// "leave now" at 12:15.
func newTrip() jobs.Trip {
	return jobs.Trip{
		Trip: bot.Trip{
			ID:       tripID,
			From:     core.Place{Name: "Bartley"},
			To:       core.Place{Name: "Oasis"},
			ArriveBy: at(13, 0),
			Plan: core.TripPlan{
				RouteKey: busRoute, LatestDeparture: at(12, 17),
				SafeDeparture: at(12, 7), FirstBoardAt: at(12, 20), BoardDeadline: at(12, 20),
			},
			AlertAt: at(12, 2),
		},
		Status:     jobs.StatusScheduled,
		TelegramID: 42,
		ChatID:     chatID,
		FromHome:   true,
		LeadMin:    15,
		Prefs:      core.DefaultPrefs(),
	}
}

type harness struct {
	t      *testing.T
	store  *fakeStore
	sender *fakeSender
	clock  *clock.Fake
	re     *fakeRechecker
	worker *jobs.Worker
}

func newHarness(t *testing.T, now time.Time) *harness {
	h := &harness{
		t:      t,
		store:  &fakeStore{trips: map[int64]jobs.Trip{tripID: newTrip()}},
		sender: &fakeSender{},
		clock:  clock.NewFake(now),
		re:     &fakeRechecker{},
	}
	h.worker = &jobs.Worker{Store: h.store, Sender: h.sender, Rechecker: h.re, Clock: h.clock, Log: slog.New(slog.DiscardHandler)}
	return h
}

func (h *harness) trip() jobs.Trip { return h.store.trips[tripID] }

func (h *harness) update(f func(*jobs.Trip)) {
	tr := h.trip()
	f(&tr)
	h.store.trips[tripID] = tr
}

func (h *harness) work() error {
	return h.worker.Work(context.Background(), &river.Job[jobs.RecheckTripArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   jobs.RecheckTripArgs{TripID: tripID},
	})
}

// runAt runs the job at hh:mm and returns when it will run next.
func (h *harness) runAt(hh, mm int) time.Time {
	h.t.Helper()
	h.clock.Set(at(hh, mm))
	err := h.work()
	var s *rivertype.JobSnoozeError
	require.ErrorAs(h.t, err, &s, "the job goes on")
	return h.clock.Now().Add(s.Duration)
}

// moved makes the next recheck move the latest departure to leave.
func (h *harness) moved(outcome core.RecheckOutcome, leave time.Time, live bool) {
	p := h.trip().Plan
	p.LatestDeparture, p.FirstBoardAt = leave, leave.Add(3*time.Minute)
	h.re.result = &core.RecheckResult{Outcome: outcome, Plan: p, Live: live}
}

func TestFirstRun(t *testing.T) {
	p := core.TripPlan{LatestDeparture: at(12, 17)}
	// Leads up to 30 min first run 30 min before, then recheck until the
	// alert time.
	assert.Equal(t, at(11, 47), jobs.FirstRun(p, at(12, 2)), "a 15 min lead")
	assert.Equal(t, at(11, 47), jobs.FirstRun(p, at(12, 12)), "a 5 min lead")
	assert.Equal(t, at(11, 17), jobs.FirstRun(p, at(11, 17)), "a 60 min lead: at the alert time")
}

func TestWork_RechecksOnSchedule(t *testing.T) {
	h := newHarness(t, at(11, 47))
	assert.Equal(t, at(11, 52), h.runAt(11, 47), "every 5 min")
	assert.Equal(t, at(12, 2), h.runAt(11, 59), "or at the alert time if sooner")
	assert.Empty(t, h.sender.sent)
	assert.Len(t, h.store.checks, 2, "each recheck is recorded")
	assert.Equal(t, "unchanged", h.store.checks[0].Outcome)
	require.Len(t, h.re.inputs, 2)
	assert.Equal(t, core.RecheckInput{Plan: newTrip().Plan, To: newTrip().To.LatLng, ArriveBy: at(13, 0), Prefs: core.DefaultPrefs()}, h.re.inputs[0])
}

func TestWork_SendsTheAlert(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.re.result = &core.RecheckResult{Outcome: core.Unchanged, Plan: newTrip().Plan, Live: true, Notes: []string{"NEL delay"}}
	assert.Equal(t, at(12, 7), h.runAt(12, 2))

	require.Len(t, h.sender.sent, 1)
	assert.Equal(t, int64(chatID), h.sender.sent[0].chat)
	assert.Equal(t, bot.AlertMessage(newTrip().Trip, bot.AlertInfo{Live: true, Notes: []string{"NEL delay"}}, at(12, 2)), h.sender.sent[0].msg)
	assert.Equal(t, at(12, 2), h.trip().AlertSentAt)
	assert.Equal(t, 1, h.trip().AlertMessageID)

	h.runAt(12, 7)
	assert.Len(t, h.sender.sent, 1, "sent once")
}

func TestWork_AlertTimePassedSendsAtOnce(t *testing.T) {
	h := newHarness(t, at(12, 10)) // saved after the alert time, or the bot was down
	h.runAt(12, 10)
	assert.Len(t, h.sender.sent, 1)
}

func TestWork_UsesTheCurrentLeadTime(t *testing.T) {
	h := newHarness(t, at(11, 47))
	h.update(func(tr *jobs.Trip) { tr.LeadMin = 30 }) // changed in /prefs after saving
	h.runAt(11, 47)
	assert.Len(t, h.sender.sent, 1, "12:17 less 30 min is 11:47: due now")
}

func TestWork_WaitsUntilRechecksStart(t *testing.T) {
	h := newHarness(t, at(9, 0)) // run early, by a lead time changed in /prefs
	assert.Equal(t, at(11, 47), h.runAt(9, 0), "a 15 min lead: 30 min before")
	h.update(func(tr *jobs.Trip) { tr.LeadMin = 60 })
	assert.Equal(t, at(11, 17), h.runAt(9, 1), "a 60 min lead: at the alert time")
	assert.Empty(t, h.re.inputs, "no recheck yet")
	assert.Empty(t, h.sender.sent)

	h.runAt(11, 17)
	assert.Len(t, h.sender.sent, 1, "the alert, 60 min before")
}

func TestWork_FinalStretchRechecksEveryMinute(t *testing.T) {
	h := newHarness(t, at(12, 8))
	h.update(func(tr *jobs.Trip) { tr.AlertSentAt, tr.AlertMessageID = at(12, 2), 1 })
	assert.Equal(t, at(12, 9), h.runAt(12, 8))
}

func TestWork_LeaveNow(t *testing.T) {
	h := newHarness(t, at(12, 14))
	h.update(func(tr *jobs.Trip) { tr.AlertSentAt, tr.AlertMessageID = at(12, 2), 1 })
	assert.Equal(t, at(12, 15), h.runAt(12, 14), "leave now is due 2 min before")
	assert.Empty(t, h.sender.sent)

	assert.Equal(t, at(12, 16), h.runAt(12, 15))
	require.Len(t, h.sender.sent, 1)
	assert.Equal(t, bot.LeaveNowMessage(newTrip().Trip), h.sender.sent[0].msg)
	assert.Equal(t, at(12, 15), h.trip().LeaveNowSentAt)

	assert.Equal(t, at(12, 17), h.runAt(12, 16), "then until the latest departure")
	assert.Len(t, h.sender.sent, 1, "sent once")
}

func TestWork_AlertSentLateStandsInForLeaveNow(t *testing.T) {
	h := newHarness(t, at(12, 16))
	h.runAt(12, 16)
	assert.Len(t, h.sender.sent, 1, "only the alert, not leave now as well")
}

func TestWork_ExpiresTheTripAtItsLatestDeparture(t *testing.T) {
	h := newHarness(t, at(12, 17))
	require.NoError(t, h.work())
	assert.Equal(t, "expired", h.trip().Status)
	assert.Empty(t, h.re.inputs, "no recheck")
	assert.Empty(t, h.sender.sent)
}

func TestWork_EndsForTripsNoLongerScheduled(t *testing.T) {
	for _, status := range []string{"cancelled", "expired", "on_the_way", "missed"} {
		t.Run(status, func(t *testing.T) {
			h := newHarness(t, at(12, 2))
			h.update(func(tr *jobs.Trip) { tr.Status = status })
			require.NoError(t, h.work())
			assert.Empty(t, h.sender.sent)
			assert.Empty(t, h.re.inputs)
		})
	}
	t.Run("deleted", func(t *testing.T) {
		h := newHarness(t, at(12, 2))
		delete(h.store.trips, tripID)
		require.NoError(t, h.work())
		assert.Empty(t, h.sender.sent)
	})
}

func TestWork_MovedTimesAfterTheAlert(t *testing.T) {
	tests := []struct {
		name    string
		outcome core.RecheckOutcome
		leave   time.Time
		update  bool // an update with sound, besides the silent edit
	}{
		{"later", core.MovedLater, at(12, 19), false},
		{"slightly earlier", core.MovedEarlierSlightly, at(12, 16), false},
		{"earlier", core.MovedEarlier, at(12, 11), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, at(12, 5))
			h.update(func(tr *jobs.Trip) { tr.AlertSentAt, tr.AlertMessageID = at(12, 2), 1 })
			h.moved(tc.outcome, tc.leave, true)
			h.runAt(12, 5)

			tr := h.trip()
			assert.Equal(t, tc.leave, tr.Plan.LatestDeparture, "saved")
			assert.Equal(t, tc.leave.Add(-15*time.Minute), h.store.alertAt, "the alert time follows")
			require.Len(t, h.sender.edits, 1, "the alert is edited")
			assert.Equal(t, 1, h.sender.edits[0].id)
			assert.Contains(t, h.sender.edits[0].msg.Text, "<b>Leave by "+tc.leave.Format("15:04")+"</b>")
			assert.Contains(t, h.sender.edits[0].msg.Text, "📡 live")
			if tc.update {
				require.Len(t, h.sender.sent, 1)
				assert.Contains(t, h.sender.sent[0].msg.Text, "Leave earlier: by 12:11</b>, not 12:17")
			} else {
				assert.Empty(t, h.sender.sent)
			}
		})
	}
}

func TestWork_MovedEarlierBeforeTheAlertMovesItsTime(t *testing.T) {
	h := newHarness(t, at(11, 57))
	h.moved(core.MovedEarlier, at(12, 11), true) // alert now 11:56: passed
	h.runAt(11, 57)
	require.Len(t, h.sender.sent, 1, "the alert, at its new time, and no separate update")
	assert.Contains(t, h.sender.sent[0].msg.Text, "<b>Leave by 12:11</b>")
	assert.Empty(t, h.sender.edits)
}

func TestWork_Rerouted(t *testing.T) {
	newPlan := core.TripPlan{RouteKey: "BUS:146:62101>65009", LatestDeparture: at(12, 10), FirstBoardAt: at(12, 15)}
	reroute := func(h *harness) {
		h.re.result = &core.RecheckResult{
			Outcome: core.Rerouted, Full: true, Plan: newPlan, Reason: core.Disrupted,
			Disruption: core.TrainDisruption{Line: "NEL"}, Itinerary: core.Itinerary{End: at(12, 55)},
		}
	}

	t.Run("before the alert is due", func(t *testing.T) {
		h := newHarness(t, at(11, 50))
		reroute(h)
		assert.Equal(t, at(11, 55), h.runAt(11, 50), "the new alert time")
		require.Len(t, h.sender.sent, 1)
		assert.Contains(t, h.sender.sent[0].msg.Text, "🔀 <b>New route</b>: a disruption on the North East Line.")
		assert.Contains(t, h.sender.sent[0].msg.Text, "🏠 <b>Bartley</b>", "starts from home")
		assert.True(t, h.trip().AlertSentAt.IsZero(), "the alert is still to come")
		assert.Equal(t, newPlan, h.trip().Plan)
		assert.True(t, h.store.checks[0].Full)
	})
	t.Run("when the alert is due", func(t *testing.T) {
		h := newHarness(t, at(12, 0))
		reroute(h)
		h.runAt(12, 0)
		require.Len(t, h.sender.sent, 1, "the new route stands in for the alert")
		assert.Contains(t, h.sender.sent[0].msg.Text, "New route")
		assert.Equal(t, at(12, 0), h.trip().AlertSentAt)
	})
	t.Run("after the alert", func(t *testing.T) {
		h := newHarness(t, at(12, 5))
		h.update(func(tr *jobs.Trip) { tr.AlertSentAt, tr.AlertMessageID = at(12, 2), 1 })
		reroute(h)
		h.runAt(12, 5)
		require.Len(t, h.sender.edits, 1, "the alert shows the new route")
		assert.Contains(t, h.sender.edits[0].msg.Text, "🚌 146")
		require.Len(t, h.sender.sent, 1)
		assert.Contains(t, h.sender.sent[0].msg.Text, "New route")
	})
}

func TestWork_NoOnTimeOptionSendsTheFallbackAndEnds(t *testing.T) {
	h := newHarness(t, at(12, 5))
	h.re.result = &core.RecheckResult{Outcome: core.NoOnTime, Plan: newTrip().Plan, Reason: core.BusLate}
	require.NoError(t, h.work(), "the job ends")
	require.Len(t, h.sender.sent, 1)
	assert.Contains(t, h.sender.sent[0].msg.Text, "No public transport gets you to Oasis from Bartley by 13:00 now")
	assert.Equal(t, at(12, 5), h.trip().FallbackSentAt)
	assert.Equal(t, "expired", h.trip().Status)
}

func TestWork_FallbackIsSentOnce(t *testing.T) {
	// Recorded as sent, but the trip was not expired: the retry only ends it.
	h := newHarness(t, at(12, 5))
	h.update(func(tr *jobs.Trip) { tr.FallbackSentAt = at(12, 4) })
	h.re.result = &core.RecheckResult{Outcome: core.NoOnTime, Plan: newTrip().Plan}
	require.NoError(t, h.work())
	assert.Empty(t, h.sender.sent)
	assert.Equal(t, "expired", h.trip().Status)
}

func TestWork_FailedSendRetries(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.sender.fail = true
	err := h.work()
	require.Error(t, err)
	var s *rivertype.JobSnoozeError
	require.NotErrorAs(t, err, &s, "an error, so river retries with backoff")
	assert.True(t, h.trip().AlertSentAt.IsZero())

	h.sender.fail = false
	h.runAt(12, 2)
	assert.Len(t, h.sender.sent, 1)
}

func TestWork_FailedRecordRetries(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.store.failMark = true
	require.Error(t, h.work())
	assert.Len(t, h.sender.sent, 1, "sent before recording: a retry may send it again, but it is never lost")
}

func TestWork_FailedCheckRecordIsNotFatal(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.store.failCheck = true
	h.runAt(12, 2)
	assert.Len(t, h.sender.sent, 1)
}

// replan plans the trip again, to leave at leave, as a moved place does.
func (h *harness) replan(leave time.Time) func() {
	return func() {
		h.update(func(tr *jobs.Trip) {
			tr.Version++
			tr.Plan = core.TripPlan{RouteKey: "BUS:10:75009>75019", LatestDeparture: leave, FirstBoardAt: leave}
			tr.Trip.AlertAt = tr.AlertAt()
			tr.AlertSentAt, tr.AlertMessageID, tr.LeaveNowSentAt = time.Time{}, 0, time.Time{}
		})
	}
}

func TestWork_ReplannedDuringTheRecheckStartsOver(t *testing.T) {
	for name, outcome := range map[string]core.RecheckOutcome{
		"unchanged": core.Unchanged, "rerouted": core.Rerouted, "nothing on time": core.NoOnTime,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, at(12, 2)) // the old alert is due
			h.re.result = &core.RecheckResult{Outcome: outcome, Plan: newTrip().Plan}
			h.re.during = h.replan(at(14, 0))
			assert.Equal(t, at(12, 2), h.runAt(12, 2), "runs again at once")
			assert.Empty(t, h.sender.sent, "nothing about the old plan")
			assert.Equal(t, "BUS:10:75009>75019", h.trip().Plan.RouteKey)
			assert.Equal(t, jobs.StatusScheduled, h.trip().Status)

			assert.Equal(t, at(13, 30), h.runAt(12, 2), "waits for the new times")
		})
	}
}

func TestWork_ReplannedDuringTheSendAlertsAgain(t *testing.T) {
	h := newHarness(t, at(12, 2))
	h.sender.during = h.replan(at(12, 10))
	assert.Equal(t, at(12, 2), h.runAt(12, 2), "runs again at once")
	assert.True(t, h.trip().AlertSentAt.IsZero(), "the alert sent was for the old plan")
	h.runAt(12, 2)
	require.Len(t, h.sender.sent, 2)
	assert.Contains(t, h.sender.sent[1].msg.Text, "Leave by 12:10")
	assert.False(t, h.trip().AlertSentAt.IsZero())
}

// fakeRechecker returns result, or the plan unchanged.
type fakeRechecker struct {
	result *core.RecheckResult
	inputs []core.RecheckInput
	during func() // run once, during the next recheck
}

func (f *fakeRechecker) Recheck(_ context.Context, in core.RecheckInput) core.RecheckResult {
	f.inputs = append(f.inputs, in)
	if f.during != nil {
		f.during()
		f.during = nil
	}
	if f.result != nil {
		return *f.result
	}
	return core.RecheckResult{Outcome: core.Unchanged, Plan: in.Plan}
}

type fakeStore struct {
	trips     map[int64]jobs.Trip
	checks    []jobs.Check
	alertAt   time.Time // as last saved by UpdateTripPlan
	failMark  bool
	failCheck bool
}

func (f *fakeStore) TripForRecheck(_ context.Context, id int64) (jobs.Trip, bool, error) {
	t, ok := f.trips[id]
	return t, ok, nil
}

// change applies fn to the trip, if version is still the trip's.
func (f *fakeStore) change(id int64, version int, fn func(*jobs.Trip)) error {
	t := f.trips[id]
	if t.Version != version {
		return jobs.ErrTripReplanned
	}
	fn(&t)
	f.trips[id] = t
	return nil
}

func (f *fakeStore) UpdateTripPlan(_ context.Context, id int64, version int, p core.TripPlan, alertAt time.Time) error {
	f.alertAt = alertAt
	return f.change(id, version, func(t *jobs.Trip) { t.Plan, t.Trip.AlertAt = p, alertAt })
}

func (f *fakeStore) RecordCheck(_ context.Context, _ int64, c jobs.Check) error {
	if f.failCheck {
		return errors.New("database down")
	}
	f.checks = append(f.checks, c)
	return nil
}

func (f *fakeStore) MarkAlertSent(_ context.Context, id int64, version int, messageID int, at time.Time) error {
	if f.failMark {
		return errors.New("database down")
	}
	return f.change(id, version, func(t *jobs.Trip) { t.AlertSentAt, t.AlertMessageID = at, messageID })
}

func (f *fakeStore) MarkLeaveNowSent(_ context.Context, id int64, version int, at time.Time) error {
	return f.change(id, version, func(t *jobs.Trip) { t.LeaveNowSentAt = at })
}

func (f *fakeStore) MarkFallbackSent(_ context.Context, id int64, version int, at time.Time) error {
	return f.change(id, version, func(t *jobs.Trip) { t.FallbackSentAt = at })
}

func (f *fakeStore) ExpireTrip(_ context.Context, id int64, version int) error {
	return f.change(id, version, func(t *jobs.Trip) { t.Status = "expired" })
}

type sent struct {
	chat int64
	msg  bot.Message
}

type edit struct {
	id  int
	msg bot.Message
}

type fakeSender struct {
	during func() // run once, during the next send
	sent   []sent
	edits  []edit
	fail   bool
}

func (f *fakeSender) Send(_ context.Context, chat int64, m bot.Message) (int, error) {
	if f.fail {
		return 0, errors.New("telegram down")
	}
	f.sent = append(f.sent, sent{chat, m})
	if f.during != nil {
		f.during()
		f.during = nil
	}
	return len(f.sent), nil
}

func (f *fakeSender) Edit(_ context.Context, _ int64, id int, m bot.Message) error {
	f.edits = append(f.edits, edit{id, m})
	return nil
}

func (f *fakeSender) RemoveButtons(context.Context, int64, int) error { return nil }
