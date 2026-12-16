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
	_, err = pool.Exec(ctx, `TRUNCATE users, places, trips, trip_checks, conversations, api_tokens RESTART IDENTITY CASCADE`)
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

	u := bot.User{TelegramID: 42, ChatID: 420, Prefs: core.DefaultPrefs()}
	require.NoError(t, s.SaveUser(ctx, u))
	got, ok, err := s.User(ctx, 42)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, u, got)
	assert.Nil(t, got.Home)

	u.ChatID = 421
	u.Prefs = core.Prefs{BusOn: false, MRTOn: true, LRTOn: false, MaxWalkM: 500, BufferMin: 15, FareType: "student"}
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
	u := bot.User{TelegramID: 7, ChatID: 70, Prefs: core.DefaultPrefs(), Home: &home}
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
	assert.Equal(t, 2, places(), "the old home is kept")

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

	require.NoError(t, s.SaveUser(ctx, bot.User{TelegramID: 9, ChatID: 90, Prefs: core.DefaultPrefs()}))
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

	p := core.DefaultPrefs()
	p.FareType = "child"
	assertViolation(t, "23514", s.SaveUser(ctx, bot.User{TelegramID: 1, ChatID: 1, Prefs: p})) // check_violation

	home := bartley
	require.NoError(t, s.SaveUser(ctx, bot.User{TelegramID: 1, ChatID: 1, Prefs: core.DefaultPrefs(), Home: &home}))
	insertTrip := `INSERT INTO trips (user_id, origin_place_id, dest_place_id, arrive_by, route_key,
		latest_departure, first_board_at, alert_at, status)
		SELECT u.id, u.home_place_id, u.home_place_id, now(), 'k', now(), now(), now(), $1
		FROM users u`
	_, err := pool.Exec(ctx, insertTrip, "scheduled")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, insertTrip, "expired")
	require.NoError(t, err, "past trips are kept")
	_, err = pool.Exec(ctx, insertTrip, "scheduled")
	assertViolation(t, "23505", err) // unique_violation: one trip at a time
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
