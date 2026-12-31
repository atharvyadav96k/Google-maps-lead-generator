// Command map-service serves location search over OpenStreetMap data that
// osm.sh has imported into PostgreSQL. It makes no calls to outside services.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The ODbL requires attribution wherever the data is shown.
const attribution = "© OpenStreetMap contributors, ODbL 1.0, https://www.openstreetmap.org/copyright"

const (
	defaultLimit = 100
	maxLimit     = 1000
)

var placeTypes = []string{"city", "town", "village", "suburb", "neighbourhood",
	"quarter", "ward", "locality", "hamlet", "administrative"}

type listResponse struct {
	City         *City      `json:"city,omitempty"`
	OtherMatches []City     `json:"other_matches,omitempty"`
	Parent       *Location  `json:"parent,omitempty"`
	Total        int        `json:"total"`
	Limit        int        `json:"limit"`
	Offset       int        `json:"offset"`
	Locations    []Location `json:"locations"`
	Attribution  string     `json:"attribution"`
}

// badRequest is an error whose message is safe and useful to show the caller.
type badRequest string

func (e badRequest) Error() string { return string(e) }

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" && os.Getenv("PGHOST") == "" {
		return errors.New("no database configured; start the API with ./osm.sh api")
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("configure database: %w", err)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}

	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           routes(&Store{db: db}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
	}()

	log.Printf("listening on http://%s", addr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func routes(s *Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/locations/search", handle(s.handleSearch))
	mux.HandleFunc("GET /api/locations/discover", handle(s.handleDiscover))
	mux.HandleFunc("GET /api/locations/children", handle(s.handleChildren))
	return mux
}

func (s *Store) handleSearch(ctx context.Context, q url.Values) (*listResponse, error) {
	term := strings.TrimSpace(q.Get("q"))
	if len([]rune(term)) < 2 {
		return nil, badRequest("q must be at least 2 characters")
	}
	types, page, err := listParams(q)
	if err != nil {
		return nil, err
	}
	locations, total, err := s.Search(ctx, term, types, page)
	return newResponse(locations, total, page), err
}

func (s *Store) handleDiscover(ctx context.Context, q url.Values) (*listResponse, error) {
	name := strings.TrimSpace(q.Get("city"))
	var id int64
	if q.Has("city_id") {
		var err error
		if id, err = positiveID(q, "city_id"); err != nil {
			return nil, err
		}
	} else if name == "" {
		return nil, badRequest("city or city_id is required")
	}
	types, page, err := listParams(q)
	if err != nil {
		return nil, err
	}

	cities, err := s.Cities(ctx, name, id)
	if err != nil {
		return nil, err
	}
	if len(cities) == 0 {
		return nil, fmt.Errorf("city %w", errNotFound)
	}
	locations, total, err := s.Localities(ctx, cities[0].ID, types, page)
	resp := newResponse(locations, total, page)
	resp.City, resp.OtherMatches = &cities[0], cities[1:]
	return resp, err
}

func (s *Store) handleChildren(ctx context.Context, q url.Values) (*listResponse, error) {
	id, err := positiveID(q, "parent_id")
	if err != nil {
		return nil, err
	}
	types, page, err := listParams(q)
	if err != nil {
		return nil, err
	}
	parent, err := s.Location(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("parent location: %w", err)
	}
	locations, total, err := s.Children(ctx, id, types, page)
	resp := newResponse(locations, total, page)
	resp.Parent = &parent
	return resp, err
}

func newResponse(locations []Location, total int, page Page) *listResponse {
	return &listResponse{Total: total, Limit: page.Limit, Offset: page.Offset,
		Locations: locations, Attribution: attribution}
}

func positiveID(q url.Values, key string) (int64, error) {
	id, err := strconv.ParseInt(q.Get(key), 10, 64)
	if err != nil || id < 1 {
		return 0, badRequest(key + " must be a positive number")
	}
	return id, nil
}

func listParams(q url.Values) (types []string, page Page, err error) {
	page.Limit = defaultLimit
	if v := q.Get("limit"); v != "" {
		if page.Limit, err = strconv.Atoi(v); err != nil || page.Limit < 1 || page.Limit > maxLimit {
			return nil, page, badRequest(fmt.Sprintf("limit must be between 1 and %d", maxLimit))
		}
	}
	if v := q.Get("offset"); v != "" {
		if page.Offset, err = strconv.Atoi(v); err != nil || page.Offset < 0 {
			return nil, page, badRequest("offset must be 0 or more")
		}
	}
	if v := q.Get("type"); v != "" {
		types = strings.Split(v, ",")
		for _, t := range types {
			if !slices.Contains(placeTypes, t) {
				return nil, page, badRequest(fmt.Sprintf("unknown type %q, use: %s", t, strings.Join(placeTypes, ", ")))
			}
		}
	}
	return types, page, nil
}

func handle(fn func(context.Context, url.Values) (*listResponse, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		resp, err := fn(ctx, r.URL.Query())
		var bad badRequest
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, resp)
		case errors.As(err, &bad):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": bad.Error()})
		case errors.Is(err, errNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		default:
			log.Printf("%s: %v", r.URL.Path, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		log.Printf("write response: %v", err)
	}
}
