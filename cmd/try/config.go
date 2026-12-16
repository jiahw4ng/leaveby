package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/dotenv"
	"github.com/jiahw4ng/leaveby/internal/fares"
)

// config is one run's settings, from flags and .env.
type config struct {
	from, to  string // search text or "lat,lng"
	now       time.Time
	arriveBy  time.Time
	prefs     core.Prefs
	recordDir string // where to save OneMap responses; empty for nowhere
	creds     credentials
}

type credentials struct {
	oneMapEmail, oneMapPassword string
	googleAPIKey                string
}

func parseConfig() (config, error) {
	def := core.DefaultPrefs()
	var (
		from     = flag.String("from", "", "start: search text or lat,lng")
		to       = flag.String("to", "", "destination: search text or lat,lng")
		arrive   = flag.String("arrive", "", "arrival time HH:MM")
		tomorrow = flag.Bool("tomorrow", false, "arrive tomorrow instead of today")
		noBus    = flag.Bool("nobus", false, "turn bus off")
		noMRT    = flag.Bool("nomrt", false, "turn MRT off")
		noLRT    = flag.Bool("nolrt", false, "turn LRT off")
		maxWalk  = flag.Int("maxwalk", def.MaxWalkM, "maximum walking distance, metres")
		buffer   = flag.Int("buffer", def.BufferMin, "buffer, minutes")
		fareType = flag.String("fare", def.FareType, "fare type: "+strings.Join(fares.FareTypes, ", "))
		record   = flag.String("record", "", "directory to save raw OneMap search responses in")
		envFile  = flag.String("env", ".env", "file with ONEMAP_EMAIL, ONEMAP_PASSWORD and GOOGLE_MAPS_API_KEY")
	)
	flag.Parse()
	if *from == "" || *to == "" || *arrive == "" {
		flag.Usage()
		return config{}, errors.New("-from, -to and -arrive are required")
	}

	prefs := def
	prefs.BusOn, prefs.MRTOn, prefs.LRTOn = !*noBus, !*noMRT, !*noLRT
	prefs.MaxWalkM, prefs.BufferMin, prefs.FareType = *maxWalk, *buffer, *fareType
	if !prefs.BusOn && !prefs.MRTOn && !prefs.LRTOn {
		return config{}, errors.New("at least one mode must stay on")
	}

	now := clock.Real{}.Now()
	arriveBy, err := arrivalTime(now, *arrive, *tomorrow)
	if err != nil {
		return config{}, fmt.Errorf("-arrive: %w", err)
	}
	creds, err := loadCredentials(*envFile)
	if err != nil {
		return config{}, err
	}
	return config{from: *from, to: *to, now: now, arriveBy: arriveBy, prefs: prefs, recordDir: *record, creds: creds}, nil
}

// arrivalTime is hhmm today, or tomorrow, in Singapore.
func arrivalTime(now time.Time, hhmm string, tomorrow bool) (time.Time, error) {
	t, err := time.ParseInLocation("15:04", hhmm, clock.SGT)
	if err != nil {
		return time.Time{}, err
	}
	day := now.Day()
	if tomorrow {
		day++
	}
	return time.Date(now.Year(), now.Month(), day, t.Hour(), t.Minute(), 0, 0, clock.SGT), nil
}

func loadCredentials(envFile string) (credentials, error) {
	if err := dotenv.Load(envFile); err != nil {
		return credentials{}, err
	}
	c := credentials{
		oneMapEmail:    os.Getenv("ONEMAP_EMAIL"),
		oneMapPassword: os.Getenv("ONEMAP_PASSWORD"),
		googleAPIKey:   os.Getenv("GOOGLE_MAPS_API_KEY"),
	}
	if c.oneMapEmail == "" || c.oneMapPassword == "" {
		return credentials{}, errors.New("ONEMAP_EMAIL and ONEMAP_PASSWORD must be set")
	}
	if c.googleAPIKey == "" {
		return credentials{}, errors.New("GOOGLE_MAPS_API_KEY must be set")
	}
	return c, nil
}
