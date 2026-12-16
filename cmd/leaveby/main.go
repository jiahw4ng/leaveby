// Command leaveby runs the LeaveBy Telegram bot (make bot).
//
// For now it keeps users and conversations in memory, so a restart forgets
// everyone, and it sends no alerts: those need the Postgres store and the
// river worker (docs/LeaveBy design.md).
//
// Configuration comes from the environment, or from .env when run by hand:
// TELEGRAM_BOT_TOKEN, GOOGLE_MAPS_API_KEY, ONEMAP_EMAIL, ONEMAP_PASSWORD and
// optionally LOG_LEVEL (debug, info, warn or error; info by default).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/dotenv"
	"github.com/jiahw4ng/leaveby/internal/fares"
	"github.com/jiahw4ng/leaveby/internal/google"
	"github.com/jiahw4ng/leaveby/internal/onemap"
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
	telegramToken  string
	googleAPIKey   string
	oneMapEmail    string
	oneMapPassword string
	logLevel       slog.Level
}

func loadConfig() (config, error) {
	if err := dotenv.Load(".env"); err != nil {
		return config{}, err
	}
	c := config{
		telegramToken:  os.Getenv("TELEGRAM_BOT_TOKEN"),
		googleAPIKey:   os.Getenv("GOOGLE_MAPS_API_KEY"),
		oneMapEmail:    os.Getenv("ONEMAP_EMAIL"),
		oneMapPassword: os.Getenv("ONEMAP_PASSWORD"),
	}
	var missing []error
	for _, v := range []struct{ name, value string }{
		{"TELEGRAM_BOT_TOKEN", c.telegramToken},
		{"GOOGLE_MAPS_API_KEY", c.googleAPIKey},
		{"ONEMAP_EMAIL", c.oneMapEmail},
		{"ONEMAP_PASSWORD", c.oneMapPassword},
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

	lta, err := transitdata.Load()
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
	b := &bot.Bot{
		Store:   bot.NewMemStore(),
		Sender:  tg,
		Places:  onemap.New(cfg.oneMapEmail, cfg.oneMapPassword, nil),
		Planner: core.Planner{Router: transitdata.Router(gc, lta), Clock: clock.Real{}},
		Fares:   fc,
		Log:     log,
	}
	if err := tg.SetCommands(ctx); err != nil {
		log.Warn("set command menu", "err", err)
	}
	log.Info("bot started; users are kept in memory only")
	tg.Run(ctx, b.Handle)
	log.Info("bot stopped")
	return nil
}
