// KoraFlow: organize casual football games from a WhatsApp group link.
package main

import (
	"context"
	"database/sql"
	"embed"
	"html/template"
	"io/fs"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type App struct {
	db      *sql.DB
	mu      sync.Mutex // serializes game writes (load, change, save)
	pages   map[string]*template.Template
	baseURL string
	now     func() time.Time
	rng     *rand.Rand
	og      *ogRenderer
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	db, err := openDB(env("DB_PATH", "koraflow.db"))
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	app, err := newApp(db, strings.TrimRight(os.Getenv("BASE_URL"), "/"))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	go func() {
		log.Printf("KoraFlow listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
	db.Close()
}

func newApp(db *sql.DB, baseURL string) (*App, error) {
	pages, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	og, err := newOGRenderer()
	if err != nil {
		return nil, err
	}
	return &App{
		db: db, pages: pages, baseURL: baseURL, og: og,
		now: time.Now,
		rng: rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 7012)),
	}, nil
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("POST /games", a.createGame)
	mux.HandleFunc("GET /g/{id}", a.gamePage)
	mux.HandleFunc("GET /g/{id}/v", a.gameVersion)
	mux.HandleFunc("GET /g/{id}/og.jpg", a.gameOG)
	mux.HandleFunc("GET /g/{id}/admin", a.adminLink)
	mux.HandleFunc("POST /g/{id}/join", a.join)
	mux.HandleFunc("POST /g/{id}/me", a.me)
	mux.HandleFunc("POST /g/{id}/org", a.org)
	mux.HandleFunc("GET /venues", a.venues)
	mux.HandleFunc("GET /venues/{slug}", a.venue)
	mux.HandleFunc("POST /venues/{slug}", a.venueTerms)
	mux.HandleFunc("GET /about", a.about)
	mux.HandleFunc("GET /og.jpg", a.siteOG)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	static, _ := fs.Sub(staticFS, "static")
	fileServer := http.StripPrefix("/static/", http.FileServer(http.FS(static)))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		fileServer.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/logo-192.png", http.StatusMovedPermanently)
	})
	return secure(mux)
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "same-origin")
		hd.Set("X-Frame-Options", "DENY")
		start := time.Now()
		h.ServeHTTP(w, r)
		if r.URL.Path != "/healthz" && !strings.HasPrefix(r.URL.Path, "/static/") && !strings.HasSuffix(r.URL.Path, "/v") {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}
