package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/extrame/xls"
)

const (
	// stationsURL is LTA's station code spreadsheet. Use the Geospatial copy:
	// the one under PublicTransportRelated/ is older (Jun 2023), without TEL
	// stage 4, Punggol Coast or Hume.
	stationsURL = "https://datamall.lta.gov.sg/content/dam/datamall/datasets/Geospatial/Train%20Station%20Codes%20and%20Chinese%20Names.zip"
	// minStations: 213 stations on 27 Jan 2025.
	minStations = 200
)

// stationHeader is the spreadsheet's first row, checked so a reshuffled
// file fails loudly instead of filling the table with the wrong columns.
var stationHeader = []string{"stn_code", "mrt_station_english", "mrt_station_chinese", "mrt_line_english"}

type station struct{ code, name, line string }

// snapshotStations downloads the spreadsheet and writes its code, English
// name and line columns, in LTA's order.
func snapshotStations(ctx context.Context) error {
	sheet, err := download(ctx, stationsURL)
	if err != nil {
		return err
	}
	xlsFile, err := fileInZip(sheet, ".xls")
	if err != nil {
		return err
	}
	stations, err := parseStations(xlsFile)
	if err != nil {
		return err
	}
	return writeCSV("stations.csv", []string{"code", "name", "line"}, stations, minStations, func(s station) []string {
		return []string{s.code, s.name, s.line}
	})
}

func parseStations(raw []byte) ([]station, error) {
	wb, err := xls.OpenReader(bytes.NewReader(raw), "utf-8")
	if err != nil {
		return nil, fmt.Errorf("stations: %w", err)
	}
	sh := wb.GetSheet(0)
	if sh == nil {
		return nil, fmt.Errorf("stations: no sheet")
	}
	for i, want := range stationHeader {
		if got := strings.TrimSpace(sh.Row(0).Col(i)); got != want {
			return nil, fmt.Errorf("stations: column %d is %q, expected %q", i, got, want)
		}
	}
	var out []station
	for i := 1; i <= int(sh.MaxRow); i++ {
		r := sh.Row(i)
		s := station{code: strings.TrimSpace(r.Col(0)), name: strings.TrimSpace(r.Col(1)), line: strings.TrimSpace(r.Col(3))}
		if s.code != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// fileInZip returns the one file in the zip archive with extension ext.
func fileInZip(archive []byte, ext string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if strings.EqualFold(path.Ext(f.Name), ext) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("no %s file in the zip", ext)
}
