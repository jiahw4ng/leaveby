package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	dataGovURL    = "https://data.gov.sg/api/action/datastore_search"
	collectionURL = "https://api-production.data.gov.sg/v2/public/api/collections/"
	// dataGovRowLimit is more rows than any dataset used has, so one page
	// holds them all.
	dataGovRowLimit = 10000
	dataGovTimeout  = 30 * time.Second
	// Unauthenticated clients are rate limited: a 429 waits rateLimitPause,
	// then twice that, and so on, up to maxRateLimitWaits times.
	rateLimitPause    = 5 * time.Second
	maxRateLimitWaits = 5
)

// record is a data.gov.sg row, every value as text.
type record map[string]string

// dataGov fetches every row of a data.gov.sg dataset.
func dataGov(ctx context.Context, dataset string) ([]record, error) {
	q := url.Values{"resource_id": {dataset}, "limit": {strconv.Itoa(dataGovRowLimit)}}
	var page struct {
		Success bool
		Result  struct {
			Total   int
			Records []map[string]any
		}
	}
	if err := getJSON(ctx, dataGovURL+"?"+q.Encode(), &page); err != nil {
		return nil, fmt.Errorf("%s: %w", dataset, err)
	}
	if !page.Success || len(page.Result.Records) != page.Result.Total {
		return nil, fmt.Errorf("%s: got %d of %d rows", dataset, len(page.Result.Records), page.Result.Total)
	}
	out := make([]record, len(page.Result.Records))
	for i, r := range page.Result.Records {
		out[i] = record{}
		for k, v := range r {
			out[i][k] = fmt.Sprint(v)
		}
	}
	return out, nil
}

// collectionDatasets lists the datasets in a data.gov.sg collection.
func collectionDatasets(ctx context.Context, id string) ([]string, error) {
	var meta struct {
		Data struct {
			CollectionMetadata struct {
				ChildDatasets []string
			}
		}
	}
	if err := getJSON(ctx, collectionURL+id+"/metadata", &meta); err != nil {
		return nil, fmt.Errorf("collection %s: %w", id, err)
	}
	ids := meta.Data.CollectionMetadata.ChildDatasets
	if len(ids) == 0 {
		return nil, fmt.Errorf("collection %s: no datasets", id)
	}
	return ids, nil
}

// getJSON decodes a GET response into v, waiting out rate limits.
func getJSON(ctx context.Context, u string, v any) error {
	client := &http.Client{Timeout: dataGovTimeout}
	for wait := 1; ; wait++ {
		limited, err := getJSONOnce(ctx, client, u, v)
		if !limited {
			return err
		}
		if wait > maxRateLimitWaits {
			return fmt.Errorf("still rate limited after %d waits", maxRateLimitWaits)
		}
		time.Sleep(time.Duration(wait) * rateLimitPause)
	}
}

// getJSONOnce makes one request; limited is true for a 429.
func getJSONOnce(ctx context.Context, client *http.Client, u string, v any) (limited bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return false, json.NewDecoder(resp.Body).Decode(v)
	case http.StatusTooManyRequests:
		return true, nil
	default:
		return false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
}
