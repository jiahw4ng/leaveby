package store_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/store"
)

// One throwaway Postgres serves the whole package. Tests share it, so none
// runs in parallel; each starts from empty tables.
var pg struct {
	once sync.Once
	ctr  *postgres.PostgresContainer
	url  string
	err  error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if pg.ctr != nil {
		_ = pg.ctr.Terminate(context.Background())
	}
	os.Exit(code)
}

func databaseURL(t *testing.T) string {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	pg.once.Do(func() {
		ctx := context.Background()
		pg.ctr, pg.err = postgres.Run(ctx, "postgres:17",
			postgres.WithDatabase("leaveby"),
			postgres.WithUsername("leaveby"),
			postgres.WithPassword("leaveby"),
			postgres.BasicWaitStrategies(),
		)
		if pg.err == nil {
			pg.url, pg.err = pg.ctr.ConnectionString(ctx, "sslmode=disable")
		}
	})
	require.NoError(t, pg.err, "start postgres")
	return pg.url
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// open returns a migrated store over empty tables, and a raw pool for
// checking rows directly.
func open(t *testing.T) (*store.Store, *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	url := databaseURL(t)
	s, err := store.Open(ctx, url, quiet)
	require.NoError(t, err)
	t.Cleanup(s.Close)
	pool, err := pgxpool.New(ctx, url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	_, err = pool.Exec(ctx, `TRUNCATE users, places, trips, trip_checks, conversations, api_tokens, river_job RESTART IDENTITY CASCADE`)
	require.NoError(t, err)
	return s, pool
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

var (
	bartley = core.Place{Name: "Bartley MRT Station", Address: "Bartley Road", PostalCode: "539000", LatLng: core.LatLng{Lat: 1.342763, Lng: 103.879753}}
	oasis   = core.Place{Name: "Oasis LRT", LatLng: core.LatLng{Lat: 1.40236, Lng: 103.91271}}
)

func TestUser(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)

	_, ok, err := s.User(ctx, 42)
	require.NoError(t, err)
	assert.False(t, ok, "no user yet")

	u := bot.NewUser(42, 420)
	require.NoError(t, s.SaveUser(ctx, u))
	got, ok, err := s.User(ctx, 42)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, u, got)
	assert.Nil(t, got.Home)

	u.ChatID = 421
	u.Prefs = core.Prefs{BusOn: false, MRTOn: true, LRTOn: false, MaxWalkM: 500, BufferMin: 15, FareType: "student"}
	u.LeadMin = 30
	require.NoError(t, s.SaveUser(ctx, u))
	got, _, err = s.User(ctx, 42)
	require.NoError(t, err)
	assert.Equal(t, u, got)
}

func TestUserHome(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	places := func() int { return count(t, pool, `SELECT count(*) FROM places`) }

	home := bartley
	u := bot.NewUser(7, 70)
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))
	got, _, err := s.User(ctx, 7)
	require.NoError(t, err)
	require.NotNil(t, got.Home)
	assert.Equal(t, bartley, *got.Home)
	assert.Equal(t, 1, places())

	u.Prefs.BufferMin = 20 // a prefs change keeps the same home row
	require.NoError(t, s.SaveUser(ctx, u))
	assert.Equal(t, 1, places())

	other := oasis // optional fields left empty round-trip as empty
	u.Home = &other
	require.NoError(t, s.SaveUser(ctx, u))
	got, _, err = s.User(ctx, 7)
	require.NoError(t, err)
	assert.Equal(t, oasis, *got.Home)
	assert.Equal(t, 1, places(), "the home keeps its row")

	u.Home = nil
	require.NoError(t, s.SaveUser(ctx, u))
	got, _, err = s.User(ctx, 7)
	require.NoError(t, err)
	assert.Nil(t, got.Home)
}

func TestConversation(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)

	_, ok, err := s.Conversation(ctx, 9)
	require.NoError(t, err)
	assert.False(t, ok)
	require.Error(t, s.SaveConversation(ctx, 9, bot.Conversation{Flow: "plan_trip", Step: "day"}), "no user")

	require.NoError(t, s.SaveUser(ctx, bot.NewUser(9, 90)))
	sgt := time.FixedZone("SGT", 8*3600)
	to := oasis
	c := bot.Conversation{Flow: "plan_trip", Step: "minute", PromptID: 123}
	c.Place.For = "dest"
	c.Place.Candidates = []core.Place{bartley, oasis}
	c.Plan.To = &to
	c.Plan.Date = time.Date(2026, 12, 17, 0, 0, 0, 0, sgt)
	c.Plan.Hour = 13
	c.Plan.ArriveBy = time.Date(2026, 12, 17, 13, 0, 0, 0, sgt)
	require.NoError(t, s.SaveConversation(ctx, 9, c))

	got, ok, err := s.Conversation(ctx, 9)
	require.NoError(t, err)
	require.True(t, ok)
	assert.JSONEq(t, mustJSON(t, c), mustJSON(t, got))
	assert.True(t, c.Plan.ArriveBy.Equal(got.Plan.ArriveBy))

	c.Step = "options"
	require.NoError(t, s.SaveConversation(ctx, 9, c))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM conversations WHERE flow = 'plan_trip' AND step = 'options'`))

	require.NoError(t, s.DeleteConversation(ctx, 9))
	require.NoError(t, s.DeleteConversation(ctx, 9), "deleting again is fine")
	_, ok, err = s.Conversation(ctx, 9)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestDeleteIdleConversations(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	for _, id := range []int64{1, 2} {
		require.NoError(t, s.SaveUser(ctx, bot.NewUser(id, id*10)))
		require.NoError(t, s.SaveConversation(ctx, id, bot.Conversation{Flow: "plan_trip", Step: "options"}))
	}
	_, err := pool.Exec(ctx, `UPDATE conversations c SET updated_at = now() - interval '2 hours'
		FROM users u WHERE u.id = c.user_id AND u.telegram_user_id = 1`)
	require.NoError(t, err)

	n, err := s.DeleteIdleConversations(ctx, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	_, ok, err := s.Conversation(ctx, 1)
	require.NoError(t, err)
	assert.False(t, ok, "idle for 2 hours")
	_, ok, err = s.Conversation(ctx, 2)
	require.NoError(t, err)
	assert.True(t, ok, "just saved")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func TestToken(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)

	_, ok, err := s.LoadToken(ctx, "onemap")
	require.NoError(t, err)
	assert.False(t, ok)

	exp := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	require.NoError(t, s.SaveToken(ctx, onemap.Token{Name: "onemap", Token: "a", ExpiresAt: exp}))
	require.NoError(t, s.SaveToken(ctx, onemap.Token{Name: "onemap", Token: "b", ExpiresAt: exp.Add(time.Hour)}))
	got, ok, err := s.LoadToken(ctx, "onemap")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "b", got.Token)
	assert.True(t, exp.Add(time.Hour).Equal(got.ExpiresAt))
}

func TestConstraints(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)

	u := bot.NewUser(1, 1)
	u.Prefs.FareType = "child"
	assertViolation(t, "23514", s.SaveUser(ctx, u)) // check_violation
	u = bot.NewUser(1, 1)
	u.LeadMin = 0
	assertViolation(t, "23514", s.SaveUser(ctx, u))

	home := bartley
	u = bot.NewUser(1, 1)
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))
	insertTrip := `INSERT INTO trips (user_id, origin_place_id, dest_place_id, arrive_by, route_key,
		latest_departure, first_board_at, alert_at, status)
		SELECT u.id, u.home_place_id, u.home_place_id, now(), 'k', now(), now(), now(), $1
		FROM users u`
	_, err := pool.Exec(ctx, insertTrip, "scheduled")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, insertTrip, "expired")
	require.NoError(t, err, "past trips are kept")
	_, err = pool.Exec(ctx, insertTrip, "scheduled")
	require.NoError(t, err, "several scheduled trips")
}

func TestTrips(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)

	_, ok, err := s.Trip(ctx, 5, 1)
	require.NoError(t, err)
	assert.False(t, ok)
	_, err = s.ScheduleTrip(ctx, 5, bot.Trip{From: bartley, To: oasis})
	require.Error(t, err, "no user")
	_, err = s.ScheduleTrip(ctx, 5, bot.Trip{From: bartley, To: bartley})
	require.ErrorIs(t, err, bot.ErrSamePlace)

	home := bartley
	u := bot.NewUser(5, 50)
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))

	sgt := clock.SGT
	soon := time.Now().In(sgt).Add(time.Hour).Truncate(time.Second)
	trip := bot.Trip{
		From: bartley, To: oasis, ArriveBy: soon.Add(45 * time.Minute),
		Plan: core.TripPlan{
			RouteKey: "BUS:158:62071>62139|MRT:NE:NE12>NE17", LatestDeparture: soon, SafeDeparture: soon.Add(-10 * time.Minute),
			FirstBoardAt: soon.Add(3 * time.Minute), BoardDeadline: soon.Add(6 * time.Minute),
			RailStations: []string{"NE12", "NE13", "NE17"},
		},
		AlertAt: soon.Add(-15 * time.Minute),
	}
	id, err := s.ScheduleTrip(ctx, 5, trip)
	require.NoError(t, err)
	got, ok, err := s.Trip(ctx, 5, id)
	require.NoError(t, err)
	require.True(t, ok)
	trip.ID = id
	assert.Equal(t, trip, got)
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM places`), "the trip starts from the home's row")

	// Optional times and no stations, from somewhere else.
	other := bot.Trip{
		From: oasis, To: bartley, ArriveBy: soon.Add(time.Hour),
		Plan:    core.TripPlan{RouteKey: "BUS:146:62101>65009", LatestDeparture: soon.Add(10 * time.Minute), FirstBoardAt: soon.Add(15 * time.Minute)},
		AlertAt: soon.Add(-5 * time.Minute),
	}
	id2, err := s.ScheduleTrip(ctx, 5, other)
	require.NoError(t, err)
	other.ID, other.Plan.RailStations = id2, []string{}
	got, _, err = s.Trip(ctx, 5, id2)
	require.NoError(t, err)
	assert.Equal(t, other, got)
	trips, err := s.UpcomingTrips(ctx, 5, time.Now())
	require.NoError(t, err)
	assert.Equal(t, []bot.Trip{trip, other}, trips, "the first trip stays")
}

func TestScheduleTrip_Limit(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	trip, first := scheduleTrip(t, s, time.Now().Add(time.Hour))
	for range bot.MaxScheduledTrips - 2 {
		_, err := s.ScheduleTrip(ctx, 5, trip)
		require.NoError(t, err)
	}

	// Two at once for the last place: one gets it.
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.ScheduleTrip(ctx, 5, trip)
			errs <- err
		}()
	}
	refused := 0
	for range 2 {
		if err := <-errs; err != nil {
			require.ErrorIs(t, err, bot.ErrTooManyTrips)
			refused++
		}
	}
	assert.Equal(t, 1, refused)
	assert.Equal(t, bot.MaxScheduledTrips, count(t, pool, `SELECT count(*) FROM trips`))
	assert.Equal(t, bot.MaxScheduledTrips, count(t, pool, `SELECT count(*) FROM river_job`))

	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))
	_, err := s.ScheduleTrip(ctx, 6, trip)
	require.NoError(t, err, "another user's trips do not count")

	// One past its latest departure no longer counts, expired yet or not.
	_, err = pool.Exec(ctx, `UPDATE trips SET latest_departure = now() - interval '1 minute' WHERE id = $1`, first)
	require.NoError(t, err)
	_, err = s.ScheduleTrip(ctx, 5, trip)
	require.NoError(t, err)
}

func status(t *testing.T, pool *pgxpool.Pool, tripID int64) string {
	t.Helper()
	var st string
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT status FROM trips WHERE id = $1`, tripID).Scan(&st))
	return st
}

func assertViolation(t *testing.T, code string, err error) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, code, pgErr.Code, pgErr.Message)
}

func TestMigrationsDownAndUp(t *testing.T) {
	ctx := context.Background()
	_, pool := open(t)
	require.NoError(t, store.MigrateDown(ctx, pool))
	assert.Equal(t, 0, count(t, pool, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = 'users'`))
	s, err := store.Open(ctx, databaseURL(t), quiet)
	require.NoError(t, err)
	s.Close()
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = 'users'`))
}

// Going back to one trip at a time keeps each user's newest scheduled trip.
func TestMigrationDown_SeveralTrips(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, first := scheduleTrip(t, s, time.Now().Add(time.Hour))
	_, second := scheduleTrip(t, s, time.Now().Add(2*time.Hour))
	require.NoError(t, store.MigrateDownTo(ctx, pool, 1))
	t.Cleanup(func() {
		s, err := store.Open(ctx, databaseURL(t), quiet)
		require.NoError(t, err)
		s.Close()
	})
	assert.Equal(t, "cancelled", status(t, pool, first))
	assert.Equal(t, "scheduled", status(t, pool, second))
}
