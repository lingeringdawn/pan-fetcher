package media

import (
	"errors"
	"net/http"
	"testing"
)

// tmdbInvalidKey mimics TMDB's answer to a missing or invalid v3 API key.
func tmdbInvalidKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	w.Write([]byte(`{"status_code":7,"status_message":"Invalid API key: You must be granted a valid key.","success":false}`))
}

func TestIsTMDBKeyError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"unauthorized", &TMDBError{StatusCode: http.StatusUnauthorized, StatusMessage: "Invalid API key"}, true},
		{"forbidden", &TMDBError{StatusCode: http.StatusForbidden}, true},
		{"server error", &TMDBError{StatusCode: http.StatusInternalServerError}, false},
		{"not found", &TMDBError{StatusCode: http.StatusNotFound}, false},
		{"missing key", errors.New("TMDB API key not configured"), true},
		{"network error", errors.New("dial tcp: i/o timeout"), false},
	}
	for _, c := range cases {
		if got := IsTMDBKeyError(c.err); got != c.want {
			t.Errorf("%s: IsTMDBKeyError(%v) = %v, want %v", c.name, c.err, got, c.want)
		}
	}
}

// TestSearchAllReportsInvalidKey pins that an invalid key is an error, not an
// empty movie/TV list (which the discover page would show as "no results").
func TestSearchAllReportsInvalidKey(t *testing.T) {
	c := newTestClient(t, tmdbInvalidKey, nil)
	movies, tv, err := c.SearchAll("dune")
	if err == nil {
		t.Fatal("SearchAll: expected an error for HTTP 401, got an empty result")
	}
	if !IsTMDBKeyError(err) {
		t.Errorf("SearchAll: IsTMDBKeyError(%v) = false, want true", err)
	}
	var te *TMDBError
	if !errors.As(err, &te) || te.StatusCode != http.StatusUnauthorized {
		t.Errorf("SearchAll: err = %v, want *TMDBError with status 401", err)
	}
	if !errors.As(err, &te) || te.StatusMessage == "" {
		t.Errorf("SearchAll: err = %v, want TMDB status_message preserved", err)
	}
	if len(movies) != 0 || len(tv) != 0 {
		t.Errorf("SearchAll: got %d movies and %d shows with a rejected key, want none", len(movies), len(tv))
	}
}

// TestTrendingPageReportsInvalidKey pins the bug that made the discover page
// show "nothing here" for an invalid key: the old code ignored HTTP status and
// decoded the error body into an empty list.
func TestTrendingPageReportsInvalidKey(t *testing.T) {
	c := newTestClient(t, tmdbInvalidKey, nil)
	movies, tv, err := c.TrendingPage(1)
	if err == nil {
		t.Fatal("TrendingPage: expected an error for HTTP 401, got an empty list")
	}
	if !IsTMDBKeyError(err) {
		t.Errorf("TrendingPage: IsTMDBKeyError(%v) = false, want true", err)
	}
	if len(movies) != 0 || len(tv) != 0 {
		t.Errorf("TrendingPage: got %d movies and %d shows with a rejected key, want none", len(movies), len(tv))
	}
}

func TestGetDetailReportsInvalidKey(t *testing.T) {
	c := newTestClient(t, tmdbInvalidKey, nil)
	detail, err := c.GetDetail(603, "movie")
	if err == nil {
		t.Fatal("GetDetail: expected an error for HTTP 401")
	}
	if !IsTMDBKeyError(err) {
		t.Errorf("GetDetail: IsTMDBKeyError(%v) = false, want true", err)
	}
	if detail != nil {
		t.Errorf("GetDetail: got %+v with a rejected key, want nil", detail)
	}
}

// TestDiscoverKeepsReportingHTTPErrors ensures the new helper keeps the 401
// surface for the filtered discover path too.
func TestDiscoverKeepsReportingHTTPErrors(t *testing.T) {
	c := newTestClient(t, tmdbInvalidKey, nil)
	if _, err := c.Discover(DiscoverQuery{MediaType: "movie", GenreID: 16}); !IsTMDBKeyError(err) {
		t.Fatalf("Discover: err = %v, want a key error", err)
	}
}

// TestInitTMDBClearsClientOnEmptyKey pins that clearing the key in Settings also
// clears the live client; otherwise the discover page kept using the old key
// the settings page no longer showed.
func TestInitTMDBClearsClientOnEmptyKey(t *testing.T) {
	old := DefaultTMDB
	t.Cleanup(func() { DefaultTMDB = old })

	InitTMDB("secret")
	if DefaultTMDB == nil {
		t.Fatal("InitTMDB with a key should configure the client")
	}
	InitTMDB("   ")
	if DefaultTMDB != nil {
		t.Error("InitTMDB with an empty key must clear the client")
	}
	InitTMDB(" again ")
	if DefaultTMDB == nil || DefaultTMDB.apiKey != "again" {
		t.Errorf("InitTMDB should trim and configure the key, client = %+v", DefaultTMDB)
	}
}
