package indexer

import (
	"testing"
	"time"
)

func sortFixture() []SearchResult {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return []SearchResult{
		{Title: "Beta", IndexerName: "Nyaa", Size: 300, Seeders: 5, PublishDate: t0.Add(2 * time.Hour)},
		{Title: "alpha", IndexerName: "Mikan", Size: 100, Seeders: 50, PublishDate: t0},
		{Title: "Gamma", IndexerName: "Nyaa", Size: 200, Seeders: 5, PublishDate: t0.Add(time.Hour)},
	}
}

func titles(rs []SearchResult) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Title
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSortResultsDirDirections(t *testing.T) {
	cases := []struct {
		field, dir string
		want       []string
	}{
		{"size", "desc", []string{"Beta", "Gamma", "alpha"}},
		{"size", "asc", []string{"alpha", "Gamma", "Beta"}},
		{"seeds", "desc", []string{"alpha", "Beta", "Gamma"}}, // ties keep incoming order
		{"seeds", "asc", []string{"Beta", "Gamma", "alpha"}},
		{"date", "desc", []string{"Beta", "Gamma", "alpha"}},
		{"date", "asc", []string{"alpha", "Gamma", "Beta"}},
		{"name", "asc", []string{"alpha", "Beta", "Gamma"}}, // case-insensitive
		{"name", "desc", []string{"Gamma", "Beta", "alpha"}},
		{"indexer", "asc", []string{"alpha", "Beta", "Gamma"}}, // Mikan before Nyaa; Nyaa by seeds desc
		{"indexer", "desc", []string{"Beta", "Gamma", "alpha"}},
	}
	for _, c := range cases {
		rs := sortFixture()
		SortResultsDir(rs, c.field, c.dir)
		if got := titles(rs); !equal(got, c.want) {
			t.Errorf("SortResultsDir(%q,%q) = %v, want %v", c.field, c.dir, got, c.want)
		}
	}
}

func TestSortResultsDirNoSortLeavesOrder(t *testing.T) {
	for _, field := range []string{"", "unknown"} {
		rs := sortFixture()
		SortResultsDir(rs, field, "desc")
		if got := titles(rs); !equal(got, []string{"Beta", "alpha", "Gamma"}) {
			t.Errorf("SortResultsDir(%q) reordered results: %v", field, got)
		}
	}
}

func TestSortResultsDirDefaultDirIsDescending(t *testing.T) {
	rs := sortFixture()
	SortResultsDir(rs, "size", "")
	if got := titles(rs); !equal(got, []string{"Beta", "Gamma", "alpha"}) {
		t.Errorf("empty dir should mean descending, got %v", got)
	}
}

func TestSortResultsDirIsStableAcrossRoundTrip(t *testing.T) {
	rs := sortFixture()
	orig := titles(rs)
	SortResultsDir(rs, "seeds", "desc")
	SortResultsDir(rs, "seeds", "asc")
	SortResultsDir(rs, "seeds", "desc")
	// Going back to "no sort" is the caller's job (from its original copy), so
	// just verify ties stayed in their incoming order.
	if got := titles(rs); !equal(got, []string{"alpha", "Beta", "Gamma"}) {
		t.Errorf("tie order changed: %v (original %v)", got, orig)
	}
}

func TestIsSortField(t *testing.T) {
	for _, f := range []string{"name", "size", "seeds", "date", "indexer", " SIZE "} {
		if !IsSortField(f) {
			t.Errorf("IsSortField(%q) = false", f)
		}
	}
	for _, f := range []string{"", "title", "seeders", "foo"} {
		if IsSortField(f) {
			t.Errorf("IsSortField(%q) = true", f)
		}
	}
}
