package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

func TestSavedPlaces(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, err := s.SavePlace(ctx, 5, "Work", oasis)
	require.Error(t, err, "no user")
	home := bartley
	u := bot.NewUser(5, 50)
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))

	id, err := s.SavePlace(ctx, 5, "Work", oasis)
	require.NoError(t, err)
	want := oasis
	want.SavedID = id
	saved, err := s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, []core.SavedPlace{{ID: id, Label: "Work", Place: want}}, saved, "home is not one")

	_, err = s.SavePlace(ctx, 5, "WORK", bartley)
	require.ErrorIs(t, err, bot.ErrLabelTaken)
	_, err = s.SavePlace(ctx, 6, "Work", oasis)
	require.NoError(t, err, "another user's label")
	_, err = pool.Exec(ctx, `UPDATE places SET saved_label = 'work' WHERE saved_label IS NULL`)
	assertViolation(t, "23505", err)

	inUse, err := s.DeletePlace(ctx, 6, id, time.Now())
	require.NoError(t, err)
	assert.False(t, inUse.Any())
	saved, err = s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Len(t, saved, 1, "not user 6's to delete")

	inUse, err = s.DeletePlace(ctx, 5, id, time.Now())
	require.NoError(t, err)
	assert.False(t, inUse.Any())
	_, err = s.SavePlace(ctx, 5, "work", oasis)
	require.NoError(t, err, "the label is free again")
}

func TestSavePlace_Limit(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	for i := range bot.MaxSavedPlaces {
		_, err := s.SavePlace(ctx, 5, fmt.Sprintf("Place %d", i), oasis)
		require.NoError(t, err)
	}
	_, err := s.SavePlace(ctx, 5, "One more", oasis)
	require.ErrorIs(t, err, bot.ErrTooManyPlaces)
}

func TestDeletePlace_InUse(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	id, err := s.SavePlace(ctx, 5, "Work", oasis)
	require.NoError(t, err)
	work := oasis
	work.SavedID = id

	now := time.Now()
	schedule := func(from, to core.Place, latest time.Time) int64 {
		t.Helper()
		trip, err := s.ScheduleTrip(ctx, 5, bot.Trip{
			From: from, To: to, ArriveBy: latest.Add(40 * time.Minute),
			Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
		})
		require.NoError(t, err)
		return trip
	}
	later := schedule(work, bartley, now.Add(2*time.Hour))
	sooner := schedule(bartley, work, now.Add(time.Hour))
	schedule(bartley, oasis, now.Add(time.Hour)) // the same spot, not the saved place
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM trips WHERE $1 IN (origin_place_id, dest_place_id)`, id), "on the place's own row")

	using := func(now time.Time) []int64 {
		t.Helper()
		trips, err := s.DeletePlace(ctx, 5, id, now)
		require.NoError(t, err)
		ids := []int64{}
		for _, tr := range trips.Trips {
			ids = append(ids, tr.ID)
		}
		return ids
	}
	assert.Equal(t, []int64{sooner, later}, using(now))
	_, err = s.CancelTrip(ctx, 5, sooner)
	require.NoError(t, err)
	require.NoError(t, s.ExpireTrip(ctx, later, 0))
	assert.Equal(t, []int64{later}, using(now.Add(150*time.Minute)), "under way")
	saved, err := s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	require.Len(t, saved, 1)

	assert.Empty(t, using(now.Add(161*time.Minute)), "arrived")
	saved, err = s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Empty(t, saved)

	// A place deleted after it was chosen still names the trip's end.
	last := schedule(bartley, work, now.Add(time.Hour))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM trips WHERE id = $1 AND dest_place_id = $2`, last, id))
}

// A saved place's ID that is not the user's never links their trip to it.
func TestScheduleTrip_AnotherUsersPlace(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))
	id, err := s.SavePlace(ctx, 6, "Work", oasis)
	require.NoError(t, err)
	work := oasis
	work.SavedID = id
	latest := time.Now().Add(time.Hour)
	trip, err := s.ScheduleTrip(ctx, 5, bot.Trip{
		From: bartley, To: work, ArriveBy: latest.Add(time.Hour),
		Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, count(t, pool, `SELECT count(*) FROM trips WHERE id = $1 AND dest_place_id = $2`, trip, id))
}

func TestRenamePlace(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))
	id, err := s.SavePlace(ctx, 5, "work", oasis)
	require.NoError(t, err)
	_, err = s.SavePlace(ctx, 5, "Gym", bartley)
	require.NoError(t, err)

	_, err = s.RenamePlace(ctx, 5, id, "GYM")
	require.ErrorIs(t, err, bot.ErrLabelTaken)
	ok, err := s.RenamePlace(ctx, 6, id, "Mine")
	require.NoError(t, err)
	assert.False(t, ok, "another user's place")
	ok, err = s.RenamePlace(ctx, 5, id, "Work")
	require.NoError(t, err)
	assert.True(t, ok, "its own label in another case")
	saved, err := s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, "Work", saved[0].Label)

	_, err = s.DeletePlace(ctx, 5, id, time.Now())
	require.NoError(t, err)
	ok, err = s.RenamePlace(ctx, 5, id, "Back")
	require.NoError(t, err)
	assert.False(t, ok, "deleted")
}

func TestMovePlace(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	u := bot.NewUser(5, 50)
	home := bartley
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))
	id, err := s.SavePlace(ctx, 5, "Work", oasis)
	require.NoError(t, err)
	work := oasis
	work.SavedID = id
	latest := time.Now().In(clock.SGT).Add(3 * time.Hour).Truncate(time.Second)
	schedule := func(from, to core.Place) int64 {
		t.Helper()
		trip, err := s.ScheduleTrip(ctx, 5, bot.Trip{
			From: from, To: to, ArriveBy: latest.Add(time.Hour),
			Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
		})
		require.NoError(t, err)
		return trip
	}
	get := func(id int64) bot.Trip {
		t.Helper()
		got, ok, err := s.Trip(ctx, 5, id)
		require.NoError(t, err)
		require.True(t, ok)
		return got
	}
	using := func(placeID int64) []int64 {
		t.Helper()
		use, err := s.PlaceUse(ctx, 5, placeID, time.Now())
		require.NoError(t, err)
		return lo.Map(use.Trips, func(tr bot.Trip, _ int) int64 { return tr.ID })
	}
	there, back := schedule(home, work), schedule(work, home)
	elsewhere := schedule(core.Place{Name: "X", LatLng: core.LatLng{Lat: 1.3, Lng: 103.8}}, home)
	assert.ElementsMatch(t, []int64{there, back}, using(id))
	assert.ElementsMatch(t, []int64{there, back, elsewhere}, using(0), "home")
	require.NoError(t, s.MarkAlertSent(ctx, there, 0, 9, time.Now()))
	require.NoError(t, s.MarkLeaveNowSent(ctx, there, 0, time.Now()))

	mall := core.Place{Name: "TAMPINES MALL", Address: "4 TAMPINES CENTRAL 5", LatLng: core.LatLng{Lat: 1.3525, Lng: 103.9447}}
	ok, err := s.MovePlace(ctx, 6, id, mall, []bot.Trip{get(there)})
	require.NoError(t, err)
	assert.False(t, ok, "another user's place")
	assert.ElementsMatch(t, []int64{there, back}, using(id), "nothing changed")

	// The trip there follows; the trip back, not planned again, does not.
	replanned := get(there)
	replanned.Plan.RouteKey = "BUS:10:75009>75019"
	replanned.Plan.LatestDeparture = latest.Add(-time.Hour)
	replanned.AlertAt = latest.Add(-75 * time.Minute)
	ok, err = s.MovePlace(ctx, 5, id, mall, []bot.Trip{replanned})
	require.NoError(t, err)
	assert.True(t, ok)
	savedMall := mall
	savedMall.SavedID = id
	saved, err := s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, []core.SavedPlace{{ID: id, Label: "Work", Place: savedMall}}, saved)

	got := get(there)
	assert.Equal(t, mall, got.To)
	assert.Equal(t, "BUS:10:75009>75019", got.Plan.RouteKey)
	assert.True(t, replanned.Plan.LatestDeparture.Equal(got.Plan.LatestDeparture))
	assert.True(t, replanned.AlertAt.Equal(got.AlertAt))
	forJob, _, err := s.TripForRecheck(ctx, there)
	require.NoError(t, err)
	assert.Zero(t, forJob.AlertSentAt, "the alert is due again")
	assert.Zero(t, forJob.AlertMessageID)
	assert.Zero(t, forJob.LeaveNowSentAt)
	assert.Equal(t, 3, count(t, pool, `SELECT count(*) FROM river_job`), "the same jobs")
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM river_job
		WHERE state = 'available' AND scheduled_at <= now() AND args->>'trip_id' = $1`, itoa(there)), "its job runs at once, for the new times")
	assert.Equal(t, oasis, get(back).From, "keeps the old location")
	assert.Equal(t, []int64{there}, using(id))

	// A trip cancelled since it was planned again stays cancelled.
	_, err = s.CancelTrip(ctx, 5, there)
	require.NoError(t, err)
	ok, err = s.MovePlace(ctx, 5, id, oasis, []bot.Trip{got})
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "cancelled", status(t, pool, there))

	inUse, err := s.DeletePlace(ctx, 5, id, time.Now())
	require.NoError(t, err)
	assert.False(t, inUse.Any(), "no trip uses it now")
	ok, err = s.MovePlace(ctx, 5, id, oasis, nil)
	require.NoError(t, err)
	assert.False(t, ok, "deleted")
}

func TestMovePlace_Home(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	ok, err := s.MovePlace(ctx, 5, 0, oasis, nil)
	require.NoError(t, err)
	assert.False(t, ok, "no home yet")
	use, err := s.PlaceUse(ctx, 5, 0, time.Now())
	require.NoError(t, err)
	assert.False(t, use.Any())

	u := bot.NewUser(5, 50)
	home := bartley
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))
	latest := time.Now().Add(3 * time.Hour)
	mall := core.Place{Name: "TAMPINES MALL", LatLng: core.LatLng{Lat: 1.3525, Lng: 103.9447}}
	id, err := s.ScheduleTrip(ctx, 5, bot.Trip{
		From: home, To: mall, ArriveBy: latest.Add(time.Hour),
		Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
	})
	require.NoError(t, err)
	trip, _, err := s.Trip(ctx, 5, id)
	require.NoError(t, err)

	ok, err = s.MovePlace(ctx, 5, 0, oasis, []bot.Trip{trip})
	require.NoError(t, err)
	assert.True(t, ok)
	got, _, err := s.User(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, oasis, *got.Home)
	trip, _, err = s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.Equal(t, oasis, trip.From)
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM places`), "home keeps its row")

	// Saving the user with another home moves it too, but not the trip.
	got.Home = &home
	require.NoError(t, s.SaveUser(ctx, got))
	trip, _, err = s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.Equal(t, oasis, trip.From)
	assert.Equal(t, 3, count(t, pool, `SELECT count(*) FROM places`))
}
