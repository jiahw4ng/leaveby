// Command leaveby runs the LeaveBy Telegram bot (make bot), and the river
// worker that sends trip alerts (internal/jobs).
//
// Users, trips, conversations, the OneMap token and river's jobs are kept in
// Postgres, migrated on start-up.
//
// Configuration comes from the environment, or from .env when run by hand:
// DATABASE_URL, TELEGRAM_BOT_TOKEN, GOOGLE_MAPS_API_KEY, LTA_ACCOUNT_KEY,
// ONEMAP_EMAIL, ONEMAP_PASSWORD and optionally LOG_LEVEL (debug, info, warn or error; info
// by default).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/dotenv"
	"github.com/jiahw4ng/leaveby/internal/fares"
	"github.com/jiahw4ng/leaveby/internal/google"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/lta"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/store"
	"github.com/jiahw4ng/leaveby/internal/telegram"
	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type config struct {
	databaseURL    string
	telegramToken  string
	googleAPIKey   string
	ltaAccountKey  string
	oneMapEmail    string
	oneMapPassword string
	logLevel       slog.Level
}

func loadConfig() (config, error) {
	if err := dotenv.Load(".env"); err != nil {
		return config{}, err
	}
	c := config{
		databaseURL:    os.Getenv("DATABASE_URL"),
		telegramToken:  os.Getenv("TELEGRAM_BOT_TOKEN"),
		googleAPIKey:   os.Getenv("GOOGLE_MAPS_API_KEY"),
		ltaAccountKey:  os.Getenv("LTA_ACCOUNT_KEY"),
		oneMapEmail:    os.Getenv("ONEMAP_EMAIL"),
		oneMapPassword: os.Getenv("ONEMAP_PASSWORD"),
	}
	var missing []error
	for _, v := range []struct{ name, value string }{
		{"TELEGRAM_BOT_TOKEN", c.telegramToken},
		{"GOOGLE_MAPS_API_KEY", c.googleAPIKey},
		{"LTA_ACCOUNT_KEY", c.ltaAccountKey},
		{"ONEMAP_EMAIL", c.oneMapEmail},
		{"ONEMAP_PASSWORD", c.oneMapPassword},
		{"DATABASE_URL", c.databaseURL},
	} {
		if v.value == "" {
			missing = append(missing, fmt.Errorf("%s must be set", v.name))
		}
	}
	if err := errors.Join(missing...); err != nil {
		return config{}, err
	}
	if lvl := os.Getenv("LOG_LEVEL"); lvl != "" {
		if err := c.logLevel.UnmarshalText([]byte(lvl)); err != nil {
			return config{}, fmt.Errorf("LOG_LEVEL: %w", err)
		}
	}
	return c, nil
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.logLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.databaseURL, log)
	if err != nil {
		return err
	}
	defer st.Close()

	codes, err := transitdata.Load()
	if err != nil {
		return err
	}
	fc, err := fares.Load()
	if err != nil {
		return err
	}
	gc, err := google.New(ctx, cfg.googleAPIKey)
	if err != nil {
		return err
	}
	defer gc.Close()

	tg, err := telegram.New(cfg.telegramToken, log)
	if err != nil {
		return err
	}
	planner := core.Planner{Router: transitdata.Router(gc, codes), Clock: clock.Real{}}
	live := lta.New(cfg.ltaAccountKey)
	b := &bot.TelegramBot{
		Store:   st,
		Sender:  tg,
		Places:  onemap.New(cfg.oneMapEmail, cfg.oneMapPassword, st),
		Planner: planner,
		Fares:   fc,
		Log:     log,
	}
	if err := tg.SetCommands(ctx); err != nil {
		log.Warn("set command menu", "err", err)
	}
	worker, err := jobs.NewClient(st.Pool(), &jobs.Worker{
		Store:     st,
		Sender:    tg,
		Rechecker: core.Rechecker{Planner: planner, Buses: live, Trains: live},
		Clock:     clock.Real{},
		Log:       log,
	}, log)
	if err != nil {
		return err
	}
	if err := worker.Start(ctx); err != nil {
		return fmt.Errorf("start job worker: %w", err)
	}
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		b.RunCleanup(ctx)
	}()
	log.Info("bot started")
	tg.Run(ctx, b.Handle)
	<-cleanupDone // before the store closes
	stopWorker(worker, log)
	log.Info("bot stopped")
	return nil
}

// workerStopTimeout is how long jobs in progress get to finish on shutdown.
// Jobs still running are cancelled; river runs them again on the next
// start.
const workerStopTimeout = 10 * time.Second

// stopWorker stops the job worker before the store closes. ctx is done by
// now, so it gets a fresh one.
func stopWorker(worker interface{ Stop(context.Context) error }, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), workerStopTimeout)
	defer cancel()
	if err := worker.Stop(ctx); err != nil {
		log.Warn("stop job worker", "err", err)
	}
}
