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

// telegramBotConfig needed by the telegram bot
type telegramBotConfig struct {
	databaseURL    string
	telegramToken  string
	googleAPIKey   string
	ltaAccountKey  string
	oneMapEmail    string
	oneMapPassword string
	logLevel       slog.Level
}

type RequiredEnvVar string

const (
	EnvDatabaseURL    RequiredEnvVar = "DATABASE_URL"
	EnvTelegramToken  RequiredEnvVar = "TELEGRAM_BOT_TOKEN"
	EnvGoogleAPIKey   RequiredEnvVar = "GOOGLE_MAPS_API_KEY"
	EnvLTAAccountKey  RequiredEnvVar = "LTA_ACCOUNT_KEY"
	EnvOneMapEmail    RequiredEnvVar = "ONEMAP_EMAIL"
	EnvOneMapPassword RequiredEnvVar = "ONEMAP_PASSWORD"
)

func loadConfig() (telegramBotConfig, error) {
	if err := dotenv.Load(".env"); err != nil {
		return telegramBotConfig{}, err
	}

	var missing []error

	required := func(name RequiredEnvVar) string {
		value := os.Getenv(string(name))
		if value == "" {
			missing = append(missing, fmt.Errorf("%s must be set", name))
		}
		return value
	}

	c := telegramBotConfig{
		databaseURL:    required(EnvDatabaseURL),
		telegramToken:  required(EnvTelegramToken),
		googleAPIKey:   required(EnvGoogleAPIKey),
		ltaAccountKey:  required(EnvLTAAccountKey),
		oneMapEmail:    required(EnvOneMapEmail),
		oneMapPassword: required(EnvOneMapPassword),
	}

	if err := errors.Join(missing...); err != nil {
		return telegramBotConfig{}, err
	}

	// LOG_LEVEL is optional, defaults to info. It is checked last so that the
	// required env vars are reported first.
	if lvl := os.Getenv("LOG_LEVEL"); lvl != "" {
		if err := c.logLevel.UnmarshalText([]byte(lvl)); err != nil {
			return telegramBotConfig{}, fmt.Errorf("LOG_LEVEL: %w", err)
		}
	}
	return c, nil
}

// run runs the bot and the river worker
func run() error {
	// load config and set up logging
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.logLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// open the postgres store
	st, err := store.Open(ctx, cfg.databaseURL, log)
	if err != nil {
		return err
	}
	// when run returns, close the store.
	// this cannot happen too early because the bot, river worker and cleanup goroutine all use it,
	// and they are stopped only when run returns.
	// so we use a channel below to wait for cleanup to finish before returning
	defer st.Close()

	// get transit data
	codes, err := transitdata.Load()
	if err != nil {
		return err
	}

	// get fares data
	fc, err := fares.Load()
	if err != nil {
		return err
	}

	// set up the Google Maps client
	gc, err := google.New(ctx, cfg.googleAPIKey)
	if err != nil {
		return err
	}
	defer gc.Close()

	// set up the Telegram client
	tg, err := telegram.NewClient(cfg.telegramToken, log)
	if err != nil {
		return err
	}

	// planning algos
	planner := core.Planner{Router: transitdata.Router(gc, codes), Clock: clock.Real{}}

	// set up the LTA client
	live := lta.New(cfg.ltaAccountKey)

	// set up the bot
	b := &bot.TelegramBot{
		Store: st,
		// tg is passed in as the Sender.
		// The bot doesn't know it's talking to Telegram;
		// it only knows "something that can Send, Edit or RemoveButtons"
		Sender:   tg,
		Places:   onemap.New(cfg.oneMapEmail, cfg.oneMapPassword, st),
		Stations: codes.StationNamed,
		Planner:  planner,
		Fares:    fc,
		Log:      log,
	}
	if err := tg.SetCommands(ctx); err != nil {
		log.Warn("set command menu", "err", err)
	}

	// set up the river worker that sends trip alerts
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

	// blocks
	tg.Run(ctx, b.Handle)

	// wait for cleanup to finish, then stop the worker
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
