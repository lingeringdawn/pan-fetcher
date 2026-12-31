package server

import (
	"encoding/json"
	"html/template"
	"strings"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

// searchItem is one result in the browser-side search cache payload.
//
// Its fields match what the client renders (buildRowHTML in templates.go) plus
// the numeric size and timestamp: the browser now sorts locally, and a
// formatted "12.80GB" string cannot be ordered correctly.
type searchItem struct {
	Title     string `json:"title"`
	MagnetURL string `json:"magnet_url,omitempty"`
	PageURL   string `json:"page_url,omitempty"`
	Size      string `json:"size"`
	SizeBytes int64  `json:"size_bytes"`
	Seeders   int    `json:"seeders"`
	Date      string `json:"date"`
	DateTs    int64  `json:"date_ts,omitempty"`
	Indexer   string `json:"indexer"`
	Group     string `json:"group,omitempty"`
}

// searchPayload is the complete result set one search hands to the browser.
//
// It travels with the response and lives in the tab's memory afterwards; sort
// direction, keyword chips and paging are applied to it client-side. See the
// search page script in templates.go.
type searchPayload struct {
	Query     string       `json:"query"`
	Keyword   string       `json:"keyword"`
	Sort      string       `json:"sort"`
	SortDir   string       `json:"sortdir,omitempty"`
	PageSize  int          `json:"page_size"`
	Indexers  []string     `json:"indexers"`
	AllTags   []string     `json:"all_tags"`
	AllGroups []string     `json:"all_groups"`
	Results   []searchItem `json:"results"`
}

// searchItems converts the merged result set into the payload's item shape.
func searchItems(results []indexer.SearchResult) []searchItem {
	out := make([]searchItem, 0, len(results))
	for _, r := range results {
		size := r.SizeFmt
		if size == "" {
			size = formatSize(r.Size)
		}
		date := r.DateFmt
		if date == "" && !r.PublishDate.IsZero() {
			date = r.PublishDate.Format("2006-01-02 15:04")
		}
		var ts int64
		if !r.PublishDate.IsZero() {
			ts = r.PublishDate.Unix()
		}
		out = append(out, searchItem{
			Title:     r.Title,
			MagnetURL: r.MagnetURL,
			PageURL:   r.PageURL,
			Size:      size,
			SizeBytes: r.Size,
			Seeders:   r.Seeders,
			Date:      date,
			DateTs:    ts,
			Indexer:   r.IndexerName,
			Group:     r.Group,
		})
	}
	return out
}

// buildSearchPayloadJSON encodes the payload for embedding inside a
// <script type="application/json"> element.
//
// `<`, `>` and `&` are written as JSON unicode escapes: a release title can
// legally contain "</script>", which would otherwise close the element and
// break the page. JSON.parse yields the original strings again.
func buildSearchPayloadJSON(p searchPayload) template.JS {
	b, err := json.Marshal(p)
	if err != nil {
		return template.JS("null")
	}
	s := string(b)
	s = strings.ReplaceAll(s, "<", `\u003c`)
	s = strings.ReplaceAll(s, ">", `\u003e`)
	s = strings.ReplaceAll(s, "&", `\u0026`)
	return template.JS(s)
}
