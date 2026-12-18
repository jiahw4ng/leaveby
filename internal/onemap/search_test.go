package onemap

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// searchServer serves getToken and search, answering each page with respond.
func searchServer(t *testing.T, respond func(page string) (status int, body string)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != searchPath {
			fmt.Fprintf(w, `{"access_token":"tok","expiry_timestamp":"%d"}`, time.Now().Add(72*time.Hour).Unix())
			return
		}
		status, body := respond(r.URL.Query().Get("pageNum"))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	c := New("user@example.com", "password123", nil)
	c.BaseURL = srv.URL
	return c
}

func pageBody(page string, pages int) string {
	return fmt.Sprintf(`{"found":%d,"totalNumPages":%d,"results":[
		{"SEARCHVAL":"PLACE %s","ADDRESS":"","POSTAL":"NIL","LATITUDE":"1.3","LONGITUDE":"103.8"}]}`, pages, pages, page)
}

func TestSearch_ReadsUpToThreePages(t *testing.T) {
	for pages, want := range map[int]int{1: 1, 2: 2, 3: 3, 87: 3} {
		var asked []string
		c := searchServer(t, func(page string) (int, string) {
			asked = append(asked, page)
			return http.StatusOK, pageBody(page, pages)
		})
		places, found, err := c.Search(context.Background(), "bedok")
		require.NoError(t, err)
		require.Equal(t, []string{"1", "2", "3"}[:want], asked)
		require.Len(t, places, want)
		require.Equal(t, pages, found)
	}
}

func TestSearch_KeepsEarlierPagesWhenOneFails(t *testing.T) {
	c := searchServer(t, func(page string) (int, string) {
		if page == "2" {
			return http.StatusBadRequest, `{"error":"no"}`
		}
		return http.StatusOK, pageBody(page, 3)
	})
	places, found, err := c.Search(context.Background(), "bedok")
	require.NoError(t, err)
	require.Len(t, places, 1)
	require.Equal(t, 3, found, "shows that matches are missing")
}

func TestSearch_FirstPageFails(t *testing.T) {
	c := searchServer(t, func(string) (int, string) { return http.StatusBadRequest, `{"error":"no"}` })
	_, _, err := c.Search(context.Background(), "bedok")
	require.Error(t, err)
}
