package server

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lingeringdawn/pan-fetcher/indexer"
	"github.com/lingeringdawn/pan-fetcher/internal/atomicfile"
	"github.com/lingeringdawn/pan-fetcher/jackett"
)

// indexerSlowThreshold is the point at which a successful indexer response is
// reported as slow rather than healthy.
const indexerSlowThreshold = 3 * time.Second

// maxIndexerFanout bounds concurrent upstream indexer requests per search.
const maxIndexerFanout = 8

// jackettFanoutSlots bounds upstream indexer calls across all searches. Using
// a per-call channel only capped one request; several concurrent searches (or
// subscription runs) could still multiply the fan-out.
var jackettFanoutSlots = make(chan struct{}, maxIndexerFanout)

// indexerStat is the last observed outcome of querying one indexer.
type indexerStat struct {
	ID          string    `json:"id"`
	LastAttempt time.Time `json:"last_attempt"`
	LastOK      bool      `json:"last_ok"`
	LastSuccess time.Time `json:"last_success,omitempty"`
	LastLatency int64     `json:"last_latency_ms"`
	LastError   string    `json:"last_error,omitempty"`
	OKCount     int       `json:"ok_count,omitempty"`
	FailCount   int       `json:"fail_count,omitempty"`
}

// indexerHealthStore holds the passive statistics shown in the indexer list.
type indexerHealthStore struct {
	mu     sync.Mutex
	path   string
	items  map[string]*indexerStat
	dirty  bool
	timer  *time.Timer
	saveMu sync.Mutex
	// See issueStore: generation/lastWritten stop a delayed older flush from
	// overwriting a newer snapshot.
	generation  uint64
	lastWritten uint64
}

var indexerHealth = &indexerHealthStore{items: make(map[string]*indexerStat)}

func (st *indexerHealthStore) SetPath(p string) {
	st.mu.Lock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.path = p
	st.dirty = false
	st.mu.Unlock()
}

// Load reads persisted indexer statistics. A missing file is normal on first run.
func (st *indexerHealthStore) Load() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.path == "" {
		return
	}
	data, err := os.ReadFile(st.path)
	if err != nil {
		return
	}
	var list []indexerStat
	if err := json.Unmarshal(data, &list); err != nil {
		log.Printf("[indexer] 读取 %s 失败: %v", st.path, err)
		return
	}
	st.items = make(map[string]*indexerStat, len(list))
	for i := range list {
		it := list[i]
		if it.ID == "" {
			continue
		}
		st.items[strings.ToLower(it.ID)] = &it
	}
}

func (st *indexerHealthStore) markDirtyLocked() {
	st.dirty = true
	st.generation++
	if st.path == "" || st.timer != nil {
		return
	}
	st.timer = time.AfterFunc(observabilityFlushDelay, st.Flush)
}

// Flush writes pending statistics now.
func (st *indexerHealthStore) Flush() {
	st.mu.Lock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	if !st.dirty || st.path == "" {
		st.mu.Unlock()
		return
	}
	st.dirty = false
	gen := st.generation
	path := st.path
	list := make([]indexerStat, 0, len(st.items))
	for _, it := range st.items {
		list = append(list, *it)
	}
	st.mu.Unlock()

	st.saveMu.Lock()
	defer st.saveMu.Unlock()
	if gen <= st.lastWritten {
		return
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	if err := atomicfile.WriteFile(path, data, 0600); err != nil {
		log.Printf("[indexer] 保存失败: %v", err)
		return
	}
	st.lastWritten = gen
}

// Record stores the result of one query against an indexer.
func (st *indexerHealthStore) Record(id string, latency time.Duration, err error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	it := st.items[id]
	if it == nil {
		it = &indexerStat{ID: id}
		st.items[id] = it
	}
	it.LastAttempt = now
	it.LastLatency = latency.Milliseconds()
	if err != nil {
		it.LastOK = false
		it.LastError = err.Error()
		it.FailCount++
	} else {
		it.LastOK = true
		it.LastSuccess = now
		it.LastError = ""
		it.OKCount++
	}
	st.markDirtyLocked()
}

// Get returns the stats for one indexer, if it has ever been queried.
func (st *indexerHealthStore) Get(id string) (indexerStat, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	it, ok := st.items[strings.ToLower(strings.TrimSpace(id))]
	if !ok {
		return indexerStat{}, false
	}
	return *it, true
}

// indexerStatusOf classifies a stat for display.
func indexerStatusOf(st indexerStat) string {
	if st.LastAttempt.IsZero() {
		return "unknown"
	}
	if !st.LastOK {
		return "failed"
	}
	if time.Duration(st.LastLatency)*time.Millisecond > indexerSlowThreshold {
		return "slow"
	}
	return "ok"
}

// recordIndexerOutcome updates the passive stats and the runtime-issue list
// after a query against one indexer.
func recordIndexerOutcome(id string, latency time.Duration, err error) {
	indexerHealth.Record(id, latency, err)
	if err != nil {
		runtimeIssues.Raise("indexer:"+strings.ToLower(id), IssueWarning, "indexer", id, err.Error())
		return
	}
	runtimeIssues.Resolve("indexer:" + strings.ToLower(id))
}

// fillIndexerHealth copies the passive stats onto an indexer row for display.
func fillIndexerHealth(info *indexer.IndexerInfo) {
	st, ok := indexerHealth.Get(info.ID)
	if !ok {
		info.Status = "unknown"
		return
	}
	info.Status = indexerStatusOf(st)
	info.Healthy = st.LastOK
	info.LastError = st.LastError
	info.LastLatencyMs = st.LastLatency
	info.LastTest = st.LastAttempt.Format("01-02 15:04")
	if !st.LastSuccess.IsZero() {
		info.LastSuccess = st.LastSuccess.Format("01-02 15:04")
	}
}

// jackettSearchOutcome carries the merged results of a search together with the
// per-indexer failures. Succeeded counts indexers that answered, even when they
// answered with zero results: that is different from an indexer that failed.
type jackettSearchOutcome struct {
	Results   []jackett.Result
	Errors    map[string]string
	Succeeded int
}

// jackettSearchProgress reports one indexer's state during a search. ID is the
// lower-cased indexer id, or "jackett" for the aggregate endpoint. State moves
// from running to done or failed; Count is the number of returned results and
// Err carries the sanitized failure message.
type jackettSearchProgress struct {
	ID      string
	State   string
	Count   int
	Err     error
	Elapsed time.Duration
}

// searchJackettSelected runs q against the given indexers.
//
// An empty list keeps the aggregate endpoint (then filtered by the caller to the
// activated set, as before). A non-empty list queries each indexer directly and
// in parallel: the aggregate endpoint waits for every configured indexer, so a
// subscription that only names acgrip still paid for mikan's 40-second timeout.
//
// Every per-indexer attempt is recorded for the indexer status list and the
// runtime-issue panel.
func (s *Server) searchJackettSelected(ids []string, q string, offset int) jackettSearchOutcome {
	return s.searchJackettSelectedWithProgress(ids, q, offset, nil)
}

// searchJackettSelectedWithProgress is searchJackettSelected with an optional
// progress callback for the interactive search page. Callbacks fire per indexer
// from the worker goroutines; callers must make the handler safe for concurrent
// use. A nil callback keeps the subscription and legacy search paths unchanged.
func (s *Server) searchJackettSelectedWithProgress(ids []string, q string, offset int, onProgress func(jackettSearchProgress)) jackettSearchOutcome {
	out := jackettSearchOutcome{Errors: make(map[string]string)}
	if len(ids) == 0 {
		start := time.Now()
		if onProgress != nil {
			onProgress(jackettSearchProgress{ID: "jackett", State: "running"})
		}
		jr, err := jackett.Search(s.jackettConfig(), q, nil, offset)
		if onProgress != nil {
			ev := jackettSearchProgress{ID: "jackett", Count: len(jr), Err: err, Elapsed: time.Since(start)}
			if err != nil {
				ev.State = "failed"
			} else {
				ev.State = "done"
			}
			onProgress(ev)
		}
		if err != nil {
			out.Errors["jackett"] = err.Error()
			runtimeIssues.Raise("jackett:search", IssueError, "jackett", "", err.Error())
			return out
		}
		out.Results = jr
		out.Succeeded = 1
		runtimeIssues.Resolve("jackett:search")
		return out
	}

	seen := make(map[string]bool, len(ids))
	ordered := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(id, "jackett:")))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ordered = append(ordered, id)
	}
	if len(ordered) == 0 {
		// Only empty ids were supplied; fall back to the aggregate search.
		return s.searchJackettSelectedWithProgress(nil, q, offset, onProgress)
	}

	type indexerResult struct {
		id      string
		results []jackett.Result
		err     error
		latency time.Duration
	}
	ch := make(chan indexerResult, len(ordered))
	// Bound concurrent upstream calls. Each one may wait up to the Jackett
	// timeout, so unbounded fan-out lets one search or feed poll pin hundreds
	// of requests and goroutines.
	sem := jackettFanoutSlots
	for _, id := range ordered {
		go func(id string) {
			sem <- struct{}{}
			defer func() { <-sem }()
			if onProgress != nil {
				onProgress(jackettSearchProgress{ID: id, State: "running"})
			}
			start := time.Now()
			jr, err := jackett.SearchIndexer(s.jackettConfig(), id, q, nil, offset)
			elapsed := time.Since(start)
			if onProgress != nil {
				ev := jackettSearchProgress{ID: id, Count: len(jr), Err: err, Elapsed: elapsed}
				if err != nil {
					ev.State = "failed"
				} else {
					ev.State = "done"
				}
				onProgress(ev)
			}
			ch <- indexerResult{id: id, results: jr, err: err, latency: elapsed}
		}(id)
	}

	byID := make(map[string]indexerResult, len(ordered))
	for range ordered {
		r := <-ch
		byID[r.id] = r
	}
	for _, id := range ordered {
		r := byID[id]
		recordIndexerOutcome(id, r.latency, r.err)
		if r.err != nil {
			out.Errors[id] = fmt.Sprintf("%s: %v", id, r.err)
			continue
		}
		out.Succeeded++
		out.Results = append(out.Results, r.results...)
	}
	return out
}

// errorMessages flattens an error map for a single-line response or log line.
func errorMessages(errs map[string]string) []string {
	out := make([]string, 0, len(errs))
	for _, v := range errs {
		out = append(out, v)
	}
	return out
}
