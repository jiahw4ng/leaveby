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
//
// The route map (internal/web) is optional. Setting MAP_URL, its public
// https address, turns it on; it then needs GOOGLE_MAPS_BROWSER_KEY, and
// listens on WEB_ADDR (":8080" by default).
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strings"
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
	"github.com/jiahw4ng/leaveby/internal/web"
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
	web            webConfig
}

// webConfig is the route map's; mapURL is empty when it is off.
type webConfig struct {
	mapURL     string // https://host, without a trailing slash
	browserKey string
	addr       string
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

func loadConfig() (c telegramBotConfig, err error) {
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

	c = telegramBotConfig{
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

	c.web, err = loadWebConfig()
	if err != nil {
		return telegramBotConfig{}, err
	}
	return c, nil
}

// loadWebConfig reads the route map's settings. All are optional, but
// MAP_URL needs GOOGLE_MAPS_BROWSER_KEY.
func loadWebConfig() (webConfig, error) {
	c := webConfig{
		mapURL:     strings.TrimRight(os.Getenv("MAP_URL"), "/"),
		browserKey: os.Getenv("GOOGLE_MAPS_BROWSER_KEY"),
		addr:       cmp.Or(os.Getenv("WEB_ADDR"), ":8080"),
	}
	if c.mapURL == "" {
		return webConfig{}, nil
	}
	if u, err := url.Parse(c.mapURL); err != nil || u.Scheme != "https" || u.Host == "" {
		return webConfig{}, errors.New("MAP_URL must be an https:// address, as Telegram opens only those")
	}
	if c.browserKey == "" {
		return webConfig{}, errors.New("GOOGLE_MAPS_BROWSER_KEY must be set when MAP_URL is")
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
	gc.Polylines = cfg.web.mapURL != "" // the route map draws them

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
	if cfg.web.mapURL != "" {
		b.MapURL = cfg.web.mapURL + "/map"
	}
	if err := tg.SetCommands(ctx); err != nil {
		log.Warn("set command menu", "err", err)
	}

	// listen for the route map now, so a wrong WEB_ADDR stops start-up
	// before the worker starts
	webLn, err := listenWeb(ctx, cfg.web)
	if err != nil {
		return err
	}

	// set up the river worker that sends trip alerts and plans recurring trips
	worker, err := jobs.NewClient(st.Pool(), &jobs.Worker{
		Store:     st,
		Sender:    tg,
		Rechecker: core.Rechecker{Planner: planner, Buses: live, Trains: live},
		Clock:     clock.Real{},
		Log:       log,
	}, &jobs.PlanWorker{Store: st, Sender: tg, Planner: planner, Clock: clock.Real{}, Log: log}, log)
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

	webDone := serveWeb(ctx, webLn, cfg.web, b, tg, log)

	log.Info("bot started")

	// blocks
	tg.Run(ctx, b.Handle)

	// wait for cleanup and the route map to finish, then stop the worker
	<-cleanupDone // before the store closes
	<-webDone
	stopWorker(worker, log)
	log.Info("bot stopped")
	return nil
}

// listenWeb opens the route map's port; nil if the map is off.
func listenWeb(ctx context.Context, cfg webConfig) (net.Listener, error) {
	if cfg.mapURL == "" {
		return nil, nil
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.addr)
	if err != nil {
		return nil, fmt.Errorf("route map: %w", err)
	}
	return ln, nil
}

// serveWeb serves the route map on ln, if it is on. webDone is closed once
// it has stopped, after ctx is cancelled; at once if it is off.
func serveWeb(ctx context.Context, ln net.Listener, cfg webConfig, b *bot.TelegramBot, tg *telegram.Client, log *slog.Logger) (webDone <-chan struct{}) {
	done := make(chan struct{})
	if ln == nil {
		close(done)
		return done
	}
	srv := &web.Server{Routes: b, Verify: tg.VerifyInitData, BrowserKey: cfg.browserKey, Log: log}
	go func() {
		defer close(done)
		if err := web.Serve(ctx, ln, srv.Handler()); err != nil {
			log.Error("route map", "err", err)
		}
	}()
	log.Info("route map started", "addr", ln.Addr().String(), "url", b.MapURL)
	return done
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
