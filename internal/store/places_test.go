package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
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
	assert.Empty(t, inUse)
	saved, err = s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Len(t, saved, 1, "not user 6's to delete")

	inUse, err = s.DeletePlace(ctx, 5, id, time.Now())
	require.NoError(t, err)
	assert.Empty(t, inUse)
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
		for _, tr := range trips {
			ids = append(ids, tr.ID)
		}
		return ids
	}
	assert.Equal(t, []int64{sooner, later}, using(now))
	_, err = s.CancelTrip(ctx, 5, sooner)
	require.NoError(t, err)
	require.NoError(t, s.ExpireTrip(ctx, later))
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
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))
	id, err := s.SavePlace(ctx, 5, "Work", oasis)
	require.NoError(t, err)
	work := oasis
	work.SavedID = id
	latest := time.Now().Add(time.Hour)
	schedule := func(from, to core.Place) int64 {
		t.Helper()
		trip, err := s.ScheduleTrip(ctx, 5, bot.Trip{
			From: from, To: to, ArriveBy: latest.Add(time.Hour),
			Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
		})
		require.NoError(t, err)
		return trip
	}
	there, back := schedule(bartley, work), schedule(work, bartley)

	ok, err := s.MovePlace(ctx, 6, id, bartley)
	require.NoError(t, err)
	assert.False(t, ok, "another user's place")
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM trips WHERE $1 IN (origin_place_id, dest_place_id)`, id), "nothing changed")

	mall := core.Place{Name: "TAMPINES MALL", Address: "4 TAMPINES CENTRAL 5", LatLng: core.LatLng{Lat: 1.3525, Lng: 103.9447}}
	ok, err = s.MovePlace(ctx, 5, id, mall)
	require.NoError(t, err)
	assert.True(t, ok)
	mall.SavedID = id
	saved, err := s.SavedPlaces(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, []core.SavedPlace{{ID: id, Label: "Work", Place: mall}}, saved)

	got, _, err := s.Trip(ctx, 5, there)
	require.NoError(t, err)
	assert.Equal(t, bartley, got.From)
	assert.Equal(t, oasis, got.To, "planned to the old location")
	got, _, err = s.Trip(ctx, 5, back)
	require.NoError(t, err)
	assert.Equal(t, oasis, got.From)
	assert.Equal(t, bartley, got.To)

	inUse, err := s.DeletePlace(ctx, 5, id, time.Now())
	require.NoError(t, err)
	assert.Empty(t, inUse, "no trip uses it now")
	ok, err = s.MovePlace(ctx, 5, id, oasis)
	require.NoError(t, err)
	assert.False(t, ok, "deleted")
}
