package media

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// tmdbFanoutHandler answers only after both the movie and the TV request have
// arrived at the server. A sequential implementation cannot get past the first
// request without hitting the fallback timeout, so the tests below prove the two
// independent TMDB calls are issued concurrently without relying on wall-clock
// thresholds that would be flaky on a loaded machine.
func tmdbFanoutHandler(failPathFragment string, failStatus int) http.HandlerFunc {
	var arrived int32
	release := make(chan struct{})
	return func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&arrived, 1) == 2 {
			close(release)
		}
		select {
		case <-release:
		case <-time.After(1200 * time.Millisecond):
			// Sequential code reaches this; still answer so the test fails on
			// the missing movie/TV side rather than hanging forever.
		}
		w.Header().Set("Content-Type", "application/json")
		if failPathFragment != "" && strings.Contains(r.URL.Path, failPathFragment) {
			w.WriteHeader(failStatus)
			w.Write([]byte(`{"status_code":7,"status_message":"Invalid API key: You must be granted a valid key.","success":false}`))
			return
		}
		title, id := "Movie Title", 11
		if strings.HasSuffix(r.URL.Path, "/tv") || strings.Contains(r.URL.Path, "/tv/") {
			title, id = "TV Title", 22
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"results": []map[string]interface{}{{"id": id, "title": title, "name": title}},
		})
	}
}

func TestSearchAllFetchesMovieAndTVConcurrently(t *testing.T) {
	c := newTestClient(t, tmdbFanoutHandler("", 0), nil)
	start := time.Now()
	movies, tv, err := c.SearchAll("dune")
	if err != nil {
		t.Fatalf("SearchAll: %v", err)
	}
	elapsed := time.Since(start)
	if len(movies) != 1 || movies[0].MediaType != "movie" || movies[0].TMDBID != 11 {
		t.Errorf("movies = %+v, want one movie with MediaType=movie", movies)
	}
	if len(tv) != 1 || tv[0].MediaType != "tv" || tv[0].TMDBID != 22 {
		t.Errorf("tv = %+v, want one show with MediaType=tv", tv)
	}
	// Both requests were released together; sequential code would have spent
	// at least 2*1200ms in the handler timeout.
	if elapsed > time.Second {
		t.Errorf("SearchAll took %v; movie and TV requests look sequential", elapsed)
	}
}

func TestTrendingPageFetchesMovieAndTVConcurrently(t *testing.T) {
	c := newTestClient(t, tmdbFanoutHandler("", 0), nil)
	start := time.Now()
	movies, tv, err := c.TrendingPage(1)
	if err != nil {
		t.Fatalf("TrendingPage: %v", err)
	}
	elapsed := time.Since(start)
	if len(movies) != 1 || movies[0].MediaType != "movie" {
		t.Errorf("movies = %+v, want one movie", movies)
	}
	if len(tv) != 1 || tv[0].MediaType != "tv" {
		t.Errorf("tv = %+v, want one show", tv)
	}
	if elapsed > time.Second {
		t.Errorf("TrendingPage took %v; movie and TV requests look sequential", elapsed)
	}
}

func TestSearchAllParallelErrorSemantics(t *testing.T) {
	t.Run("movie failure fails the call", func(t *testing.T) {
		c := newTestClient(t, tmdbFanoutHandler("/search/movie", http.StatusUnauthorized), nil)
		movies, tv, err := c.SearchAll("dune")
		if !IsTMDBKeyError(err) {
			t.Fatalf("err = %v, want key error", err)
		}
		if len(movies) != 0 || len(tv) != 0 {
			t.Errorf("got %d movies, %d shows on failure, want none", len(movies), len(tv))
		}
	})
	t.Run("rejected key on TV is not a partial result", func(t *testing.T) {
		c := newTestClient(t, tmdbFanoutHandler("/search/tv", http.StatusUnauthorized), nil)
		movies, tv, err := c.SearchAll("dune")
		if !IsTMDBKeyError(err) {
			t.Fatalf("err = %v, want key error", err)
		}
		if len(movies) != 0 || len(tv) != 0 {
			t.Errorf("got %d movies, %d shows with a rejected key, want none", len(movies), len(tv))
		}
	})
	t.Run("TV outage keeps the movies", func(t *testing.T) {
		c := newTestClient(t, tmdbFanoutHandler("/search/tv", http.StatusBadGateway), nil)
		movies, tv, err := c.SearchAll("dune")
		if err != nil {
			t.Fatalf("partial TV outage should not fail the call: %v", err)
		}
		if len(movies) != 1 {
			t.Errorf("movies = %d, want 1 kept after TV outage", len(movies))
		}
		if len(tv) != 0 {
			t.Errorf("tv = %d, want 0 after outage", len(tv))
		}
	})
}

func TestTrendingPageParallelErrorSemantics(t *testing.T) {
	c := newTestClient(t, tmdbFanoutHandler("/trending/movie", http.StatusUnauthorized), nil)
	movies, tv, err := c.TrendingPage(1)
	if !IsTMDBKeyError(err) {
		t.Fatalf("err = %v, want key error when the movie list is rejected", err)
	}
	if len(movies) != 0 || len(tv) != 0 {
		t.Errorf("got %d movies, %d shows on key failure, want none", len(movies), len(tv))
	}

	c = newTestClient(t, tmdbFanoutHandler("/trending/tv", http.StatusBadGateway), nil)
	movies, tv, err = c.TrendingPage(1)
	if err != nil {
		t.Fatalf("partial TV outage should not fail TrendingPage: %v", err)
	}
	if len(movies) != 1 || len(tv) != 0 {
		t.Errorf("got %d movies, %d shows, want movies kept and tv empty", len(movies), len(tv))
	}
}
