package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/fares"
	"github.com/jiahw4ng/leaveby/internal/google"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

const (
	recordDirPerm  = 0o755
	recordFilePerm = 0o644
)

// services are the clients and data one run uses.
type services struct {
	oneMap   *onemap.Client
	stations core.StationLookup
	google   *google.Client
	router   core.Router // Google, with LTA codes added and cross-border routes dropped
	fares    *fares.Calculator
}

func connect(ctx context.Context, cfg config) (*services, error) {
	om := onemap.New(cfg.creds.oneMapEmail, cfg.creds.oneMapPassword, nil)
	if cfg.recordDir != "" {
		record, err := recorderIn(cfg.recordDir)
		if err != nil {
			return nil, err
		}
		om.Record = record
	}
	lta, err := transitdata.Load()
	if err != nil {
		return nil, err
	}
	fc, err := fares.Load()
	if err != nil {
		return nil, err
	}
	gc, err := google.New(ctx, cfg.creds.googleAPIKey)
	if err != nil {
		return nil, err
	}
	return &services{oneMap: om, stations: lta.StationNamed, google: gc, router: transitdata.Router(gc, lta), fares: fc}, nil
}

func (s *services) close() { _ = s.google.Close() }

// recorderIn returns a OneMap Record hook that saves each response in dir,
// named after its kind, search text and page.
func recorderIn(dir string) (func(kind string, q url.Values, body []byte), error) {
	if err := os.MkdirAll(dir, recordDirPerm); err != nil {
		return nil, err
	}
	safeName := strings.NewReplacer(" ", "_", "/", "_")
	return func(kind string, q url.Values, body []byte) {
		name := kind + "-" + safeName.Replace(q.Get("searchVal"))
		if page := q.Get("pageNum"); page != "" && page != "1" {
			name += "-page" + page
		}
		name += ".json"
		if err := os.WriteFile(filepath.Join(dir, name), body, recordFilePerm); err != nil {
			fmt.Fprintln(os.Stderr, "record:", err)
		}
	}, nil
}
