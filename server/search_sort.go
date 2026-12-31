package server

import (
	"net/http"
	"strings"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

// normalizeSearchSort validates the sort selection of the aggregated search.
//
// An empty field is the "取消排序" state and means no explicit sort: the merged
// results keep the order the indexers returned them in. A field without a
// direction keeps the pre-existing descending default, so old links and saved
// searches (sort=seeds, sort=size, sort=date) behave as before. Only the fields
// indexer.SortResultsDir understands are accepted.
func normalizeSearchSort(field, dir string) (string, string) {
	field = strings.ToLower(strings.TrimSpace(field))
	dir = strings.ToLower(strings.TrimSpace(dir))
	if !indexer.IsSortField(field) {
		return "", ""
	}
	if dir != "asc" && dir != "desc" {
		dir = "desc"
	}
	return field, dir
}

// parseSearchSort reads the sort state from a search request.
func parseSearchSort(r *http.Request) (field, dir string) {
	return normalizeSearchSort(r.FormValue("sort"), r.FormValue("sortdir"))
}
