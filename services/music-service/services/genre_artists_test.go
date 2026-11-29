package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestGenreArtistsPaginatesAndCaches(t *testing.T) {
	requests := 0
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		query := r.URL.Query()
		if query.Get("q") != `genre:"hip-hop"` || query.Get("type") != "artist" || query.Get("market") != "CL" {
			t.Errorf("unexpected Spotify query: %v", query)
		}
		offset, _ := strconv.Atoi(query.Get("offset"))
		limit, _ := strconv.Atoi(query.Get("limit"))
		if limit < 1 || limit > 10 {
			t.Errorf("Spotify limit = %d", limit)
		}
		items := make([]map[string]string, 0)
		for i := offset; i < offset+limit && i < 53; i++ {
			items = append(items, map[string]string{"id": fmt.Sprintf("id-%d", i), "name": fmt.Sprintf("Artist %d", i)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"artists": map[string]any{"items": items, "total": 53}})
	})
	cache := &memorySearchCache{values: make(map[string]map[string]any)}
	catalog.SetSearchCache(cache)
	first, err := catalog.GenreArtists(context.Background(), "hip-hop", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Artists) != 50 || !first.HasMore || first.NextCursor == nil || first.Stale || first.UpdatedAt.IsZero() {
		t.Fatalf("first page = %+v", first)
	}
	if requests != 5 || cache.ttl != 8*24*time.Hour {
		t.Fatalf("requests = %d, retention = %v", requests, cache.ttl)
	}
	cached, err := catalog.GenreArtists(context.Background(), "hip-hop", 50, "")
	if err != nil || requests != 5 || !cached.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("cache: requests %d, result %+v, error %v", requests, cached, err)
	}
	second, err := catalog.GenreArtists(context.Background(), "hip-hop", 50, *first.NextCursor)
	if err != nil || len(second.Artists) != 3 || second.Artists[0].SpotifyID != "id-50" || second.HasMore || second.NextCursor != nil {
		t.Fatalf("second page = %+v, error %v", second, err)
	}
	if requests != 6 || len(cache.values) != 2 {
		t.Fatalf("requests = %d, cache entries = %d", requests, len(cache.values))
	}
	if _, err := catalog.GenreArtists(context.Background(), "rock", 50, *first.NextCursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor accepted for different genre: %v", err)
	}
	if _, err := catalog.GenreArtists(context.Background(), "hip-hop", 10, *first.NextCursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor accepted for different limit: %v", err)
	}
	catalog.client.market = "US"
	if _, err := catalog.GenreArtists(context.Background(), "hip-hop", 50, *first.NextCursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor accepted for different market: %v", err)
	}
}

func TestGenreArtistsUsesStaleCacheOnlyOnUnavailableSpotify(t *testing.T) {
	status := http.StatusOK
	requests := 0
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if status != http.StatusOK {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(`{"artists":{"items":[{"id":"id-1","name":"Artist"}],"total":1}}`))
	})
	cache := &memorySearchCache{values: make(map[string]map[string]any)}
	catalog.SetSearchCache(cache)
	_, err := catalog.GenreArtists(context.Background(), "rock", 50, "")
	if err != nil {
		t.Fatal(err)
	}
	key := "music:genre:rock:artists:CL:0:50"
	original := time.Now().UTC().Add(-25 * time.Hour).Truncate(time.Second)
	cache.values[key]["updated_at"] = original.Format(time.RFC3339)
	status = http.StatusServiceUnavailable
	page, err := catalog.GenreArtists(context.Background(), "rock", 50, "")
	if err != nil || !page.Stale || !page.UpdatedAt.Equal(original) || len(page.Artists) != 1 || requests != 4 {
		t.Fatalf("stale result = %+v, requests = %d, error = %v", page, requests, err)
	}
	status = http.StatusTooManyRequests
	_, err = catalog.GenreArtists(context.Background(), "rock", 50, "")
	var apiErr *SpotifyAPIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 429 || apiErr.RetryAfter != "7" {
		t.Fatalf("rate limit error = %v", err)
	}
	cache.values[key]["updated_at"] = time.Now().UTC().Add(-8*time.Hour*24 - time.Second).Format(time.RFC3339)
	status = http.StatusServiceUnavailable
	if _, err := catalog.GenreArtists(context.Background(), "rock", 50, ""); err == nil {
		t.Fatal("expired backup should not be served")
	}
}

func TestGenreArtistsRejectsUnknownGenreAndInvalidCursor(t *testing.T) {
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Spotify must not be called for invalid input")
	})
	if _, err := catalog.GenreArtists(context.Background(), "unknown", 50, ""); !errors.Is(err, ErrGenreNotFound) {
		t.Fatalf("unknown genre: %v", err)
	}
	for _, cursor := range []string{"invalid!", base64.RawURLEncoding.EncodeToString([]byte(`{"g":"rock","m":"CL","o":1010,"l":50}`))} {
		if _, err := catalog.GenreArtists(context.Background(), "rock", 50, cursor); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("invalid cursor %q: %v", cursor, err)
		}
	}
}

func TestGenreArtistsStopsAtSpotifyAccessibleLimit(t *testing.T) {
	requests := 0
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("offset") != "1000" || r.URL.Query().Get("limit") != "10" {
			t.Errorf("unexpected final Spotify page: %v", r.URL.Query())
		}
		items := make([]map[string]string, 10)
		for i := range items {
			items[i] = map[string]string{"id": fmt.Sprintf("id-%d", i), "name": "Artist"}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"artists": map[string]any{"items": items, "total": 1100}})
	})
	raw, err := json.Marshal(genreCursor{Genre: "rock", Market: "CL", Offset: 1000, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	page, err := catalog.GenreArtists(context.Background(), "rock", 50, base64.RawURLEncoding.EncodeToString(raw))
	if err != nil || len(page.Artists) != 10 || page.HasMore || page.NextCursor != nil || requests != 1 {
		t.Fatalf("final page = %+v, requests = %d, error = %v", page, requests, err)
	}
}

func TestGenreArtistsCacheSeparatesMarkets(t *testing.T) {
	requests := 0
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"artists":{"items":[],"total":0}}`))
	})
	cache := &memorySearchCache{values: make(map[string]map[string]any)}
	catalog.SetSearchCache(cache)
	for _, market := range []string{"CL", "US", "CL"} {
		catalog.client.market = market
		page, err := catalog.GenreArtists(context.Background(), "rock", 50, "")
		if err != nil || page.Artists == nil || page.HasMore {
			t.Fatalf("market %s: %+v, %v", market, page, err)
		}
	}
	if requests != 2 || len(cache.values) != 2 {
		t.Fatalf("requests = %d, entries = %d", requests, len(cache.values))
	}
}

func TestGenreArtistsServesStaleOnNetworkFailure(t *testing.T) {
	catalog := testDetailCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("unexpected Spotify request")
	})
	transport := &failingSpotifyTransport{}
	catalog.client.httpClient.Transport = transport
	updated := time.Now().UTC().Add(-25 * time.Hour).Truncate(time.Second)
	catalog.SetSearchCache(&memorySearchCache{values: map[string]map[string]any{
		"music:genre:rock:artists:CL:0:50": {
			"artists":  []map[string]string{{"spotify_id": "id-1", "name": "Artist"}},
			"has_more": false, "next_cursor": nil, "stale": false,
			"updated_at": updated.Format(time.RFC3339),
		},
	}})
	page, err := catalog.GenreArtists(context.Background(), "rock", 50, "")
	if err != nil || !page.Stale || !page.UpdatedAt.Equal(updated) || transport.calls.Load() != 3 {
		t.Fatalf("page = %+v, calls = %d, error = %v", page, transport.calls.Load(), err)
	}
}
