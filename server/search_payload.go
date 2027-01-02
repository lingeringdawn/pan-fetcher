package server

import (
	"bytes"
	"encoding/json"
	"html/template"
	"sync"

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
	buf := searchPayloadBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	if err := json.NewEncoder(buf).Encode(p); err != nil {
		searchPayloadBufferPool.Put(buf)
		return template.JS("null")
	}
	b := buf.Bytes()
	// Encoder always appends a newline; the embedded payload does not need it.
	if n := len(b); n > 0 && b[n-1] == '\n' {
		b = b[:n-1]
	}
	// Encoder HTML-escapes <, > and & as \u003c, \u003e and \u0026 by default,
	// so no extra full-payload replacement passes are needed. Copy the bytes
	// out before returning the buffer to the pool.
	s := string(b)
	searchPayloadBufferPool.Put(buf)
	return template.JS(s)
}

// searchPayloadBufferPool reuses the encoder buffer across the per-search
// payload builds. json.NewEncoder keeps its internal encode state pooled too,
// which avoids the 2-3x growth churn of json.Marshal for a ~20-30 KB payload.
var searchPayloadBufferPool = sync.Pool{
	New: func() interface{} {
		return bytes.NewBuffer(make([]byte, 0, 32<<10))
	},
}
