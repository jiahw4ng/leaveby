// Package web serves the route map: a Telegram Mini App that draws the
// route a user chose in /plan on a Google map. The bot's Map button opens
// /map?m=<message ID>; the page then asks /api/route for the route, sending
// the launch data Telegram signed so the server knows whose route it is.
//
// The route comes from Google, and Google's terms allow drawing it on a
// Google map only, so the page uses the Maps JavaScript API.
package web

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/jiahw4ng/leaveby/internal/bot"
)

// Routes finds the route a user chose. *bot.TelegramBot implements it.
type Routes interface {
	ChosenRoute(ctx context.Context, telegramID int64, messageID int) (r bot.MapRoute, ok bool, err error)
}

// Server is the route map's HTTP handler. Its fields are set once.
type Server struct {
	Routes Routes
	// Verify checks a Mini App's launch data and returns the Telegram user
	// it was signed for. (*telegram.Client).VerifyInitData implements it.
	Verify func(initData string) (telegramID int64, err error)
	// BrowserKey is the Maps JavaScript API key the page loads the map
	// with. Anyone can read it, so restrict it in Google Cloud to this
	// site's address and to the Maps JavaScript API.
	BrowserKey string
	Log        *slog.Logger // nil means slog.Default()
}

//go:embed map.html
var files embed.FS

var mapPage = template.Must(template.ParseFS(files, "map.html"))

// authScheme prefixes the launch data in the Authorization header.
const authScheme = "tma "

// Handler returns the server's routes.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, s.logRequests)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	r.Get("/map", s.page)
	r.Get("/api/route", s.route)
	return r
}

func (s *Server) page(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if err := mapPage.Execute(w, struct{ BrowserKey string }{s.BrowserKey}); err != nil {
		s.log().Error("map page", "err", err)
	}
}

// route answers the chosen route as JSON: 401 without valid launch data,
// 404 once the route message no longer shows the route.
func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, authScheme) {
		http.Error(w, "missing launch data", http.StatusUnauthorized)
		return
	}
	userID, err := s.Verify(strings.TrimPrefix(auth, authScheme))
	if err != nil {
		s.log().Info("map launch data refused", "err", err)
		http.Error(w, "launch data refused", http.StatusUnauthorized)
		return
	}
	msgID, ok := bot.MapMessageID(r.URL.Query())
	if !ok {
		http.Error(w, "no message ID", http.StatusBadRequest)
		return
	}
	rt, ok, err := s.Routes.ChosenRoute(r.Context(), userID, msgID)
	switch {
	case err != nil:
		s.log().ErrorContext(r.Context(), "map route", "user", userID, "err", err)
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	case !ok:
		http.Error(w, "route no longer shown", http.StatusNotFound)
		return
	}
	writeJSON(w, s.log(), toRouteJSON(rt))
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		next.ServeHTTP(ww, r)
		s.log().Debug("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "dur", time.Since(start))
	})
}

func (s *Server) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

// shutdownTimeout is how long requests in progress get to finish.
const shutdownTimeout = 5 * time.Second

// Serve serves h on ln until ctx is cancelled, then shuts down, letting
// requests in progress finish. It returns once the server has stopped.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		stopped <- srv.Shutdown(sctx)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-stopped
}
