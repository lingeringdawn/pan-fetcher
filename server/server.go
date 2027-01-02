package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lingeringdawn/pan-fetcher/config"
	"github.com/lingeringdawn/pan-fetcher/indexer"
	"github.com/lingeringdawn/pan-fetcher/internal/atomicfile"
	"github.com/lingeringdawn/pan-fetcher/internal/netguard"
	"github.com/lingeringdawn/pan-fetcher/jackett"
	"github.com/lingeringdawn/pan-fetcher/keywordfilter"
	"github.com/lingeringdawn/pan-fetcher/media"
	"github.com/lingeringdawn/pan-fetcher/notify"
	p115pkg "github.com/lingeringdawn/pan-fetcher/p115"
	"github.com/lingeringdawn/pan-fetcher/rsssite"

	"github.com/deadblue/elevengo"
)

type Agent interface {
	AddMagnetTask([]string, string, string) error
	ProcessRSSFeed(rssURL, cid, savepath, subKey string) ([]string, error)
	OfflineClear(int) error
	ListTasks() ([]p115pkg.TaskItem, error)
	ListDir(string) ([]p115pkg.DirEntry, error)
	GetEntry(string) (p115pkg.DirEntry, error)
	Mkdir(parentID, name string) (p115pkg.DirEntry, error)
	RenameEntry(entryID, newName string) error
	DeleteEntry(entryID string) error
	MoveEntry(targetDirID, entryID string) error
	Copy(targetDirID, entryID string) error
	UserGet(*elevengo.UserInfo) error
	StoreClose() error
	// Settings
	GetSettings() p115pkg.AppSettings
	UpdateSettings(s p115pkg.AppSettings) error
	// Connection test
	TestConnection() error
	// Cookies
	LoadCookiesStr() string
}

type Server struct {
	Agent                Agent
	agentMu              sync.RWMutex
	Port                 int
	Domain               string // Bind domain, e.g. "example.com" or "0.0.0.0"
	CertFile             string // TLS certificate
	KeyFile              string // TLS private key
	ProxyHTTP            string
	WeworkWH             string // WeChat Work webhook
	JackettURL           string
	JackettAPIKey        string
	JackettAdminPassword string
	jackettActive        map[string]bool // jackett indexer IDs that are activated
	jackettActiveMu      sync.Mutex
	jackettCache         []jackett.IndexerInfo
	jackettCacheMu       sync.Mutex
	jackettCacheTime     time.Time
	// jackettRefreshing is true while a background refresh is in flight, so
	// repeated page loads cannot stack overlapping Jackett list requests.
	jackettRefreshing bool
	// webSettingsCache memoises web-settings.json, validated by path/size/mtime.
	// Without it every request read and unmarshalled the file (often more than
	// once: pageData, the handler, and helpers).
	webSettingsMu      sync.Mutex
	webSettingsCache   webSettings
	webSettingsPath    string
	webSettingsSize    int64
	webSettingsModTime time.Time
	startTime          time.Time
	fsCache            map[string]fsCacheEntry
	fsCacheMu          sync.Mutex

	// Lightweight caches for expensive per-request operations
	connCheckMu       sync.Mutex
	connCheckLoggedIn bool
	connCheckTime     time.Time
	taskCountMu       sync.Mutex
	taskCountCache    int
	taskCountCacheAt  time.Time
	entryCache        map[string]p115pkg.DirEntry
	entryCacheMu      sync.Mutex

	// updateNotice holds the newest version found by the background poll, so
	// the settings page can report it without issuing its own GitHub request.
	updateNotice   string
	updateNoticeMu sync.Mutex

	// jackettCheckCancel stops the managed-Jackett update poll; nil when the
	// poll is not running. jackettCheckBase is the server lifetime context new
	// pollers derive from.
	jackettCheckMu     sync.Mutex
	jackettCheckCancel context.CancelFunc
	jackettCheckBase   context.Context

	// httpClients caches one client per proxy URL so repeated GitHub/update
	// calls reuse connections instead of building a Transport each time.
	httpClientsMu sync.Mutex
	httpClients   map[string]*http.Client

	// searchJobs holds running and recently finished interactive searches. The
	// browser polls /search/progress for live per-indexer state and the final
	// result payload; finished jobs expire so large result sets are not kept
	// forever.
	searchJobsMu sync.Mutex
	searchJobs   map[string]*searchJob

	// cfgMu guards the connection settings mutated by the settings page.
	cfgMu sync.RWMutex
}

type fsCacheEntry struct {
	entries []p115pkg.DirEntry
	expires time.Time
}

// SetAgent replaces the current agent (used after re-login).
func (s *Server) SetAgent(a Agent) {
	if pa, ok := a.(*p115pkg.Agent); ok {
		pa.Dedup = globalDedup
	}
	s.agentMu.Lock()
	s.Agent = a
	s.agentMu.Unlock()
}

// agent returns the current 115 agent under the lock. Callers that need a
// consistent view across several calls should keep the returned value.
func (s *Server) agent() Agent {
	s.agentMu.RLock()
	defer s.agentMu.RUnlock()
	return s.Agent
}

func (s *Server) invalidateFSCache(dirID string) {
	s.fsCacheMu.Lock()
	if dirID == "" {
		s.fsCache = make(map[string]fsCacheEntry)
	} else {
		delete(s.fsCache, "fs:"+dirID)
	}
	s.fsCacheMu.Unlock()
	// Also clear entry cache on modifications
	s.entryCacheMu.Lock()
	s.entryCache = make(map[string]p115pkg.DirEntry)
	s.entryCacheMu.Unlock()
}

type OfflineTask struct {
	Tasks    []string `json:"tasks"`
	Cid      string   `json:"cid"`
	SavePath string   `json:"savepath,omitempty"`
}

// taskRow is a single offline task row for the template.
type taskRow struct {
	InfoHash string
	Name     string
	Size     string
	Status   string
	Percent  float64
	URL      string
	RowClass string
}

type dashboardData struct {
	LoggedIn      bool
	Lang          string
	T             map[string]string
	Message       string
	Error         string
	Page          string
	Tasks         []taskRow
	TaskCount     int
	Logs          []string
	FSEntries     []fsEntry
	FSCrumbs      []fsBreadcrumb
	FSCurrentID   string
	FSParentID    string
	Subs          []subRow
	RssSubs       []rssSubRow
	Settings      p115pkg.AppSettings
	ProxyHTTP     string
	Domain        string
	WeworkWebhook string
	ShowQR        bool
	Cookies       string
	SearchQuery   string
	SearchKeyword string
	PageSize      int
	SearchErrors  map[string]string
	SearchSort    string
	// SearchSortDir is "asc" / "desc" while a column sort is active and "" in
	// the "取消排序" state.
	SearchSortDir  string
	SearchIndexers []string
	// SearchPayloadJSON is the complete result set of the last search, embedded
	// for the browser-side cache. Empty on a plain GET (the page then restores
	// its own per-tab snapshot from sessionStorage).
	SearchPayloadJSON template.JS
	SavedSearches     []savedSearch
	IndexerList       []indexer.IndexerInfo
	JackettLibrary    []jackett.IndexerInfo
	DedupEntries      []dedupEntry
	DashStats         dashStats
	// Issues are the unresolved runtime problems shown at the top of the
	// dashboard (subscription failures, expired login, unreachable upstreams,
	// rejected notifications). Persisted in issues.json.
	Issues               []issueView
	HasAgent             bool
	HasPassword          bool
	NotifyLog            bool
	Timezone             string
	TimezoneOptions      map[string]string
	JackettURL           string
	JackettAPIKey        string
	JackettAdminPassword string
	// JackettMode is "managed" or "external"; empty is treated as managed.
	JackettMode string
	// FilterSearchTitle reflects the aggregated-search title filter.
	FilterSearchTitle bool
	TMDBAPIKey        string
	// TMDBMissing is true when no TMDB API key is saved; the discover page then
	// shows setup guidance instead of empty result grids.
	TMDBMissing bool
	// JackettInstalled reports whether a built-in Jackett binary exists in the
	// managed install dir. The settings page offers install or uninstall, never both.
	JackettInstalled bool
	AboutVersion     string
	AutoUpdate       bool
	JackettAutoCheck bool
}

type dashStats struct {
	TotalTasks     int
	RssSubsTotal   int
	RssSubsActive  int
	ActiveIndexers int
	CacheEntries   int
	Uptime         string
	RecentItems    []notify.RecentItem
}

type dedupEntry struct {
	SubKey string
	Count  int
}

var srv *http.Server

// Version is set via ldflags at build time: -X server.Version=v0.x.x
var Version = ""

var rssJsonPath = "rss.json"

// dataDir anchors every runtime file. SetDataDir must be called during startup
// (it is derived from the database path); the default keeps relative behaviour
// for tests and for a bare `pan-fetcher server` run in the data directory.
var dataDir = "."

var dedupCachePath = "dedup-cache.json"

// Sidecar files for the dashboard's runtime-issues panel and the indexer
// status column. Re-resolved in InitDataDir like dedupCachePath.
var (
	issuesPath        = "issues.json"
	indexerHealthPath = "indexer-health.json"
)

// ---------- dedup + torrent URL cache (unified) ----------

// dedup-cache.json format:
// { "_torrent_urls": {"https://...": "hash"}, "_hash_names": {"hash": "name"}, "subKey1": {"hash1":true,...}, ... }

const torrentURLsKey = "_torrent_urls"
const torrentErrorsKey = "_torrent_errors"
const hashNamesKey = "_hash_names"
const subHashNamesKey = "_sub_hash_names"

// dedupSaveDelay batches torrent-cache updates made while resolving a feed.
// SetTorrentHash/SetTorrentError used to rewrite the whole dedup JSON (under
// the cache mutex) for every torrent link, so a large feed paid one full file
// rewrite per item.
const dedupSaveDelay = 400 * time.Millisecond

type dedupCache struct {
	mu            sync.Mutex
	subs          map[string]map[string]bool // subKey -> infoHash -> true
	torrentURLs   map[string]string          // .torrent URL -> info hash
	torrentErrors map[string]string          // .torrent URL -> last error
	hashNames     map[string]string          // infoHash -> display name (legacy global fallback)
	// subNames holds the display name each subscription's feed gave an entry.
	// The same info hash can be cached by two subscriptions with differently
	// phrased titles (each indexer names releases its own way), so a single
	// global hash -> name map would make one subscription's cache list show the
	// other subscription's title. subKey -> infoHash -> name.
	subNames     map[string]map[string]string
	totalEntries int // running counter, O(1)
	dirty        bool
	saveTimer    *time.Timer
}

var globalDedup = &dedupCache{
	subs:          make(map[string]map[string]bool),
	torrentURLs:   make(map[string]string),
	torrentErrors: make(map[string]string),
	hashNames:     make(map[string]string),
}

func (d *dedupCache) Load() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.saveTimer != nil {
		d.saveTimer.Stop()
		d.saveTimer = nil
	}
	d.dirty = false
	data, err := os.ReadFile(dedupCachePath)
	if err != nil {
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return
	}
	for k, v := range raw {
		if k == torrentURLsKey {
			var urls map[string]string
			json.Unmarshal(v, &urls)
			for url, hash := range urls {
				d.torrentURLs[url] = hash
			}
		} else if k == torrentErrorsKey {
			var errs map[string]string
			json.Unmarshal(v, &errs)
			for url, errMsg := range errs {
				d.torrentErrors[url] = errMsg
			}
		} else if k == hashNamesKey {
			var names map[string]string
			json.Unmarshal(v, &names)
			for hash, name := range names {
				d.hashNames[hash] = name
			}
		} else if k == subHashNamesKey {
			var names map[string]map[string]string
			json.Unmarshal(v, &names)
			for sub, m := range names {
				if len(m) == 0 {
					continue
				}
				if d.subNames == nil {
					d.subNames = make(map[string]map[string]string)
				}
				d.subNames[sub] = m
			}
		} else {
			// Support both legacy array format and new map format
			var list []string
			if err := json.Unmarshal(v, &list); err == nil {
				set := make(map[string]bool, len(list))
				for _, h := range list {
					set[h] = true
				}
				d.subs[k] = set
			} else {
				var set map[string]bool
				json.Unmarshal(v, &set)
				if set == nil {
					set = make(map[string]bool)
				}
				d.subs[k] = set
			}
		}
	}
	// Rebuild running counter after loading from disk
	for _, set := range d.subs {
		d.totalEntries += len(set)
	}
}

func (d *dedupCache) Save() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.saveLocked()
}

// scheduleSaveLocked marks the cache dirty and arranges one debounced write.
func (d *dedupCache) scheduleSaveLocked() {
	d.dirty = true
	if d.saveTimer == nil {
		d.saveTimer = time.AfterFunc(dedupSaveDelay, d.Flush)
	}
}

// Flush writes pending torrent-cache changes now. It is used by Shutdown and
// by tests that reload from disk immediately.
func (d *dedupCache) Flush() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.saveTimer != nil {
		d.saveTimer.Stop()
		d.saveTimer = nil
	}
	if !d.dirty {
		return
	}
	d.saveLocked()
}

// dedupStoreKey derives the key under which a release is remembered.
//
// The info hash is preferred, because the same torrent is often advertised with
// different magnet parameters and only the hash identifies it.
//
// When the link carries no xt=urn:btih — a plain .torrent URL, or a magnet built
// by an indexer that omits it — a hash of the whole string is used instead.
// Returning "" for those, as this used to, made Has() always false and Add() a
// no-op, so the same release was submitted to 115 again on every run and never
// appeared in the dedup list.
func dedupStoreKey(magnet string) string {
	if magnet == "" {
		return ""
	}
	if h := extractInfoHashFromMagnet(magnet); h != "" {
		return h
	}
	sum := sha1.Sum([]byte(magnet))
	return "raw-" + hex.EncodeToString(sum[:])
}

func (d *dedupCache) Has(subKey, magnet string) bool {
	// Deriving the key parses and lower-cases the magnet; doing it before
	// taking the mutex keeps the lock hold to a single map lookup.
	k := dedupStoreKey(magnet)
	if k == "" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	set := d.subs[subKey]
	if set == nil {
		return false
	}
	return set[k]
}

func (d *dedupCache) Add(subKey, magnet string) {
	h := dedupStoreKey(magnet)
	if h == "" {
		return
	}
	name := rsssite.ExtractNameFromMagnet(magnet)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.subs[subKey] == nil {
		d.subs[subKey] = make(map[string]bool)
	}
	if !d.subs[subKey][h] {
		d.totalEntries++
	}
	d.subs[subKey][h] = true
	// Store display name from magnet dn= parameter
	if name != "" {
		d.hashNames[h] = name
	}
}

// RemoveSub deletes all dedup entries for a given subKey.
func (d *dedupCache) RemoveSub(subKey string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if set := d.subs[subKey]; set != nil {
		d.totalEntries -= len(set)
	}
	delete(d.subs, subKey)
	delete(d.subNames, subKey)
}

// CopySub copies an existing dedup bucket to a new key when the destination has
// no data yet. It is used when a legacy subscription with a name-based key is
// split into independent subscriptions: both keep the already-seen releases,
// then accumulate new ones separately. The source bucket is left untouched.
func (d *dedupCache) CopySub(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.subs[to]) > 0 || len(d.subNames[to]) > 0 {
		return
	}
	src := d.subs[from]
	if len(src) == 0 {
		return
	}
	if d.subs == nil {
		d.subs = make(map[string]map[string]bool)
	}
	copied := make(map[string]bool, len(src))
	for h := range src {
		copied[h] = true
	}
	d.subs[to] = copied
	d.totalEntries += len(copied)
	if names := d.subNames[from]; len(names) > 0 {
		if d.subNames == nil {
			d.subNames = make(map[string]map[string]string)
		}
		nameCopy := make(map[string]string, len(names))
		for h, name := range names {
			nameCopy[h] = name
		}
		d.subNames[to] = nameCopy
	}
	d.scheduleSaveLocked()
}

// SubKeys returns all subscription keys in the dedup cache.
func (d *dedupCache) SubKeys() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	keys := make([]string, 0, len(d.subs))
	for k := range d.subs {
		keys = append(keys, k)
	}
	return keys
}

// SubCount returns the number of deduped hashes for a subKey.
func (d *dedupCache) SubCount(subKey string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.subs[subKey])
}

// TotalCount returns the total number of cached entries across all subs (O(1)).
func (d *dedupCache) TotalCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.totalEntries
}

// Hashes returns the list of info hashes for a subKey.
func (d *dedupCache) Hashes(subKey string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	set := d.subs[subKey]
	if set == nil {
		return nil
	}
	list := make([]string, 0, len(set))
	for h := range set {
		list = append(list, h)
	}
	return list
}

// ---------- torrent URL → info hash (stored inside dedup cache) ----------

func (d *dedupCache) GetTorrentHash(url string) (hash string, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	hash, ok = d.torrentURLs[url]
	return
}

func (d *dedupCache) SetTorrentHash(url, hash string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.torrentURLs[url] = hash
	delete(d.torrentErrors, url) // clear any previous error
	d.scheduleSaveLocked()
}

func (d *dedupCache) GetTorrentError(url string) (errMsg string, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	errMsg, ok = d.torrentErrors[url]
	return
}

func (d *dedupCache) SetTorrentError(url, errMsg string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.torrentErrors[url] = errMsg
	d.scheduleSaveLocked()
}

// SetDisplayName records the release title for the entry a magnet is stored
// under, for one subscription. ProcessRSSFeed calls it with the RSS item's
// title, which is the name the subscriber actually saw — more reliable than
// parsing the magnet's dn=, which some indexers leave empty or spell
// differently. Names are kept per subscription: two subscriptions can cache the
// same info hash with different titles, and neither cache list may show the
// other's wording. See GetSubHashName / handleDedupHashes.
func (d *dedupCache) SetDisplayName(subKey, magnet, name string) {
	if strings.TrimSpace(name) == "" {
		return
	}
	h := dedupStoreKey(magnet)
	if h == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.subNames == nil {
		d.subNames = make(map[string]map[string]string)
	}
	if d.subNames[subKey] == nil {
		d.subNames[subKey] = make(map[string]string)
	}
	d.subNames[subKey][h] = name
	if d.hashNames == nil {
		d.hashNames = make(map[string]string)
	}
	// Keep the global map too: it is the fallback for entries cached before
	// per-subscription names existed.
	d.hashNames[h] = name
}

// GetSubHashName returns the display name recorded for one subscription's
// entry, or "" when that subscription has no per-entry name.
func (d *dedupCache) GetSubHashName(subKey, hash string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if m := d.subNames[subKey]; m != nil {
		return m[hash]
	}
	return ""
}

func (d *dedupCache) SetHashName(hash, name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hashNames[hash] = name
	d.saveLocked()
}

func (d *dedupCache) GetHashName(hash string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hashNames[hash]
}

func (d *dedupCache) saveLocked() {
	if d.saveTimer != nil {
		d.saveTimer.Stop()
		d.saveTimer = nil
	}
	d.dirty = false
	raw := make(map[string]interface{}, len(d.subs)+3)
	urls := make(map[string]string, len(d.torrentURLs))
	for url, hash := range d.torrentURLs {
		urls[url] = hash
	}
	raw[torrentURLsKey] = urls
	errs := make(map[string]string, len(d.torrentErrors))
	for url, errMsg := range d.torrentErrors {
		errs[url] = errMsg
	}
	raw[torrentErrorsKey] = errs
	names := make(map[string]string, len(d.hashNames))
	for hash, name := range d.hashNames {
		names[hash] = name
	}
	raw[hashNamesKey] = names
	if len(d.subNames) > 0 {
		raw[subHashNamesKey] = d.subNames
	}
	for k, set := range d.subs {
		if len(set) == 0 {
			continue
		}
		list := make([]string, 0, len(set))
		for h := range set {
			list = append(list, h)
		}
		raw[k] = list
	}
	data, err := json.Marshal(raw)
	if err != nil {
		log.Printf("[dedup] save marshal error: %v", err)
		return
	}
	if err := atomicfile.WriteFile(dedupCachePath, data, 0600); err != nil {
		log.Printf("[dedup] save write error: %v", err)
	}
}

// ClearSub removes all dedup entries for a subKey and persists.
func (d *dedupCache) ClearSub(subKey string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if set := d.subs[subKey]; set != nil {
		d.totalEntries -= len(set)
	}
	delete(d.subs, subKey)
	delete(d.subNames, subKey)
	d.saveLocked()
	log.Printf("[dedup] cleared subKey=%q (%d remaining)", subKey, len(d.subs))
}

// RemoveHash removes a single hash from a subKey's dedup set.
func (d *dedupCache) RemoveHash(subKey, hash string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	set := d.subs[subKey]
	if set == nil {
		return false
	}
	if _, ok := set[hash]; !ok {
		return false
	}
	delete(set, hash)
	if m := d.subNames[subKey]; m != nil {
		delete(m, hash)
	}
	d.totalEntries--
	if len(set) == 0 {
		delete(d.subs, subKey)
	}
	d.saveLocked()
	log.Printf("[dedup] removed hash=%s from subKey=%q", hash, subKey)
	return true
}

func (d *dedupCache) AllTorrentURLs() [][2]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][2]string, 0, len(d.torrentURLs))
	for url, hash := range d.torrentURLs {
		out = append(out, [2]string{url, hash})
	}
	return out
}

func (d *dedupCache) RemoveTorrentURL(url string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	hash := d.torrentURLs[url]
	delete(d.torrentURLs, url)
	// Also remove this hash from all subKey entries so re-download is allowed
	if hash != "" {
		for _, set := range d.subs {
			delete(set, hash)
		}
	}
	d.saveLocked()
	log.Printf("[dedup] removed torrent URL mapping: %s (hash=%s)", url, hash)
}

// TorrentURLByHash returns the .torrent URL for a given info hash, or "".
func (d *dedupCache) TorrentURLByHash(hash string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for url, h := range d.torrentURLs {
		if h == hash {
			return url
		}
	}
	return ""
}

func extractInfoHashFromMagnet(magnet string) string {
	// Already a bare info hash (40 hex chars)?
	if len(magnet) == 40 {
		matched := true
		for _, c := range magnet {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				matched = false
				break
			}
		}
		if matched {
			return strings.ToLower(magnet)
		}
	}
	// Try URL-decode first (some clients double-encode)
	if decoded, err := url.QueryUnescape(magnet); err == nil && decoded != magnet {
		if h := extractInfoHashFromMagnet(decoded); h != "" {
			return h
		}
	}
	// Strip magnet:? prefix if present
	m := magnet
	if strings.HasPrefix(strings.ToLower(m), "magnet:?") {
		m = m[8:] // len("magnet:?") = 8
	}
	for _, part := range strings.Split(m, "&") {
		lower := strings.ToLower(part)
		if strings.HasPrefix(lower, "xt=urn:btih:") {
			return strings.ToLower(strings.TrimPrefix(part, "xt=urn:btih:"))
		}
		// Handle URL-encoded separator: xt=urn%3Abtih%3AHASH
		if strings.HasPrefix(lower, "xt=urn%3abtih%3a") {
			hash := strings.TrimPrefix(part, "xt=urn%3Abtih%3A")
			if decoded, err := url.QueryUnescape(hash); err == nil {
				return strings.ToLower(decoded)
			}
			return strings.ToLower(hash)
		}
	}
	return ""
}

type webSettings struct {
	Lang         string `json:"lang"`
	ChunkSize    int    `json:"chunk_size"`
	ChunkDelay   int    `json:"chunk_delay"`
	CooldownMin  int    `json:"cooldown_min"`
	CooldownMax  int    `json:"cooldown_max"`
	WebPassword  string `json:"web_password"`
	SubsInterval int    `json:"subs_interval"`
	// Notification destinations and their per-event subscriptions live in
	// webhooks.json; only the throttled log push and the timezone remain here.
	NotifyLog            bool   `json:"notify_log"`
	Timezone             string `json:"timezone"`
	JackettURL           string `json:"jackett_url"`
	JackettAPIKey        string `json:"jackett_apikey"`
	JackettAdminPassword string `json:"jackett_admin_password"`
	// JackettMode selects how Jackett is provided: "managed" means pan-fetcher
	// installs and runs it, "external" means the user runs their own instance.
	// It only changes which controls the settings page offers; the connection
	// details above are used either way.
	JackettMode string `json:"jackett_mode"`
	// JackettAutoCheck enables the periodic update check for the managed
	// Jackett install. It only checks and notifies; installing an update remains
	// a manual action on the settings page. External mode ignores it.
	JackettAutoCheck bool `json:"jackett_auto_check"`
	// FilterSearchTitle drops aggregated results whose title does not contain
	// the query. It is a pointer so "never set" is distinguishable from "set to
	// false": the feature defaults to on, and a plain bool would silently turn
	// it off for every configuration written before it existed.
	FilterSearchTitle *bool  `json:"filter_search_title,omitempty"`
	TMDBAPIKey        string `json:"tmdb_apikey"`
	PageSize          int    `json:"page_size"`
	AutoUpdate        bool   `json:"auto_update"`
}

// filterSearchTitle returns the effective title-filter setting, defaulting to
// enabled when it has never been set.
func (ws webSettings) filterSearchTitle() bool {
	if ws.FilterSearchTitle == nil {
		return true
	}
	return *ws.FilterSearchTitle
}

// boolPtr returns a pointer to v, for the settings fields that need to
// distinguish "unset" from "false".
func boolPtr(v bool) *bool { return &v }

// JackettModeManaged and JackettModeExternal are the accepted JackettMode
// values. Anything else (including empty, for existing configs) is treated as
// managed, which is the default this project ships.
const (
	JackettModeManaged  = "managed"
	JackettModeExternal = "external"
)

// defaultWebSettings is what a fresh install (no file yet) runs with.
func defaultWebSettings() webSettings {
	return webSettings{Lang: "zh", SubsInterval: 60, PageSize: 50}
}

// withDefaults fills the values loadWebSettings has always substituted when a
// config was absent or left a field empty.
func (ws webSettings) withDefaults() webSettings {
	if ws.Lang == "" {
		ws.Lang = "zh"
	}
	if ws.SubsInterval <= 0 {
		ws.SubsInterval = 60
	}
	return ws
}

// loadWebSettings returns the persisted settings, reusing the memoised copy
// while the file's path/size/mtime are unchanged.
//
// Every handler calls this (and several call it more than once through
// pageData and their own logic), so reading and unmarshalling the JSON on each
// call was a per-request disk hit on the hottest paths. The stat check keeps
// external edits visible and saveWebSettings refreshes the cache in place.
func (s *Server) loadWebSettings() webSettings {
	path := s.dataFile("web-settings.json")
	fi, err := os.Stat(path)
	if err != nil {
		return defaultWebSettings()
	}

	s.webSettingsMu.Lock()
	if s.webSettingsPath == path && s.webSettingsSize == fi.Size() && s.webSettingsModTime.Equal(fi.ModTime()) {
		ws := s.webSettingsCache
		s.webSettingsMu.Unlock()
		return ws
	}
	s.webSettingsMu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return defaultWebSettings()
	}
	var ws webSettings
	json.Unmarshal(data, &ws)
	ws = ws.withDefaults()

	s.webSettingsMu.Lock()
	s.webSettingsPath = path
	s.webSettingsSize = fi.Size()
	s.webSettingsModTime = fi.ModTime()
	s.webSettingsCache = ws
	s.webSettingsMu.Unlock()
	return ws
}

func (s *Server) saveWebSettings(ws webSettings) {
	data, _ := json.MarshalIndent(ws, "", "  ")
	path := s.dataFile("web-settings.json")
	if err := atomicfile.WriteFile(path, data, 0600); err != nil {
		// Make sure the next read does not serve the pre-write cached copy.
		s.webSettingsMu.Lock()
		s.webSettingsPath = ""
		s.webSettingsMu.Unlock()
		return
	}
	// Prime the cache with what was just written. The stat records the file's
	// new identity; if the filesystem has coarse mtime granularity, a later
	// external write with the same size and timestamp is still possible, which
	// is the same trade-off any stat-validated cache makes.
	ws = ws.withDefaults()
	if fi, err := os.Stat(path); err == nil {
		s.webSettingsMu.Lock()
		s.webSettingsPath = path
		s.webSettingsSize = fi.Size()
		s.webSettingsModTime = fi.ModTime()
		s.webSettingsCache = ws
		s.webSettingsMu.Unlock()
	}
}

func (s *Server) loadJackettEnabled() {
	if s.jackettActive != nil {
		return // already loaded
	}
	s.jackettActive = make(map[string]bool)
	data, err := os.ReadFile(s.dataFile("jackett-enabled.json"))
	if err != nil {
		return
	}
	var ids []string
	if json.Unmarshal(data, &ids) == nil {
		for _, id := range ids {
			s.jackettActive[id] = true
		}
	}
}

func (s *Server) saveJackettEnabled() {
	var ids []string
	for id := range s.jackettActive {
		ids = append(ids, id)
	}
	data, _ := json.Marshal(ids)
	_ = atomicfile.WriteFile(s.dataFile("jackett-enabled.json"), data, 0600)
}

func (s *Server) proxyHTTP() string {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.ProxyHTTP
}

func (s *Server) setProxyHTTP(v string) {
	s.cfgMu.Lock()
	s.ProxyHTTP = v
	s.cfgMu.Unlock()
}

func (s *Server) jackettURL() string {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.JackettURL
}

func (s *Server) jackettAPIKey() string {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.JackettAPIKey
}

func (s *Server) jackettAdminPassword() string {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.JackettAdminPassword
}

func (s *Server) setJackettFields(url, apiKey, adminPassword string) {
	s.cfgMu.Lock()
	s.JackettURL = url
	s.JackettAPIKey = apiKey
	s.JackettAdminPassword = adminPassword
	s.cfgMu.Unlock()
}

// isAgentLoggedIn caches the 115 connection check for 60 seconds. The lock is
// held across the (bounded) network check so concurrent page loads cannot all
// race to perform it at once.
func (s *Server) isAgentLoggedIn(agent Agent) bool {
	s.connCheckMu.Lock()
	defer s.connCheckMu.Unlock()
	if time.Since(s.connCheckTime) < 60*time.Second {
		return s.connCheckLoggedIn
	}
	ok := agent.TestConnection() == nil
	s.connCheckLoggedIn = ok
	s.connCheckTime = time.Now()
	return ok
}

func (s *Server) setTaskCount(n int) {
	s.taskCountMu.Lock()
	s.taskCountCache = n
	s.taskCountCacheAt = time.Now()
	s.taskCountMu.Unlock()
}

func (s *Server) taskCount() int {
	s.taskCountMu.Lock()
	defer s.taskCountMu.Unlock()
	return s.taskCountCache
}

// jackettConfig returns a jackett.Config populated from server settings.
func (s *Server) jackettConfig() jackett.Config {
	return jackett.Config{
		URL:           s.jackettURL(),
		APIKey:        s.jackettAPIKey(),
		AdminPassword: s.jackettAdminPassword(),
	}
}

// jackettConfigured reports whether both the URL and API key are set, which is
// the minimum needed to search. Jackett is the only search backend, so this
// gates every search entry point.
func (s *Server) jackettConfigured() bool {
	return strings.TrimSpace(s.jackettURL()) != "" && strings.TrimSpace(s.jackettAPIKey()) != ""
}

// handleJKAddToJackett adds an indexer to the linked Jackett instance via API.
// writeJSON writes a JSON object to the response, properly escaping the message.
func writeJSON(w http.ResponseWriter, ok bool, msg string) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"ok": ok, "msg": msg})
}

func (s *Server) handleJKAddToJackett(w http.ResponseWriter, r *http.Request, id string) {
	if s.jackettURL() == "" || s.jackettAPIKey() == "" {
		writeJSON(w, false, "Jackett not configured")
		return
	}
	cfg := s.jackettConfig()
	if err := jackett.AddIndexer(cfg, id); err != nil {
		log.Printf("[jackett] add %s failed: %v", id, err)
		writeJSON(w, false, err.Error())
		return
	}
	log.Printf("[jackett] %s added successfully", id)
	s.jackettActiveMu.Lock()
	if s.jackettActive == nil {
		s.jackettActive = make(map[string]bool)
	}
	s.jackettActive[id] = true
	s.saveJackettEnabled()
	s.jackettActiveMu.Unlock()
	go func() {
		if jk, err := jackett.ListIndexers(cfg); err == nil {
			s.jackettCacheMu.Lock()
			s.jackettCache = jk
			s.jackettCacheMu.Unlock()
		}
	}()
	writeJSON(w, true, "Added to Jackett")
}

func (s *Server) handleJKRemoveFromJackett(w http.ResponseWriter, r *http.Request, id string) {
	if s.jackettURL() == "" || s.jackettAPIKey() == "" {
		writeJSON(w, false, "Jackett not configured")
		return
	}
	cfg := s.jackettConfig()
	if err := jackett.DeleteIndexer(cfg, id); err != nil {
		log.Printf("[jackett] remove %s failed: %v", id, err)
		writeJSON(w, false, err.Error())
		return
	}
	log.Printf("[jackett] %s removed successfully", id)
	s.jackettActiveMu.Lock()
	if s.jackettActive != nil {
		delete(s.jackettActive, id)
		s.saveJackettEnabled()
	}
	s.jackettActiveMu.Unlock()
	go func() {
		if jk, err := jackett.ListIndexers(cfg); err == nil {
			s.jackettCacheMu.Lock()
			s.jackettCache = jk
			s.jackettCacheMu.Unlock()
		}
	}()
	writeJSON(w, true, "Removed from Jackett")
}

// ---------- log buffer ----------

type logBuffer struct {
	mu      sync.Mutex
	buf     []string
	size    int
	pos     int  // total lines written (wraps via modulo)
	wrapped bool // true after first wrap-around
}

func newLogBuffer(size int) *logBuffer {
	return &logBuffer{buf: make([]string, size), size: size}
}

func (lb *logBuffer) Write(p []byte) (int, error) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	line := strings.TrimRight(string(p), "\r\n")
	if line == "" {
		return len(p), nil
	}
	lb.buf[lb.pos%lb.size] = line
	lb.pos++
	if lb.pos >= lb.size && lb.pos%lb.size == 0 {
		lb.wrapped = true
	}
	return len(p), nil
}

// Lines returns log lines in reverse chronological order (newest first).
// If the buffer has wrapped, the newest line is preceded by a marker.
func (lb *logBuffer) Lines() []string {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	total := lb.pos
	if total > lb.size {
		total = lb.size
	}
	out := make([]string, 0, total+1)

	// Newest first: iterate backwards
	lastIdx := lb.pos - 1
	startIdx := lastIdx - total + 1
	for i := lastIdx; i >= startIdx; i-- {
		idx := i % lb.size
		if idx < 0 {
			idx += lb.size
		}
		out = append(out, lb.buf[idx])
	}

	if lb.wrapped {
		out = append(out, "--- [older logs cleared] ---")
	}
	return out
}

var logBuf = newLogBuffer(500)

// notifyLogWriter sends every log line into the notify queue for push.
type notifyLogWriter struct{}

func (w *notifyLogWriter) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\r\n")
	if line != "" {
		notify.Logf("%s", line)
	}
	return len(p), nil
}

// tzLogWriter wraps a writer and converts log timestamps to the configured timezone.
type tzLogWriter struct {
	out io.Writer
	tz  *time.Location
}

func (w *tzLogWriter) Write(p []byte) (int, error) {
	if w.tz == nil {
		return w.out.Write(p)
	}
	// Go log format: "2009/01/23 01:23:23 message" (20 chars timestamp prefix)
	line := string(p)
	if len(line) > 20 {
		t, err := time.Parse("2006/01/02 15:04:05", line[:19])
		if err == nil {
			line = t.In(w.tz).Format("2006/01/02 15:04:05") + line[19:]
		}
	}
	return w.out.Write([]byte(line))
}

var tzWriter = &tzLogWriter{out: io.MultiWriter(logBuf, os.Stderr, &notifyLogWriter{})}

var timezones = map[string]string{
	"":                    "系统默认",
	"Asia/Shanghai":       "Asia/Shanghai",
	"Asia/Tokyo":          "Asia/Tokyo",
	"Asia/Hong_Kong":      "Asia/Hong_Kong",
	"UTC":                 "UTC",
	"Europe/London":       "Europe/London",
	"America/New_York":    "America/New_York",
	"America/Los_Angeles": "America/Los_Angeles",
}

func init() {
	log.SetOutput(tzWriter)
	log.SetFlags(log.LstdFlags)
}

// SetTimezone sets the timezone for log timestamps.
func SetTimezone(tz string) {
	if tz == "" {
		tzWriter.tz = nil
		return
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		tzWriter.tz = nil
		return
	}
	tzWriter.tz = loc
}

func formatTimeInTZ(t time.Time, tz string) string {
	if tz == "" {
		return t.Format("15:04:05")
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return t.Format("15:04:05")
	}
	return t.In(loc).Format("15:04:05")
}

// ---------- web auth ----------

var (
	webPassword string
	webPwdMu    sync.RWMutex
	// webSessions maps a session token to its server-side expiry. Tokens are
	// removed once expired; changing the password revokes every token.
	webSessions = make(map[string]time.Time)
	webSessMu   sync.Mutex
	// feedToken authorises the loopback-only /rss/search requests issued by the
	// subscription runner without a web session. It is random per process.
	feedToken = randomToken(32)
)

func currentWebPassword() string {
	webPwdMu.RLock()
	defer webPwdMu.RUnlock()
	return webPassword
}

func setWebPasswordValue(v string) {
	webPwdMu.Lock()
	webPassword = v
	webPwdMu.Unlock()
}

// SetPassword configures the web login password. Empty means no auth required.
// A non-empty password is stored only as a PBKDF2 hash in memory.
func SetPassword(pw string) {
	pw = sanitizePassword(pw)
	if pw == "" {
		setWebPasswordValue("")
		return
	}
	hash, err := hashPassword(pw)
	if err != nil {
		log.Printf("[auth] failed to hash password: %v", err)
		return
	}
	setWebPasswordValue(hash)
}

// LoadPersistedPassword reads the password from web-settings.json if not already set via CLI.
func LoadPersistedPassword() {
	if currentWebPassword() != "" {
		return // CLI flag takes precedence
	}
	data, err := os.ReadFile(resolveDataFile("web-settings.json"))
	if err != nil {
		return
	}
	var ws struct {
		WebPassword string `json:"web_password"`
	}
	if err := json.Unmarshal(data, &ws); err != nil {
		return
	}
	if ws.WebPassword != "" {
		// Legacy installs stored the password in plaintext. Upgrade it to a hash
		// and rewrite the file with owner-only permissions.
		setWebPasswordValue(migrateLegacyPasswordHash(ws.WebPassword))
	}
}

// EnsureInitialWebPassword gives a brand-new installation a random password
// instead of leaving the panel open until the operator notices. Existing
// installations (web-settings.json present) are left untouched so an operator
// who deliberately disabled the password is not locked out.
//
// It returns the generated plaintext exactly once, for printing to the log.
func EnsureInitialWebPassword() (string, error) {
	if currentWebPassword() != "" {
		return "", nil
	}
	path := resolveDataFile("web-settings.json")
	if _, err := os.Stat(path); err == nil {
		log.Printf("[auth] WARNING: web login password is not set; the panel is accessible without authentication")
		return "", nil
	}
	pw, err := generatePassword(12)
	if err != nil {
		return "", err
	}
	hash, err := hashPassword(pw)
	if err != nil {
		return "", err
	}
	s := &Server{}
	ws := s.loadWebSettings()
	ws.WebPassword = hash
	s.saveWebSettings(ws)
	setWebPasswordValue(hash)
	return pw, nil
}

func newSessionToken() string {
	return randomToken(16)
}

func createSession(token string) {
	now := time.Now()
	webSessMu.Lock()
	for k, exp := range webSessions {
		if now.After(exp) {
			delete(webSessions, k)
		}
	}
	webSessions[token] = now.Add(sessionTTL)
	webSessMu.Unlock()
}

func revokeAllSessions() {
	webSessMu.Lock()
	webSessions = make(map[string]time.Time)
	webSessMu.Unlock()
}

func (s *Server) authCheck(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWebPassword() == "" {
			next(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		cookie, err := r.Cookie("r2c_session")
		if err != nil || !validSession(cookie.Value) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func validSession(token string) bool {
	if token == "" {
		return false
	}
	webSessMu.Lock()
	defer webSessMu.Unlock()
	exp, ok := webSessions[token]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(webSessions, token)
		return false
	}
	return true
}

// ---------- i18n ----------

// ---------- server lifecycle ----------

func New(agent *p115pkg.Agent, port int) *Server {
	s := &Server{Port: port, startTime: time.Now(), fsCache: make(map[string]fsCacheEntry), entryCache: make(map[string]p115pkg.DirEntry)}
	if agent != nil {
		agent.Dedup = globalDedup
		s.Agent = agent
	}
	// Anchor all runtime files to the data directory before anything reads them.
	// Without this the sidecar files resolve against the process working
	// directory, which self-update changes on restart.
	InitDataDir(s.databasePathAbs())
	// Pre-load Jackett settings from web-settings.json
	ws := s.loadWebSettings()
	s.setJackettFields(ws.JackettURL, ws.JackettAPIKey, ws.JackettAdminPassword)
	// Restore language preference from persisted settings
	if ws.Lang != "" && s.agent() != nil {
		st := s.agent().GetSettings()
		st.Lang = ws.Lang
		s.agent().UpdateSettings(st)
	}
	// Apply proxy to Jackett client (same as engine)
	cfg, _, _ := config.LoadWithOptions(config.CLIParams{}, config.LoadOptions{})
	if cfg.Proxy.HTTP != "" {
		s.setProxyHTTP(cfg.Proxy.HTTP)
		jackett.SetProxy(cfg.Proxy.HTTP)
		media.SetTMDBProxy(cfg.Proxy.HTTP)
	}
	// Init TMDB client (after proxy is configured)
	if ws.TMDBAPIKey != "" {
		media.InitTMDB(ws.TMDBAPIKey)
	}
	// Warm Jackett cache in background
	if s.jackettURL() != "" && s.jackettAPIKey() != "" {
		go func() {
			if jk, err := jackett.ListIndexers(s.jackettConfig()); err == nil {
				s.jackettCacheMu.Lock()
				s.jackettCache = jk
				s.jackettCacheTime = time.Now()
				s.jackettCacheMu.Unlock()
				log.Printf("[jackett] cache warmed: %d indexers", len(jk))
			} else {
				log.Printf("[jackett] cache warm failed: %v", err)
			}
		}()
	}
	return s
}

// SetDomain sets the domain to bind the server to.
func (s *Server) SetDomain(domain string) {
	s.Domain = domain
}

// SetTLS configures TLS certificate and key for HTTPS.
func (s *Server) SetTLS(certFile, keyFile string) {
	s.CertFile = certFile
	s.KeyFile = keyFile
}

// LoadProxyConfig reads proxy settings from config.toml.
func (s *Server) LoadProxyConfig() {
	cfg, _, err := config.LoadWithOptions(config.CLIParams{}, config.LoadOptions{})
	if err == nil && cfg.Proxy.HTTP != "" {
		s.setProxyHTTP(cfg.Proxy.HTTP)
		media.SetTMDBProxy(cfg.Proxy.HTTP)
	}
}

// httpClient returns an HTTP client that respects the configured proxy.
// httpClient returns the HTTP client used for outbound calls to GitHub and
// Jackett.
//
// http.DefaultClient has no timeout, so a hung peer would block a request
// handler indefinitely. The shared client below always carries one; returning
// the default would silently drop that guarantee whenever no proxy is set.
func (s *Server) httpClient() *http.Client {
	proxy := s.proxyHTTP()
	if proxy == "" {
		return sharedHTTPClient
	}
	s.httpClientsMu.Lock()
	defer s.httpClientsMu.Unlock()
	if s.httpClients == nil {
		s.httpClients = make(map[string]*http.Client)
	}
	if c, ok := s.httpClients[proxy]; ok {
		return c
	}
	proxyURL, err := url.Parse(proxy)
	if err != nil {
		return sharedHTTPClient
	}
	c := &http.Client{
		Transport: netguard.GuardedTransport(&http.Transport{Proxy: http.ProxyURL(proxyURL)}),
		Timeout:   60 * time.Second,
	}
	s.httpClients[proxy] = c
	return c
}

// sharedHTTPClient is used when no proxy is configured.
var sharedHTTPClient = &http.Client{
	Timeout:   60 * time.Second,
	Transport: netguard.GuardedTransport(nil),
}

// LoadNotifyConfig reads notification webhook and Jackett settings from config.toml.
func (s *Server) LoadNotifyConfig() {
	cfg, _, err := config.LoadWithOptions(config.CLIParams{}, config.LoadOptions{})
	if err == nil {
		if cfg.Notify.WeworkWebhook != "" {
			s.WeworkWH = cfg.Notify.WeworkWebhook
			notify.SetWebhook(cfg.Notify.WeworkWebhook)
		}
	}
	// Load timezone setting
	ws := s.loadWebSettings()
	SetTimezone(ws.Timezone)
	notify.SetTimezone(ws.Timezone)
	notify.SetLogEnabled(ws.NotifyLog)
	s.ReloadNotifyChannels()
}

// notifyWebhooksPath is where the generic webhook channel list is stored.
func (s *Server) notifyWebhooksPath() string {
	return s.dataFile("webhooks.json")
}

// ReloadNotifyChannels rebuilds the channel list from stored configuration.
//
// It is called at startup and after the settings page changes anything, so an
// edit takes effect without a restart.
func (s *Server) ReloadNotifyChannels() {
	notify.SetRouterDataDir(dataDir)

	hooks, err := notify.LoadWebhooks(s.notifyWebhooksPath())
	if err != nil {
		log.Printf("[notify] 读取 webhook 配置失败: %v", err)
		hooks = nil
	}

	// Fold a pre-existing WeChat Work URL into the list, so every destination
	// lives in one place from here on.
	legacy := s.WeworkWH
	if legacy == "" {
		legacy = notify.Webhook()
	}
	if migrated, changed := notify.MigrateLegacyWework(legacy, hooks); changed {
		if len(migrated) != len(hooks) {
			// A new entry was created: persist it.
			hooks = migrated
			if err := notify.SaveWebhooks(s.notifyWebhooksPath(), hooks); err != nil {
				log.Printf("[notify] 迁移企业微信配置失败: %v", err)
			} else {
				log.Printf("[notify] 已将企业微信 Webhook 整合进通知列表")
			}
		} else {
			// The entry already exists, so nothing was migrated. Reporting a
			// migration here would be a lie on every single startup.
			log.Printf("[notify] 企业微信已在通知列表中，忽略旧配置项")
		}
		// Clear the legacy setting either way, so the next startup takes the
		// branch above instead of repeating this message forever.
		s.WeworkWH = ""
		notify.SetWebhook("")
		_ = config.SaveNotifyWebhook("")
	}

	channels := notify.BuildChannels(hooks)
	notify.SetChannels(channels)

	// The log pusher is deliberately outside the event router: it owns the
	// per-second throttle and the notify_log toggle, and routing log events as
	// well would deliver every line twice. It still needs a destination, which
	// is the WeChat Work entry when the list has one.
	logTarget := ""
	for _, h := range hooks {
		if notify.NormalizeKind(h.Kind) == notify.KindWework && h.Enabled {
			logTarget = h.URL
			break
		}
	}
	notify.SetWebhook(logTarget)

	enabled := 0
	for _, h := range hooks {
		if h.Enabled {
			enabled++
		}
	}
	log.Printf("[notify] 通知渠道已加载: %d 个（其中启用 %d 个）", len(channels), enabled)
}

// loadWebhookConfigs returns the stored webhook channels.
func (s *Server) loadWebhookConfigs() []notify.WebhookConfig {
	hooks, err := notify.LoadWebhooks(s.notifyWebhooksPath())
	if err != nil {
		log.Printf("[notify] 读取 webhook 配置失败: %v", err)
		return nil
	}
	return hooks
}

// saveWebhookConfigs persists the webhook channels and re-registers them.
func (s *Server) saveWebhookConfigs(hooks []notify.WebhookConfig) error {
	if err := notify.SaveWebhooks(s.notifyWebhooksPath(), hooks); err != nil {
		return err
	}
	s.ReloadNotifyChannels()
	return nil
}

// LoadJackettConfig reads Jackett settings from web-settings.json.
func (s *Server) LoadJackettConfig() {
	ws := s.loadWebSettings()
	s.setJackettFields(ws.JackettURL, ws.JackettAPIKey, ws.JackettAdminPassword)
}

// saveProxyConfig persists the current proxy setting to config.toml.
func (s *Server) saveProxyConfig() {
	_ = config.SaveProxy(s.proxyHTTP())
}

func maskWebhook(url string) string {
	if len(url) > 40 {
		return url[:35] + "..."
	}
	return url
}

func (s *Server) Start(ctx context.Context) error {
	mux := http.NewServeMux()
	s.registerRoutes(mux)

	bindHost := strings.TrimSpace(s.Domain)
	addr := s.listenAddr()
	srv = &http.Server{
		Addr:              addr,
		Handler:           securityHeaders(csrfGuard(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	// Load caches
	globalDedup.Load()
	rsssite.SetTorrentHashCache(globalDedup)
	notify.SetDataDir(dataDir)
	notify.LoadRecentItems()

	// Runtime issues and indexer health survive restarts: the problems they
	// report (dead upstream, expired login, rejecting webhook) outlive a process.
	runtimeIssues.SetPath(issuesPath)
	runtimeIssues.Load()
	indexerHealth.SetPath(indexerHealthPath)
	indexerHealth.Load()
	// Delivery failures from the notify router become dashboard issues; a later
	// successful delivery to the same channel clears them again.
	notify.SetDeliveryObserver(func(channel string, event notify.EventType, err error) {
		key := "notify:" + channel
		if err != nil {
			runtimeIssues.Raise(key, IssueWarning, "notify", channel, string(event)+": "+err.Error())
			return
		}
		runtimeIssues.Resolve(key)
	})

	// Populate task count cache asynchronously (don't block startup)
	go func() {
		if s.agent() != nil {
			if tasks, err := s.agent().ListTasks(); err == nil {
				s.setTaskCount(len(tasks))
			}
		}
	}()

	// Start subscription auto-runner
	go s.autoRunSubscriptions()

	// Periodically check for updates when the user opted in. This only detects
	// and reports: applying an update restarts the server, so it stays a
	// deliberate action taken from the settings page.
	if s.loadWebSettings().AutoUpdate {
		go s.autoCheckUpdates()
	}

	// Managed Jackett update checks are opt-in and ignore external installs.
	// Applying an update is still a manual action from the settings page.
	s.startJackettAutoCheck(ctx)
	defer s.stopJackettAutoCheck()

	useTLS := s.CertFile != "" && s.KeyFile != ""
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	displayHost := bindHost
	if displayHost == "" {
		displayHost = "0.0.0.0"
	}
	log.Printf("server started on %s://%s:%d\n", scheme, displayHost, s.Port)
	// Announce the startup so notification channels subscribed to
	// server.started learn the service is back (useful after a self-update).
	notify.DispatchEvent(notify.ServerStartedEvent(s.Port), true)
	if useTLS {
		return srv.ListenAndServeTLS(s.CertFile, s.KeyFile)
	}
	return srv.ListenAndServe()
}

// listenAddr returns the address passed to the HTTP server. An empty Domain
// keeps the historical "all interfaces" behaviour; anything else binds exactly
// that host.
func (s *Server) listenAddr() string {
	return net.JoinHostPort(strings.TrimSpace(s.Domain), strconv.Itoa(s.Port))
}

// autoCheckUpdates polls for a newer release on a fixed cadence when the user
// has opted in.
//
// It deliberately does not install: applying an update restarts the server and
// would interrupt RSS polling and in-flight downloads, so the release page
// stays the place where the user commits to it. A discovered version is stored
// so the settings page can report it without waiting for its own request, and a
// notification is sent once per newly seen version.
func (s *Server) autoCheckUpdates() {
	// Give the server a moment to settle before the first poll.
	time.Sleep(1 * time.Minute)

	var lastSeen string
	for {
		ws := s.loadWebSettings()
		if !ws.AutoUpdate {
			return // switched off in the settings page
		}

		// Fixed, and deliberately independent of SubsInterval.
		//
		// How often to notice a new release has nothing to do with how often to
		// poll feeds, and sharing the setting meant editing the subscription
		// interval silently changed the update check as well. Six hours is often
		// enough to be useful and leaves the unauthenticated GitHub API quota
		// (60 requests/hour) essentially untouched.
		const interval = 6 * time.Hour

		if latest := s.latestReleaseTag(); latest != "" && latest != lastSeen {
			lastSeen = latest
			if compareVersion(latest, Version) > 0 {
				s.updateNoticeMu.Lock()
				s.updateNotice = latest
				s.updateNoticeMu.Unlock()
				log.Printf("[update] 发现新版本 %s（当前 %s），请前往设置页手动更新", latest, Version)
				notify.DispatchEvent(notify.UpdateAvailableEvent(latest, Version), true)
			}
		}

		time.Sleep(interval)
	}
}

// latestReleaseTag returns the tag name of the newest GitHub release, or "" if
// it cannot be determined. Errors are swallowed: a background poll must not
// spam the log when the machine is offline.
func (s *Server) latestReleaseTag() string {
	resp, err := s.httpClient().Get("https://api.github.com/repos/lingeringdawn/pan-fetcher/releases/latest")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return ""
	}
	return release.TagName
}

// Managed-Jackett update polling cadence. The initial delay gives startup and
// Jackett's own boot sequence time to settle; six hours matches the app update
// poll and keeps the unauthenticated GitHub API quota essentially untouched.
const (
	jackettUpdateCheckInitialDelay = time.Minute
	jackettUpdateCheckInterval     = 6 * time.Hour
)

// fetchJackettUpdateStatus is jackett.CheckUpdate behind a variable so the
// background checker can be tested without contacting GitHub.
var fetchJackettUpdateStatus = jackett.CheckUpdate

// startJackettAutoCheck binds the managed-Jackett update poll to ctx and starts
// it when the current settings opt in.
func (s *Server) startJackettAutoCheck(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.jackettCheckMu.Lock()
	s.jackettCheckBase = ctx
	s.jackettCheckMu.Unlock()
	s.syncJackettAutoCheck()
}

// stopJackettAutoCheck cancels the poll and clears its lifecycle state.
func (s *Server) stopJackettAutoCheck() {
	s.jackettCheckMu.Lock()
	defer s.jackettCheckMu.Unlock()
	if s.jackettCheckCancel != nil {
		s.jackettCheckCancel()
		s.jackettCheckCancel = nil
	}
}

// syncJackettAutoCheck starts or stops the poll so it matches the saved
// settings. It runs at startup and after every settings save, so toggling the
// switch takes effect immediately rather than only after a restart.
func (s *Server) syncJackettAutoCheck() {
	ws := s.loadWebSettings()
	want := ws.JackettAutoCheck && normalizeJackettMode(ws.JackettMode) == JackettModeManaged

	s.jackettCheckMu.Lock()
	defer s.jackettCheckMu.Unlock()
	if !want {
		if s.jackettCheckCancel != nil {
			s.jackettCheckCancel()
			s.jackettCheckCancel = nil
		}
		return
	}
	if s.jackettCheckCancel != nil {
		return
	}
	parent := s.jackettCheckBase
	if parent == nil {
		parent = context.Background()
	}
	if parent.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.jackettCheckCancel = cancel
	go s.autoCheckJackettUpdates(ctx)
}

// autoCheckJackettUpdates periodically checks the managed Jackett install for
// a newer release. It never installs one: replacing Jackett stops the running
// instance and remains a deliberate action on the settings page.
func (s *Server) autoCheckJackettUpdates(ctx context.Context) {
	s.autoCheckJackettUpdatesEvery(ctx, jackettUpdateCheckInitialDelay, jackettUpdateCheckInterval)
}

// autoCheckJackettUpdatesEvery is autoCheckJackettUpdates with explicit delays
// so tests do not have to wait for the production cadence.
func (s *Server) autoCheckJackettUpdatesEvery(ctx context.Context, initialDelay, interval time.Duration) {
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()
	var lastSeen string
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		lastSeen = s.checkJackettUpdateOnce(ctx, lastSeen)
		timer.Reset(interval)
	}
}

// checkJackettUpdateOnce performs one background check and returns the latest
// version a notification was sent for. The caller carries that value between
// ticks so a pending update is reported once, not on every poll.
func (s *Server) checkJackettUpdateOnce(ctx context.Context, lastSeen string) string {
	ws := s.loadWebSettings()
	if !ws.JackettAutoCheck || normalizeJackettMode(ws.JackettMode) != JackettModeManaged {
		return lastSeen
	}
	dir := s.jackettInstallDir()
	if _, err := os.Stat(filepath.Join(dir, "jackett")); err != nil {
		return lastSeen
	}

	st := fetchJackettUpdateStatus(ctx, dir)
	if ctx.Err() != nil || st.Error != "" || !st.HasUpdate || st.Latest == "" {
		return lastSeen
	}
	if st.Latest == lastSeen {
		return lastSeen
	}

	installed := st.Installed
	if strings.TrimSpace(installed) == "" {
		installed = "unknown"
	}
	log.Printf("[jackett] 发现新版本 %s（当前 %s），请前往设置页手动更新", st.Latest, installed)
	notify.DispatchEvent(notify.JackettUpdateAvailableEvent(st.Latest, st.Installed), true)
	return st.Latest
}

// Subscription scheduling constants.
const (
	// subFeedGap spaces out consecutive feeds in one pass, so a burst of
	// subscriptions does not hammer the indexers back to back.
	subFeedGap = 30 * time.Second
	// subsStartupDelay gives the server time to finish starting: the first poll
	// issues HTTP requests against our own listener.
	subsStartupDelay = 2 * time.Minute
)

// errSubsAlreadyRunning is returned when a subscription is already being run.
var errSubsAlreadyRunning = errors.New("subscription is already running")

// subsRunMu guards subsRunning.
var (
	subsRunMu   sync.Mutex
	subsRunning = make(map[string]bool)
)

// runSubscription runs one subscription once and reports how many new items were
// submitted.
//
// All three entry points — the scheduler, the "run now" button and quick start —
// go through this, so the keyword merge, the dedup accounting and the
// notification cannot drift apart between copies.
//
// A subscription that is already running is refused rather than started twice.
// ProcessRSSFeed checks the dedup cache, submits, and only then records the
// hashes; two concurrent runs would both pass that check and submit the same
// releases twice.
func (s *Server) runSubscription(subKey, feedURL, cid, savepath, filter string) (int, error) {
	displayName := s.subscriptionLabelForKey(subKey)
	if s.agent() == nil {
		err := errors.New("115 未登录")
		s.recordSubscriptionFailure(subKey, displayName, err)
		return 0, err
	}

	subsRunMu.Lock()
	if subsRunning[subKey] {
		subsRunMu.Unlock()
		return 0, errSubsAlreadyRunning
	}
	subsRunning[subKey] = true
	subsRunMu.Unlock()
	defer func() {
		subsRunMu.Lock()
		delete(subsRunning, subKey)
		subsRunMu.Unlock()
	}()
	// The management list shows the latest execution time. Record it when the
	// run actually starts; quick-grab calls with a URL key match no stored
	// subscription and are ignored.
	s.touchRssSubLastRun(subKey, time.Now())

	// Relative URLs point at our own RSS endpoint.
	if strings.HasPrefix(feedURL, "/") {
		feedURL = fmt.Sprintf("http://127.0.0.1:%d%s", s.Port, feedURL)
	}
	target := ensureKeywordParam(feedURL, filter)
	target = s.withFeedToken(target)

	before := globalDedup.SubCount(subKey)
	names, err := s.agent().ProcessRSSFeed(target, cid, savepath, subKey)
	after := globalDedup.SubCount(subKey)

	newItems := after - before
	if newItems < 0 {
		// The cache was cleared while the feed ran; report nothing new rather
		// than a negative count.
		newItems = 0
	}
	if newItems > 0 {
		notify.RecordItems(displayName, names)
		notify.DispatchEvent(notify.RSSFoundEvent(displayName, newItems, names), true)
	}
	if err != nil {
		s.recordSubscriptionFailure(subKey, displayName, err)
		return newItems, err
	}
	// Recovered: an issue existed before this run, so the transition was
	// failure → success and subscribers are told once.
	if runtimeIssues.Resolve("sub:" + subKey) {
		notify.DispatchEvent(notify.SubRecoveredEvent(displayName), true)
	}
	if newItems > 0 {
		// A successful submission proves the 115 session is usable again.
		runtimeIssues.Resolve("auth:115")
	}
	return newItems, nil
}

// subscriptionLabelForKey resolves the friendly "name (#id)" label for a stored
// subscription. Keys that do not belong to rss.json (quick-grab URLs and tests
// calling runSubscription directly) keep the key itself as their label.
func (s *Server) subscriptionLabelForKey(subKey string) string {
	if subKey == "" {
		return ""
	}
	if feeds, err := s.readRssFeedsErr(); err == nil {
		for _, entries := range feeds {
			for _, e := range entries {
				if e.runKey() == subKey {
					return e.displayLabel()
				}
			}
		}
	}
	return subKey
}

// recordSubscriptionFailure records a failed subscription run.
//
// The notification is sent only on the transition into failure: Raise returns
// true for a new entry only, so the 5/10/20/40-minute retries of the same
// failure do not turn into a stream of messages. The matching recovery event is
// sent from runSubscription when the entry is resolved by a later success.
func (s *Server) recordSubscriptionFailure(subKey, displayName string, err error) {
	if err == nil {
		return
	}
	if runtimeIssues.Raise("sub:"+subKey, IssueError, "sub", displayName, err.Error()) {
		notify.DispatchEvent(notify.SubFailedEvent(displayName, err.Error()), true)
	}
	if isP115AuthError(err) {
		runtimeIssues.Raise("auth:115", IssueError, "auth", "", err.Error())
	}
}

// isP115AuthError reports whether err means the 115 session must be restored.
func isP115AuthError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "115 未登录") ||
		strings.Contains(msg, "115 授权失败") ||
		strings.Contains(msg, "登录已失效")
}

// retryBackoff returns how long to wait before retrying a failed subscription.
//
// Five minutes, doubling per consecutive failure and capped at forty: a feed that
// keeps failing is more likely broken than momentarily unlucky, and should not be
// retried as eagerly as one that failed once.
func retryBackoff(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}
	if failures > 4 {
		failures = 4
	}
	return time.Duration(1<<uint(failures-1)) * 5 * time.Minute
}

// autoRunSubscriptions runs enabled subscriptions on their own schedules.
//
// Each subscription carries its own next-run time instead of sharing one global
// cycle, so a failure retries after a short backoff while subscriptions that
// succeeded are not re-run early.
//
// The previous version kept a retry map that was never written to — the only
// mutation was an unconditional delete right after the run — so its promised
// "exponential backoff" never happened and a failed feed simply waited out the
// whole interval.
func (s *Server) autoRunSubscriptions() {
	time.Sleep(subsStartupDelay)

	type subState struct {
		nextRun  time.Time
		failures int
	}
	states := make(map[int64]*subState)

	for {
		ws := s.loadWebSettings()
		cycle := time.Duration(ws.SubsInterval) * time.Minute
		if cycle <= 0 {
			cycle = 60 * time.Minute
		}

		feeds, err := s.readRssFeedsErr()
		if err != nil {
			// A broken or unreadable file is not the same as having no
			// subscriptions, and must not be reported as one.
			log.Printf("[auto-sub] 订阅配置读取失败: %v", err)
			runtimeIssues.Raise("config:rss", IssueError, "config", "", err.Error())
			time.Sleep(time.Minute)
			continue
		}
		runtimeIssues.Resolve("config:rss")

		now := time.Now()
		var due []rssFeedEntry
		seen := make(map[int64]bool)
		for _, entries := range feeds {
			for _, e := range entries {
				if !e.Enabled {
					continue
				}
				// Ids, not names, identify scheduler state: two subscriptions may
				// legitimately share a display name.
				seen[e.ID] = true
				if strings.TrimSpace(e.Cid) == "" {
					// Without a target folder this can never run. Say so: the old
					// code skipped it silently and still counted it as executed.
					log.Printf("[auto-sub] 跳过 %q: 未设置保存目录（cid）", e.displayLabel())
					continue
				}
				st := states[e.ID]
				if st == nil {
					st = &subState{}
					states[e.ID] = st
				}
				if !now.Before(st.nextRun) {
					due = append(due, e)
				}
			}
		}
		// Drop state for subscriptions that were deleted or disabled.
		for id := range states {
			if !seen[id] {
				delete(states, id)
			}
		}

		ran, failed := 0, 0
		for i, e := range due {
			if i > 0 {
				time.Sleep(subFeedGap)
			}
			log.Printf("[auto-sub] 执行: %s", e.displayLabel())
			newItems, err := s.runSubscription(e.runKey(), e.URL, e.Cid, e.SavePath, e.Filter)

			st := states[e.ID]
			if st == nil {
				continue
			}
			if errors.Is(err, errSubsAlreadyRunning) {
				// Running elsewhere; leave the schedule alone so this pass counts
				// as neither a success nor a failure.
				log.Printf("[auto-sub] %s 正在被其他操作执行，本轮跳过", e.displayLabel())
				continue
			}
			if err != nil {
				failed++
				st.failures++
				backoff := retryBackoff(st.failures)
				st.nextRun = time.Now().Add(backoff)
				log.Printf("[auto-sub] 失败 %s（连续第 %d 次）: %v；%s 后重试",
					e.displayLabel(), st.failures, err, backoff)
				continue
			}
			ran++
			st.failures = 0
			st.nextRun = time.Now().Add(cycle)
			if newItems > 0 {
				log.Printf("[auto-sub] %s 新增 %d 条", e.displayLabel(), newItems)
			}
		}

		// Sleep until the earliest pending run, never past one cycle: the
		// subscription list may be edited in the meantime.
		wait := cycle
		for _, st := range states {
			if d := time.Until(st.nextRun); d > 0 && d < wait {
				wait = d
			}
		}
		if wait < time.Second {
			wait = time.Second
		}
		if len(due) == 0 {
			log.Printf("[auto-sub] 无可执行的订阅，%s 后检查", wait.Round(time.Second))
		} else {
			log.Printf("[auto-sub] 本轮 %d 成功 / %d 失败，%s 后检查",
				ran, failed, wait.Round(time.Second))
		}
		time.Sleep(wait)
	}
}

func (s *Server) Shutdown(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if srv != nil {
		if err := srv.Shutdown(ctx); err != nil {
			return err
		}
	}
	runtimeIssues.Flush()
	indexerHealth.Flush()
	globalDedup.Flush()
	if s.agent() != nil {
		if err := s.agent().StoreClose(); err != nil {
			log.Printf("failed to close database: %v\n", err)
		}
	}
	log.Printf("server stopped properly\n")
	return nil
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/login", s.handleLogin)
	mux.HandleFunc("/", s.authCheck(s.handleDashboard))
	mux.HandleFunc("/tasks", s.authCheck(s.handleTasks))
	mux.HandleFunc("/add", s.authCheck(s.handleAddTask))
	mux.HandleFunc("/rss/feed", s.authCheck(s.handleRSSFeed))
	mux.HandleFunc("/clear", s.authCheck(s.handleClearTask))
	mux.HandleFunc("/fs", s.authCheck(s.handleFileSystem))
	mux.HandleFunc("/api/fs/mkdir", s.authCheck(s.handleFSMkdir))
	mux.HandleFunc("/api/fs/rename", s.authCheck(s.handleFSRename))
	mux.HandleFunc("/api/fs/delete", s.authCheck(s.handleFSDelete))
	mux.HandleFunc("/api/fs/move", s.authCheck(s.handleFSMove))
	mux.HandleFunc("/api/fs/copy", s.authCheck(s.handleFSCopy))
	mux.HandleFunc("/subs", s.authCheck(s.handleSubscriptions))
	mux.HandleFunc("/subs/run", s.authCheck(s.handleSubsRun))
	mux.HandleFunc("/subs/toggle-all", s.authCheck(s.handleSubsToggleAll))
	mux.HandleFunc("/dedup/clear-all", s.authCheck(s.handleDedupClearAll))
	mux.HandleFunc("/settings", s.authCheck(s.handleSettings))
	mux.HandleFunc("/login/qrcode", s.authCheck(s.handleQRLogin))
	mux.HandleFunc("/login/cookies", s.authCheck(s.handleCookiesLogin))
	mux.HandleFunc("/logout", s.handleLogout)
	mux.HandleFunc("/settings/test115", s.authCheck(s.handleTest115))
	mux.HandleFunc("/settings/test-jackett", s.authCheck(s.handleTestJackett))
	mux.HandleFunc("/api/webhooks", s.authCheck(s.handleWebhooks))
	mux.HandleFunc("/issues/dismiss", s.authCheck(s.handleDismissIssue))
	mux.HandleFunc("/settings/restart", s.authCheck(s.handleRestart))
	mux.HandleFunc("/settings/check-update", s.authCheck(s.handleCheckUpdate))
	mux.HandleFunc("/settings/update", s.authCheck(s.handleDoUpdate))
	mux.HandleFunc("/search", s.authCheck(s.handleSearch))
	mux.HandleFunc("/search/start", s.authCheck(s.handleSearchStart))
	mux.HandleFunc("/search/progress", s.authCheck(s.handleSearchProgress))
	mux.HandleFunc("/discover", s.authCheck(s.handleDiscover))
	mux.HandleFunc("/indexers", s.authCheck(s.handleIndexers))
	mux.HandleFunc("/indexers/jackett", s.authCheck(s.handleJackettList))
	mux.HandleFunc("/indexers/jackett/all", s.authCheck(s.handleJackettAll))
	mux.HandleFunc("/indexers/jackett/add", s.authCheck(s.handleJackettAdd))
	mux.HandleFunc("/indexers/jackett/discover", s.authCheck(s.handleJackettDiscover))
	mux.HandleFunc("/indexers/jackett/install", s.authCheck(s.handleJackettInstall))
	mux.HandleFunc("/indexers/jackett/start", s.authCheck(s.handleJackettStart))
	mux.HandleFunc("/indexers/jackett/env", s.authCheck(s.handleJackettEnv))
	mux.HandleFunc("/indexers/jackett/install-deps", s.authCheck(s.handleJackettInstallDeps))
	mux.HandleFunc("/indexers/jackett/check-update", s.authCheck(s.handleJackettCheckUpdate))
	mux.HandleFunc("/indexers/jackett/update", s.authCheck(s.handleJackettUpdate))
	mux.HandleFunc("/indexers/jackett/uninstall", s.authCheck(s.handleJackettUninstall))
	mux.HandleFunc("/search/subscribe", s.authCheck(s.handleSearchSubscribe))
	mux.HandleFunc("/rss/search", s.authOrFeedToken(s.handleRssSearch))
	mux.HandleFunc("/subs/dirs", s.authCheck(s.handleSubsDirs))
	mux.HandleFunc("/dedup/clear", s.authCheck(s.handleDedupClear))
	mux.HandleFunc("/api/dedup/hashes", s.authCheck(s.handleDedupHashes))
	mux.HandleFunc("/api/dedup/remove-hash", s.authCheck(s.handleDedupRemoveHash))
	mux.HandleFunc("/torrent", s.authCheck(s.handleTorrent))
	mux.HandleFunc("/torrent/clear", s.authCheck(s.handleTorrentClear))
	mux.HandleFunc("/log", s.authCheck(s.handleLogPage))
	mux.HandleFunc("/about", s.authCheck(s.handleAbout))
	mux.HandleFunc("/api/tasks", s.authCheck(s.handleAPITasks))
	mux.HandleFunc("/api/logs", s.authCheck(s.handleAPILogs))
	mux.HandleFunc("/api/tmdb/search", s.authCheck(s.handleTMDBSearch))
	mux.HandleFunc("/api/tmdb/trending", s.authCheck(s.handleTMDBTrending))
	mux.HandleFunc("/api/tmdb/genres", s.authCheck(s.handleTMDBGenres))
	mux.HandleFunc("/api/tmdb/languages", s.authCheck(s.handleTMDBLanguages))
	mux.HandleFunc("/api/tmdb/detail", s.authCheck(s.handleTMDBDetail))
	mux.HandleFunc("/api/lang", s.authCheck(s.handleAPILang))
}

// ---------- aggregated RSS search endpoint ----------

func (s *Server) handleRssSearch(w http.ResponseWriter, r *http.Request) {
	// The subscription runner authenticates with the loopback feed token. Every
	// other caller is subject to a bounded request rate so a single client
	// cannot fan out unbounded Jackett searches.
	if currentWebPassword() != "" &&
		subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("feed_token")), []byte(feedToken)) != 1 {
		if !rssRequestLimiter.allow(clientIP(r)) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		http.Error(w, "missing q parameter", http.StatusBadRequest)
		return
	}
	if len(q) > 256 {
		http.Error(w, "q parameter too long", http.StatusBadRequest)
		return
	}
	if !s.jackettConfigured() {
		http.Error(w, "jackett not configured", http.StatusServiceUnavailable)
		return
	}

	// Parse indexers from comma-separated list. IDs may carry a "jackett:"
	// prefix depending on how the subscription URL was generated.
	var indexers []string
	if idxStr := r.URL.Query().Get("indexers"); idxStr != "" {
		for _, id := range strings.Split(idxStr, ",") {
			id = strings.TrimPrefix(strings.TrimSpace(id), "jackett:")
			if id != "" {
				indexers = append(indexers, id)
			}
		}
	}
	if len(indexers) > 50 {
		http.Error(w, "too many indexers requested", http.StatusBadRequest)
		return
	}

	sortBy := strings.TrimSpace(r.URL.Query().Get("sort"))
	if sortBy == "" {
		sortBy = "date"
	}

	s.jackettActiveMu.Lock()
	s.loadJackettEnabled()
	jackettActiveSet := make(map[string]bool)
	for id := range s.jackettActive {
		jackettActiveSet[id] = true
	}
	s.jackettActiveMu.Unlock()

	selectedLower := make(map[string]bool, len(indexers))
	for _, id := range indexers {
		selectedLower[strings.ToLower(id)] = true
	}

	se := indexer.SearchAllErrors{Errors: make(map[string]string)}
	// With an explicit selection, query just those indexers: the aggregate
	// endpoint waits for every configured indexer, so asking for acgrip alone
	// used to block on mikan's 40s timeout. No selection keeps the aggregate
	// search filtered to the activated set, as before.
	outcome := s.searchJackettSelected(indexers, q, 0)
	for id, msg := range outcome.Errors {
		log.Printf("[rss] Jackett search error (%s): %s", id, msg)
		se.Errors[id] = msg
	}
	// If every requested indexer failed, say so with an error response. Writing
	// an empty feed instead would make the subscription look like a quiet success
	// ("no items") while every source was unreachable.
	if outcome.Succeeded == 0 && len(outcome.Errors) > 0 {
		http.Error(w, "jackett search failed: "+strings.Join(errorMessages(outcome.Errors), "; "), http.StatusBadGateway)
		return
	}
	for _, r := range outcome.Results {
		trackerLower := strings.ToLower(r.Tracker)
		// With no explicit selection, restrict to activated indexers.
		if len(selectedLower) == 0 {
			if !jackettActiveSet[trackerLower] {
				continue
			}
		} else if !selectedLower[trackerLower] {
			continue
		}
		var pubDate time.Time
		if r.PublishDate != "" {
			pubDate, _ = time.Parse(time.RFC1123Z, r.PublishDate)
			if pubDate.IsZero() {
				pubDate, _ = time.Parse(time.RFC1123, r.PublishDate)
			}
		}
		se.Results = append(se.Results, indexer.SearchResult{
			Title:       r.Title,
			MagnetURL:   r.MagnetURI,
			PageURL:     r.Link,
			Size:        r.Size,
			Seeders:     r.Seeders,
			Leechers:    r.Peers,
			IndexerID:   r.Tracker,
			IndexerName: r.TrackerName,
			PublishDate: pubDate,
		})
	}

	// Dedup (same as search)
	se.Results = dedupSlice(se.Results)

	// Keep the subscription feed consistent with the search list: when the
	// "filter out results without the search terms" setting is on (default),
	// the aggregated search hides titles that do not contain the query terms.
	// The local RSS feed must apply the same filter, otherwise "+ RSS" from a
	// filtered search subscribes to extra entries the list never showed.
	if s.loadWebSettings().filterSearchTitle() {
		before := len(se.Results)
		se.Results = applyTitleFilter(se.Results, q)
		if dropped := before - len(se.Results); dropped > 0 {
			log.Printf("[rss] title filter dropped %d/%d results for %q", dropped, before, q)
		}
	}

	// Apply keyword filter using same group-aware logic as search
	se.Results = applyKeywordFilter(se.Results, r.URL.Query().Get("keyword"))

	// Build RSS XML
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n"))
	w.Write([]byte(`<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">` + "\n"))
	w.Write([]byte(`<channel>` + "\n"))
	rssLang := s.langFromAgent()
	fmt.Fprintf(w, "<title>%s - %s</title>\n", xmlEscape(q), tr(rssLang, "rss_feed_title"))
	fmt.Fprintf(w, "<description>%s</description>\n", xmlEscape(trf(rssLang, "rss_feed_desc", q)))
	fmt.Fprintf(w, "<link>http://%s/search</link>\n", xmlEscape(r.Host))
	fmt.Fprintf(w, "<language>%s</language>\n", rssLang)

	for _, result := range se.Results {
		guid := result.MagnetURL
		if guid == "" {
			guid = result.PageURL
		}
		if guid == "" {
			continue
		}
		// Convert .torrent URL to magnet (cached in dedup)
		if strings.HasSuffix(strings.ToLower(guid), ".torrent") {
			if hash, ok := globalDedup.GetTorrentHash(guid); ok {
				guid = "magnet:?xt=urn:btih:" + hash + "&dn=" + url.QueryEscape(result.Title)
			} else {
				m := rsssite.NormalizeTaskURL(guid, result.Title)
				if strings.HasPrefix(m, "magnet:?") {
					if h := extractInfoHashFromMagnet(m); h != "" {
						globalDedup.SetTorrentHash(guid, h)
						guid = "magnet:?xt=urn:btih:" + h + "&dn=" + url.QueryEscape(result.Title)
					} else {
						guid = m
					}
				}
			}
		} else if strings.HasPrefix(guid, "magnet:?") {
			// Make sure the magnet carries the release title for display: an empty
			// dn= placeholder (dmhy through Jackett) was previously treated as
			// already named, so the title was never filled in.
			guid = rsssite.EnsureMagnetName(guid, result.Title)
		}
		pubDate := ""
		if !result.PublishDate.IsZero() {
			pubDate = result.PublishDate.Format("Mon, 02 Jan 2006 15:04:05 -0700")
		}
		sizeStr := ""
		if result.Size > 0 {
			sizeStr = fmt.Sprintf("%d", result.Size)
		}
		w.Write([]byte("<item>\n"))
		fmt.Fprintf(w, "<title>%s</title>\n", xmlEscape(result.Title))
		fmt.Fprintf(w, "<guid>%s</guid>\n", xmlEscape(guid))
		if result.PageURL != "" {
			fmt.Fprintf(w, "<link>%s</link>\n", xmlEscape(result.PageURL))
		}
		if pubDate != "" {
			fmt.Fprintf(w, "<pubDate>%s</pubDate>\n", pubDate)
		}
		fmt.Fprintf(w, "<category>%s</category>\n", xmlEscape(result.Category))
		if sizeStr != "" {
			fmt.Fprintf(w, "<enclosure url=\"%s\" length=\"%s\" type=\"application/x-bittorrent\"/>\n",
				xmlEscape(guid), sizeStr)
		}
		fmt.Fprintf(w, "<torznab:attr name=\"seeders\" value=\"%d\"/>\n", result.Seeders)
		fmt.Fprintf(w, "<torznab:attr name=\"peers\" value=\"%d\"/>\n", result.Leechers)
		fmt.Fprintf(w, "<torznab:attr name=\"site\" value=\"%s\"/>\n", xmlEscape(result.IndexerName))
		w.Write([]byte("</item>\n"))
	}
	w.Write([]byte("</channel>\n"))
	w.Write([]byte("</rss>\n"))
}

// xmlEscape escapes text for XML output.
func xmlEscape(s string) string {
	var buf strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '"':
			buf.WriteString("&quot;")
		case '\'':
			buf.WriteString("&apos;")
		default:
			buf.WriteRune(r)
		}
	}
	return buf.String()
}

// handleDismissIssue removes one runtime issue (or all) from the dashboard.
//
// Dismissal is manual because the problem's own success signal may never arrive
// (a channel that was deleted after it started failing, for example). An issue
// that is still occurring is raised again on the next failure.
func (s *Server) handleDismissIssue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.FormValue("all") != "" {
		runtimeIssues.Clear()
	} else if key := strings.TrimSpace(r.FormValue("key")); key != "" {
		runtimeIssues.Dismiss(key)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data := s.pageData("", "")
	data.Page = "home"
	data.HasAgent = s.agent() != nil
	data.HasPassword = currentWebPassword() != ""
	data.Issues = issueViews(data.Lang, s.loadWebSettings().Timezone)

	// Dashboard stats: only compute cheap in-memory counters.
	// Heavy API calls (ListTasks, readRssFeeds from disk) are skipped;
	// the dashboard is informational, not real-time.
	if s.agent() != nil {
		data.DashStats.TotalTasks = s.taskCount() // updated by handleAPITasks
	}

	feeds := s.readRssFeeds()
	for _, entries := range feeds {
		for _, e := range entries {
			data.DashStats.RssSubsTotal++
			if e.Enabled {
				data.DashStats.RssSubsActive++
			}
		}
	}

	// Active indexers are Jackett's activated set.
	s.jackettActiveMu.Lock()
	s.loadJackettEnabled()
	data.DashStats.ActiveIndexers = len(s.jackettActive)
	s.jackettActiveMu.Unlock()

	// Skip dedup walk — would iterate thousands of entries for a single stat.
	data.DashStats.CacheEntries = globalDedup.TotalCount()
	data.DashStats.Uptime = formatDuration(time.Since(s.startTime))
	data.DashStats.RecentItems = notify.GetRecentItems()

	if err := dashboardTemplate.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	data := s.pageData("", "")
	data.Page = "tasks"
	data.HasAgent = s.agent() != nil
	data.TaskCount = s.taskCount()
	if err := dashboardTemplate.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleAddTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.agent() == nil {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"error","message":"not logged in"}`)
		return
	}
	task, err := decodeOfflineTask(r)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "error", "message": err.Error()})
		return
	}
	err = s.agent().AddMagnetTask(task.Tasks, task.Cid, task.SavePath)
	if err != nil {
		log.Printf("[task] web submit failed: %v", err)
		if isP115AuthError(err) {
			runtimeIssues.Raise("auth:115", IssueError, "auth", "", err.Error())
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "error", "message": err.Error()})
		return
	}
	runtimeIssues.Resolve("auth:115")
	log.Printf("[task] web submitted %d tasks, cid=%s", len(task.Tasks), task.Cid)
	// Display names, in order of preference: the title the caller supplied, the
	// magnet's dn=, then the download link's file= parameter. The last one matters
	// because indexers hand back a .torrent URL whose release name lives in the
	// query string — without it the notification showed the raw URL.
	titles := strings.Split(r.FormValue("titles"), "\n")
	singleTitle := strings.TrimSpace(r.FormValue("title"))
	names := make([]string, 0, len(task.Tasks))
	for i, m := range task.Tasks {
		var title string
		if i < len(titles) {
			title = titles[i]
		}
		if strings.TrimSpace(title) == "" {
			title = singleTitle
		}
		names = append(names, rsssite.TaskDisplayName(m, title))
	}
	subKey := "task-" + time.Now().Format("150405")
	notify.RecordItems(subKey, names)
	notify.DispatchEvent(notify.TaskSubmittedEvent(len(task.Tasks), task.Cid, names), true)
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"status":"ok","message":"%s"}`, trf(s.langFromAgent(), "tasks_submitted_fmt", len(task.Tasks)))
}

func (s *Server) handleRSSFeed(w http.ResponseWriter, r *http.Request) {
	if s.agent() == nil {
		s.renderMsg(w, "", "err_not_logged_in")
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderResult(w, "", err.Error())
		return
	}
	rssURL := strings.TrimSpace(r.FormValue("rss_url"))
	keyword := strings.TrimSpace(r.FormValue("keyword"))
	cid := strings.TrimSpace(r.FormValue("cid"))
	savepath := strings.TrimSpace(r.FormValue("savepath"))
	if rssURL == "" {
		s.renderMsg(w, "", "err_rss_empty")
		return
	}
	// The keyword is merged into the URL by runSubscription, which is also where
	// the dedup accounting and notification live so this path cannot diverge from
	// the scheduler. subKey intentionally stays the bare URL to keep existing
	// dedup cache keys stable.
	subKey := rssURL
	go func() {
		newItems, err := s.runSubscription(subKey, rssURL, cid, savepath, keyword)
		if err != nil {
			log.Printf("[feed] 快速执行失败 %s: %v", subKey, err)
			return
		}
		log.Printf("[feed] 快速执行完成 %s，新增 %d 条", subKey, newItems)
	}()
	log.Printf("[feed] web triggered: %s keyword=%q cid=%s savepath=%q", rssURL, keyword, cid, savepath)
	s.renderMsgf(w, "quick_started_fmt", rssURL)
}

func (s *Server) handleClearTask(w http.ResponseWriter, r *http.Request) {
	if s.agent() == nil {
		s.renderMsg(w, "", "err_not_logged_in")
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderResult(w, "", err.Error())
		return
	}
	typeNum, err := strconv.Atoi(strings.TrimSpace(r.FormValue("type")))
	if err != nil || typeNum < 1 || typeNum > 6 {
		s.renderMsg(w, "", "err_clear_type")
		return
	}
	if err := s.agent().OfflineClear(typeNum - 1); err != nil {
		log.Printf("[task] clear type=%d failed: %v", typeNum, err)
		s.renderResult(w, "", err.Error())
		return
	}
	log.Printf("[task] clear type=%d executed", typeNum)
	s.renderMsgf(w, "clear_executed_fmt", typeNum)
}

// ---------- filesystem browser ----------

type fsEntry struct {
	ID      string
	Name    string
	IsDir   bool
	Size    string
	IconKey string // icon name in navIconSVG, chosen by fsIconKey
}

type fsBreadcrumb struct {
	ID   string
	Name string
}

func (s *Server) handleFileSystem(w http.ResponseWriter, r *http.Request) {
	if s.agent() == nil {
		http.Redirect(w, r, "/settings?err=not_logged_in", http.StatusSeeOther)
		return
	}
	dirID := strings.TrimSpace(r.URL.Query().Get("dir"))
	if dirID == "" {
		dirID = "0"
	}

	// Try cache first
	var entries []p115pkg.DirEntry
	var err error
	cacheKey := "fs:" + dirID
	s.fsCacheMu.Lock()
	if cached, ok := s.fsCache[cacheKey]; ok && time.Now().Before(cached.expires) {
		entries = cached.entries
		s.fsCacheMu.Unlock()
	} else {
		s.fsCacheMu.Unlock()
		entries, err = s.agent().ListDir(dirID)
		if err == nil {
			s.fsCacheMu.Lock()
			s.fsCache[cacheKey] = fsCacheEntry{entries: entries, expires: time.Now().Add(30 * time.Second)}
			s.fsCacheMu.Unlock()
		} else {
			lang := s.langFromAgent()
			data := s.pageDataWithCache("fs", tr(lang, "err_read_dir")+err.Error(), "")
			dashboardTemplate.Execute(w, data)
			return
		}
	}

	// Build breadcrumb (with entry cache)
	lang := s.langFromAgent()
	var crumbs []fsBreadcrumb
	currentID := dirID
	for i := 0; i < 20; i++ {
		if currentID == "0" || currentID == "" {
			crumbs = append([]fsBreadcrumb{{ID: "0", Name: tr(lang, "root_dir")}}, crumbs...)
			break
		}
		e, err := s.getEntryCached(currentID)
		if err != nil {
			crumbs = append([]fsBreadcrumb{{ID: currentID, Name: currentID}}, crumbs...)
			break
		}
		crumbs = append([]fsBreadcrumb{{ID: e.ID, Name: e.Name}}, crumbs...)
		currentID = e.ParentID
	}

	fsEntries := make([]fsEntry, 0, len(entries))
	for _, e := range entries {
		fsEntries = append(fsEntries, fsEntry{
			ID:      e.ID,
			Name:    e.Name,
			IsDir:   e.IsDir,
			Size:    formatSize(e.Size),
			IconKey: fsIconKey(e.Name, e.IsDir),
		})
	}

	parentID := "0"
	if len(crumbs) >= 2 {
		parentID = crumbs[len(crumbs)-2].ID
	}

	data := s.pageDataWithCache("fs", "", "")
	data.Page = "fs"
	data.FSEntries = fsEntries
	data.FSCrumbs = crumbs
	data.FSCurrentID = dirID
	data.FSParentID = parentID

	dashboardTemplate.Execute(w, data)
}

// getEntryCached returns a cached DirEntry or fetches+stores it.
func (s *Server) getEntryCached(entryID string) (p115pkg.DirEntry, error) {
	s.entryCacheMu.Lock()
	if e, ok := s.entryCache[entryID]; ok {
		s.entryCacheMu.Unlock()
		return e, nil
	}
	s.entryCacheMu.Unlock()

	e, err := s.agent().GetEntry(entryID)
	if err != nil {
		return p115pkg.DirEntry{}, err
	}
	s.entryCacheMu.Lock()
	if len(s.entryCache) > 200 {
		s.entryCache = make(map[string]p115pkg.DirEntry) // simple eviction
	}
	s.entryCache[entryID] = e
	s.entryCacheMu.Unlock()
	return e, nil
}

// ---------- FS API handlers ----------

func (s *Server) writeFSResult(w http.ResponseWriter, status, msg string) {
	w.Header().Set("Content-Type", "application/json")
	resp := map[string]string{"status": status}
	if msg != "" {
		resp["message"] = msg
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleFSMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parentID := strings.TrimSpace(r.FormValue("parent_id"))
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		s.writeFSResult(w, "error", "Folder name is required")
		return
	}
	_, err := s.agent().Mkdir(parentID, name)
	if err != nil {
		s.writeFSResult(w, "error", err.Error())
		return
	}
	log.Printf("[fs] mkdir %q in parent=%s", name, parentID)
	s.invalidateFSCache(parentID)
	s.writeFSResult(w, "ok", "")
}

func (s *Server) handleFSRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entryID := strings.TrimSpace(r.FormValue("id"))
	newName := strings.TrimSpace(r.FormValue("name"))
	if entryID == "" || newName == "" {
		s.writeFSResult(w, "error", "ID and name are required")
		return
	}
	if err := s.agent().RenameEntry(entryID, newName); err != nil {
		s.writeFSResult(w, "error", err.Error())
		return
	}
	log.Printf("[fs] rename id=%s -> %q", entryID, newName)
	s.invalidateFSCache("")
	s.writeFSResult(w, "ok", "")
}

func (s *Server) handleFSDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entryID := strings.TrimSpace(r.FormValue("id"))
	if entryID == "" {
		s.writeFSResult(w, "error", "ID is required")
		return
	}
	if err := s.agent().DeleteEntry(entryID); err != nil {
		s.writeFSResult(w, "error", err.Error())
		return
	}
	log.Printf("[fs] delete id=%s", entryID)
	s.invalidateFSCache("")
	s.writeFSResult(w, "ok", "")
}

func (s *Server) handleFSMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entryID := strings.TrimSpace(r.FormValue("id"))
	targetDirID := strings.TrimSpace(r.FormValue("target_dir"))
	if entryID == "" || targetDirID == "" {
		s.writeFSResult(w, "error", "ID and target_dir are required")
		return
	}
	if err := s.agent().MoveEntry(targetDirID, entryID); err != nil {
		s.writeFSResult(w, "error", err.Error())
		return
	}
	log.Printf("[fs] move id=%s -> dir=%s", entryID, targetDirID)
	s.invalidateFSCache("")
	s.writeFSResult(w, "ok", "")
}

func (s *Server) handleFSCopy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entryID := strings.TrimSpace(r.FormValue("id"))
	targetDirID := strings.TrimSpace(r.FormValue("target_dir"))
	if entryID == "" || targetDirID == "" {
		s.writeFSResult(w, "error", "ID and target_dir are required")
		return
	}
	if err := s.agent().Copy(targetDirID, entryID); err != nil {
		s.writeFSResult(w, "error", err.Error())
		return
	}
	log.Printf("[fs] copy id=%s -> dir=%s", entryID, targetDirID)
	s.invalidateFSCache("")
	s.writeFSResult(w, "ok", "")
}

// ---------- settings ----------

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	ws := s.loadWebSettings()

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// A partial POST (used by the Jackett discovery flow) must only touch the
		// fields it actually submits. r.Form records presence, so absent fields
		// are skipped while an explicitly empty value still clears the setting.
		has := func(name string) bool {
			_, ok := r.Form[name]
			return ok
		}
		// Reject too-short new passwords before any setting is mutated, so a
		// validation failure cannot leave a half-applied configuration.
		if has("web_password") && r.FormValue("web_password_clear") != "1" {
			if pw := sanitizePassword(r.FormValue("web_password")); pw != "" && len([]rune(pw)) < 10 {
				http.Error(w, "new password must be at least 10 characters", http.StatusBadRequest)
				return
			}
		}
		var changes []string

		// Proxy
		if has("proxy_http") {
			if v := strings.TrimSpace(r.FormValue("proxy_http")); v != s.proxyHTTP() {
				if v != "" {
					if err := netguard.ValidateHTTPURL(v); err != nil {
						http.Error(w, "invalid proxy URL: "+err.Error(), http.StatusBadRequest)
						return
					}
				}
				s.setProxyHTTP(v)
				changes = append(changes, fmt.Sprintf("proxy=%s", v))
			}
		}
		// Chunk delay
		if v, err := strconv.Atoi(r.FormValue("chunk_delay")); err == nil && v > 0 && v != ws.ChunkDelay {
			ws.ChunkDelay = v
			changes = append(changes, fmt.Sprintf("chunk_delay=%d", v))
		}
		// Chunk size
		if v, err := strconv.Atoi(r.FormValue("chunk_size")); err == nil && v > 0 && v != ws.ChunkSize {
			ws.ChunkSize = v
			changes = append(changes, fmt.Sprintf("chunk_size=%d", v))
		}
		// Cooldown min
		if v, err := strconv.Atoi(r.FormValue("cooldown_min")); err == nil && v > 0 && v != ws.CooldownMin {
			ws.CooldownMin = v
			changes = append(changes, fmt.Sprintf("cooldown_min=%d", v))
		}
		// Cooldown max
		if v, err := strconv.Atoi(r.FormValue("cooldown_max")); err == nil && v > 0 && v != ws.CooldownMax {
			ws.CooldownMax = v
			changes = append(changes, fmt.Sprintf("cooldown_max=%d", v))
		}
		// Subscription interval
		if v, err := strconv.Atoi(r.FormValue("subs_interval")); err == nil && v >= 0 && v != ws.SubsInterval {
			ws.SubsInterval = v
			changes = append(changes, fmt.Sprintf("subs_interval=%d", v))
		}
		// Web password.
		//
		// Guarded by has(): FormValue returns "" both for an empty field and for
		// a field that was never submitted, so without the guard any partial POST
		// silently cleared the password. That is what happened when the settings
		// page submitted a form that no longer carried the field — the panel came
		// back with authentication disabled.
		if has("web_password") {
			pw := sanitizePassword(r.FormValue("web_password"))
			clearRequested := r.FormValue("web_password_clear") == "1"
			switch {
			case clearRequested:
				// Disabling authentication is a separate, explicit choice: the
				// password field is never pre-filled, so an empty field alone
				// means "keep the current password".
				if ws.WebPassword != "" || currentWebPassword() != "" {
					setWebPasswordValue("")
					ws.WebPassword = ""
					revokeAllSessions()
					changes = append(changes, "web_password=cleared")
				}
			case pw != "" && !verifyPassword(ws.WebPassword, pw) && !verifyPassword(currentWebPassword(), pw):
				hash, err := hashPassword(pw)
				if err != nil {
					log.Printf("[settings] failed to hash password: %v", err)
				} else {
					setWebPasswordValue(hash)
					ws.WebPassword = hash
					// Existing sessions were authorised by the old password.
					revokeAllSessions()
					changes = append(changes, "web_password=***")
				}
			}
		}
		// WeChat Work webhook.
		//
		// The input box is gone from the settings page (destinations live in the
		// webhook list now), so this only accepts a value from a client that
		// still posts the old form. An empty value is ignored rather than
		// treated as a removal, which would otherwise wipe a configured
		// destination on the next unrelated settings save.
		if v := strings.TrimSpace(r.FormValue("wework_webhook")); v != "" && v != s.WeworkWH {
			s.WeworkWH = v
			notify.SetWebhook(v)
			_ = config.SaveNotifyWebhook(v)
			s.ReloadNotifyChannels()
			changes = append(changes, "wework_webhook="+maskWebhook(v))
		}
		// Checkboxes only appear in the POST body when checked, so presence has
		// to be decided by the form marker the settings page always submits.
		// Without it a partial POST would read "" and turn the option off.
		if has("settings_submitted") {
			if v := r.FormValue("notify_log") == "1"; v != ws.NotifyLog {
				ws.NotifyLog = v
				notify.SetLogEnabled(v)
				changes = append(changes, fmt.Sprintf("notify_log=%v", v))
			}
		}
		// Timezone
		if has("timezone") {
			if v := strings.TrimSpace(r.FormValue("timezone")); v != ws.Timezone {
				ws.Timezone = v
				SetTimezone(v)
				notify.SetTimezone(v)
				changes = append(changes, fmt.Sprintf("timezone=%s", v))
			}
		}
		// Jackett
		if has("jackett_mode") {
			if v := normalizeJackettMode(r.FormValue("jackett_mode")); v != normalizeJackettMode(ws.JackettMode) {
				ws.JackettMode = v
				changes = append(changes, fmt.Sprintf("jackett_mode=%s", v))
			}
		}
		if has("jackett_url") {
			if v := strings.TrimSpace(r.FormValue("jackett_url")); v != ws.JackettURL {
				if v != "" {
					if err := netguard.ValidateHTTPURL(v); err != nil {
						http.Error(w, "invalid Jackett URL: "+err.Error(), http.StatusBadRequest)
						return
					}
				}
				ws.JackettURL = v
				s.setJackettFields(v, s.jackettAPIKey(), s.jackettAdminPassword())
				changes = append(changes, fmt.Sprintf("jackett_url=%s", maskWebhook(v)))
			}
		}
		if has("jackett_apikey") {
			if v := strings.TrimSpace(r.FormValue("jackett_apikey")); v != ws.JackettAPIKey {
				ws.JackettAPIKey = v
				s.setJackettFields(s.jackettURL(), v, s.jackettAdminPassword())
				changes = append(changes, "jackett_apikey=***")
			}
		}
		if has("jackett_admin_password") {
			if v := strings.TrimSpace(r.FormValue("jackett_admin_password")); v != ws.JackettAdminPassword {
				ws.JackettAdminPassword = v
				s.setJackettFields(s.jackettURL(), s.jackettAPIKey(), v)
				changes = append(changes, "jackett_admin_password=***")
			}
		}
		// Aggregated search title filter. A checkbox only appears in the form
		// data when checked, so presence means enabled and absence means
		// disabled — but only when the form actually carried the field.
		if has("filter_search_title") {
			v := r.FormValue("filter_search_title") == "1"
			if ws.FilterSearchTitle == nil || *ws.FilterSearchTitle != v {
				ws.FilterSearchTitle = boolPtr(v)
				changes = append(changes, fmt.Sprintf("filter_search_title=%v", v))
			}
		} else if has("search_settings_submitted") {
			// The search fieldset was submitted without the checkbox: it was
			// unchecked, which is an explicit "off".
			if ws.FilterSearchTitle == nil || *ws.FilterSearchTitle {
				ws.FilterSearchTitle = boolPtr(false)
				changes = append(changes, "filter_search_title=false")
			}
		}
		// TMDB
		if has("tmdb_apikey") {
			if v := strings.TrimSpace(r.FormValue("tmdb_apikey")); v != ws.TMDBAPIKey {
				ws.TMDBAPIKey = v
				media.InitTMDB(v)
				media.SetTMDBProxy(s.proxyHTTP())
				changes = append(changes, "tmdb_apikey=***")
			}
		}
		// Page size
		if v, err := strconv.Atoi(r.FormValue("page_size")); err == nil && v >= 10 && v <= 500 && v != ws.PageSize {
			ws.PageSize = v
			changes = append(changes, fmt.Sprintf("page_size=%d", v))
		}
		// Auto update
		if has("settings_submitted") {
			if v := r.FormValue("auto_update") == "1"; v != ws.AutoUpdate {
				ws.AutoUpdate = v
				changes = append(changes, fmt.Sprintf("auto_update=%v", v))
			}
		}
		// Managed Jackett auto update check
		if has("settings_submitted") {
			if v := r.FormValue("jackett_auto_check") == "1"; v != ws.JackettAutoCheck {
				ws.JackettAutoCheck = v
				changes = append(changes, fmt.Sprintf("jackett_auto_check=%v", v))
			}
		}

		if len(changes) > 0 {
			log.Printf("[settings] updated: %s", strings.Join(changes, ", "))
		}
		s.saveWebSettings(ws)
		s.saveProxyConfig()
		s.syncJackettAutoCheck()

		// Apply notification log setting
		notify.SetLogEnabled(ws.NotifyLog)

		// Also save to agent if logged in
		if s.agent() != nil {
			st := p115pkg.AppSettings{
				Lang:          ws.Lang,
				ChunkDelay:    ws.ChunkDelay,
				ChunkSize:     ws.ChunkSize,
				CooldownMinMs: ws.CooldownMin,
				CooldownMaxMs: ws.CooldownMax,
			}
			_ = s.agent().UpdateSettings(st)
		}

		lang := ws.Lang
		if lang == "" {
			lang = "zh"
		}
		data := s.pageData(tr(lang, "settings_saved"), "")
		data.Page = "settings"
		data.ProxyHTTP = s.proxyHTTP()
		data.WeworkWebhook = s.WeworkWH
		data.NotifyLog = ws.NotifyLog
		data.Timezone = ws.Timezone
		data.TimezoneOptions = timezones
		data.JackettURL = ws.JackettURL
		data.JackettAPIKey = ws.JackettAPIKey
		data.JackettAdminPassword = ws.JackettAdminPassword
		data.JackettMode = normalizeJackettMode(ws.JackettMode)
		data.FilterSearchTitle = ws.filterSearchTitle()
		data.TMDBAPIKey = ws.TMDBAPIKey
		data.JackettInstalled = s.jackettInstalled()
		if s.agent() != nil {
			data.Settings = s.agent().GetSettings()
		}
		data.Settings.Lang = ws.Lang
		data.Settings.SubsInterval = ws.SubsInterval
		data.Settings.ChunkSize = ws.ChunkSize
		data.Settings.ChunkDelay = ws.ChunkDelay
		data.PageSize = ws.PageSize
		if data.PageSize <= 0 {
			data.PageSize = 50
		}
		data.AutoUpdate = ws.AutoUpdate
		data.JackettAutoCheck = ws.JackettAutoCheck
		http.SetCookie(w, &http.Cookie{Name: "r2c_lang", Value: lang, Path: "/", MaxAge: 86400 * 365})
		dashboardTemplate.Execute(w, data)
		return
	}

	// GET: load saved settings
	lang := ws.Lang
	if lang == "" {
		lang = "zh"
	}
	errMsg := ""
	if r.URL.Query().Get("err") == "not_logged_in" {
		errMsg = tr(lang, "err_not_logged_in")
	}
	data := s.pageData("", errMsg)
	data.Page = "settings"
	data.ProxyHTTP = s.proxyHTTP()
	data.WeworkWebhook = s.WeworkWH
	data.NotifyLog = ws.NotifyLog
	data.Timezone = ws.Timezone
	data.TimezoneOptions = timezones
	data.JackettURL = ws.JackettURL
	data.JackettAPIKey = ws.JackettAPIKey
	data.JackettAdminPassword = ws.JackettAdminPassword
	data.JackettMode = normalizeJackettMode(ws.JackettMode)
	data.FilterSearchTitle = ws.filterSearchTitle()
	data.TMDBAPIKey = ws.TMDBAPIKey
	data.JackettInstalled = s.jackettInstalled()
	if s.agent() != nil {
		data.Settings = s.agent().GetSettings()
	}
	// Override with persisted web settings (only non-zero = user has set them)
	if ws.Lang != "" {
		data.Settings.Lang = ws.Lang
	}
	if ws.ChunkSize > 0 {
		data.Settings.ChunkSize = ws.ChunkSize
	}
	if ws.ChunkDelay > 0 {
		data.Settings.ChunkDelay = ws.ChunkDelay
	}
	if ws.CooldownMin > 0 {
		data.Settings.CooldownMinMs = ws.CooldownMin
	}
	if ws.CooldownMax > 0 {
		data.Settings.CooldownMaxMs = ws.CooldownMax
	}
	data.Settings.SubsInterval = ws.SubsInterval
	if ws.SubsInterval > 0 {
		data.Settings.SubsInterval = ws.SubsInterval
	}
	data.PageSize = ws.PageSize
	if data.PageSize <= 0 {
		data.PageSize = 50
	}
	data.AutoUpdate = ws.AutoUpdate
	data.JackettAutoCheck = ws.JackettAutoCheck

	if lang == "" {
		lang = "zh"
	}
	http.SetCookie(w, &http.Cookie{Name: "r2c_lang", Value: lang, Path: "/", MaxAge: 86400 * 365})
	dashboardTemplate.Execute(w, data)
}

// ---------- dedup ----------

func (s *Server) handleDedup(w http.ResponseWriter, r *http.Request) {
	data := s.pageData("", "")
	data.Page = "dedup"

	var entries []dedupEntry
	for _, subKey := range globalDedup.SubKeys() {
		cnt := globalDedup.SubCount(subKey)
		if cnt > 0 {
			entries = append(entries, dedupEntry{SubKey: subKey, Count: cnt})
		}
	}
	data.DedupEntries = entries
	dashboardTemplate.Execute(w, data)
}

func (s *Server) handleDedupClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	subKey := r.FormValue("sub")
	if subKey == "" {
		s.renderMsg(w, "", "err_missing_sub_name")
		return
	}
	globalDedup.ClearSub(subKey)
	log.Printf("[dedup] cleared dedup for %s", subKey)
	http.Redirect(w, r, "/subs", http.StatusSeeOther)
}

func (s *Server) handleDedupHashes(w http.ResponseWriter, r *http.Request) {
	subKey := r.URL.Query().Get("sub")
	hashes := globalDedup.Hashes(subKey)
	// Build response with hash + name + torrent URL
	type hashEntry struct {
		Hash string `json:"hash"`
		Name string `json:"name,omitempty"`
		URL  string `json:"url,omitempty"`
	}
	out := make([]hashEntry, 0, len(hashes))
	for _, h := range hashes {
		// Prefer the name this subscription's own feed gave the release so the
		// cache list matches the search list wording for this subscription.
		name := globalDedup.GetSubHashName(subKey, h)
		if name == "" {
			name = globalDedup.GetHashName(h)
		}
		if name == "" {
			// Fallback for entries recorded before names were stored: a .torrent
			// link carries the name in file= / title= / name=, a magnet in dn=.
			if u := globalDedup.TorrentURLByHash(h); u != "" {
				name = rsssite.ExtractNameFromURL(u)
				if name == "" {
					name = rsssite.ExtractNameFromMagnet(u)
				}
			}
		}
		out = append(out, hashEntry{Hash: h, Name: name, URL: globalDedup.TorrentURLByHash(h)})
	}
	w.Header().Set("Content-Type", "application/json")
	data, _ := json.Marshal(out)
	w.Write(data)
}

func (s *Server) handleDedupRemoveHash(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	subKey := r.FormValue("sub")
	hash := r.FormValue("hash")
	if subKey == "" || hash == "" {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"error","message":"missing sub or hash"}`))
		return
	}
	if globalDedup.RemoveHash(subKey, hash) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	} else {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"error","message":"not found"}`))
	}
}

// ---------- torrent cache (merged into dedup) ----------

func (s *Server) handleTorrent(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/dedup", http.StatusMovedPermanently)
}

func (s *Server) handleTorrentClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	url := r.FormValue("url")
	if url != "" {
		globalDedup.RemoveTorrentURL(url)
		log.Printf("[torrent-cache] removed entry for %s", url)
	} else {
		for _, entry := range globalDedup.AllTorrentURLs() {
			globalDedup.RemoveTorrentURL(entry[0])
		}
		log.Printf("[torrent-cache] cleared all entries")
	}
	http.Redirect(w, r, "/dedup", http.StatusSeeOther)
}

func (s *Server) handleLogPage(w http.ResponseWriter, r *http.Request) {
	data := s.pageData("", "")
	data.Page = "log"
	// The log panel shows newest first, matching /api/logs, so the client can
	// prepend incremental blocks without reordering anything.
	data.Logs = logBuf.Lines()
	dashboardTemplate.Execute(w, data)
}

func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	data := s.pageData("", "")
	data.Page = "about"
	data.AboutVersion = Version
	dashboardTemplate.Execute(w, data)
}

func (s *Server) handleAPITasks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	type apiTask struct {
		InfoHash string  `json:"info_hash"`
		Name     string  `json:"name"`
		Size     string  `json:"size"`
		Status   string  `json:"status"`
		Percent  float64 `json:"percent"`
		URL      string  `json:"url"`
		RowClass string  `json:"row_class"`
	}
	resp := struct {
		Count int       `json:"count"`
		Tasks []apiTask `json:"tasks"`
	}{}
	if s.agent() != nil {
		tasks, err := s.agent().ListTasks()
		if err == nil {
			resp.Count = len(tasks)
			s.setTaskCount(len(tasks)) // keep dashboard in sync
			for _, t := range tasks {
				row := apiTask{
					InfoHash: t.InfoHash,
					Name:     displayName(t),
					Size:     formatSize(t.Size),
					Percent:  t.Percent,
					URL:      t.URL,
				}
				switch {
				case t.Status == 2:
					row.Status = "done"
					row.RowClass = "row-done"
				case t.Status == -1:
					row.Status = "failed"
					row.RowClass = "row-failed"
				case t.Status == 1:
					row.Status = "downloading"
					row.RowClass = "row-running"
				default:
					row.Status = "waiting"
				}
				resp.Tasks = append(resp.Tasks, row)
			}
		}
	}
	json.NewEncoder(w).Encode(resp)
}

// writeTMDBKeyNeeded tells the discover page that no TMDB API key is saved, so
// it can show the setup guide instead of an empty result list.
func writeTMDBKeyNeeded(w http.ResponseWriter) {
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error":    "TMDB API key not configured",
		"need_key": true,
	})
}

// writeTMDBError encodes a TMDB upstream error, flagging a rejected key so the
// page guides the user to fix it rather than showing a generic failure.
func writeTMDBError(w http.ResponseWriter, err error) {
	resp := map[string]interface{}{"error": err.Error()}
	if media.IsTMDBKeyError(err) {
		resp["need_key"] = true
	}
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleTMDBSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "missing query"})
		return
	}
	tmdbClient := media.GetTMDB()
	if tmdbClient == nil {
		writeTMDBKeyNeeded(w)
		return
	}
	lang := s.requestUILang(r)
	movies, tvShows, err := tmdbClient.SearchAllLang(q, lang)
	if err != nil {
		writeTMDBError(w, err)
		return
	}
	// Build response with poster URLs
	type result struct {
		TMDBID    int    `json:"id"`
		Title     string `json:"title"`
		Year      string `json:"year"`
		MediaType string `json:"media_type"`
		Poster    string `json:"poster"`
		Overview  string `json:"overview"`
	}
	moviesOut := make([]result, 0, len(movies))
	for _, m := range movies {
		moviesOut = append(moviesOut, result{
			TMDBID: m.TMDBID, Title: m.DisplayName(), Year: m.YearStr(),
			MediaType: "movie", Poster: m.PosterURL(), Overview: m.Overview,
		})
	}
	tvOut := make([]result, 0, len(tvShows))
	for _, t := range tvShows {
		tvOut = append(tvOut, result{
			TMDBID: t.TMDBID, Title: t.DisplayName(), Year: t.YearStr(),
			MediaType: "tv", Poster: t.PosterURL(), Overview: t.Overview,
		})
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"movies": moviesOut,
		"tv":     tvOut,
	})
}

func (s *Server) handleTMDBTrending(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	tmdbClient := media.GetTMDB()
	if tmdbClient == nil {
		writeTMDBKeyNeeded(w)
		return
	}
	uiLang := s.requestUILang(r)
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	// genre is optional: 0 (or absent) keeps the plain trending lists.
	genreID := 0
	if g, err := strconv.Atoi(r.URL.Query().Get("genre")); err == nil && g > 0 {
		genreID = g
	}
	// year is optional too; it narrows to one release / first-air year.
	year := 0
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y > 1800 && y < 2200 {
		year = y
	}
	// lang is the original language; an unknown code is dropped rather than
	// rejected so a stale bookmark still shows something.
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))
	if lang != "" && !media.LanguageValid(lang) {
		lang = ""
	}
	sort := media.ParseTrendingSort(r.URL.Query().Get("sort"))

	type result struct {
		TMDBID    int    `json:"id"`
		Title     string `json:"title"`
		Year      string `json:"year"`
		MediaType string `json:"media_type"`
		Poster    string `json:"poster"`
		Overview  string `json:"overview"`
	}
	convert := func(in []media.TMDBResult, mediaType string) []result {
		out := make([]result, 0, len(in))
		for _, m := range in {
			out = append(out, result{
				TMDBID: m.TMDBID, Title: m.DisplayName(), Year: m.YearStr(),
				MediaType: mediaType, Poster: m.PosterURL(), Overview: m.Overview,
			})
		}
		return out
	}

	filtered := genreID > 0 || sort == media.SortDate || year > 0 || lang != ""
	var movies, tvShows []media.TMDBResult
	var err error
	if filtered {
		// The genre lists are per media type, so a genre that is valid for films
		// may not exist for series. Each side is asked for only what it supports
		// rather than failing the whole request: selecting "Horror" should still
		// show the film list, with the TV side simply empty.
		// The film and TV discover calls are independent; run them in parallel
		// so a filtered view waits for one upstream round trip, not two.
		needMovie := genreID == 0 || genreValidForMedia("movie", genreID)
		needTV := genreID == 0 || genreValidForMedia("tv", genreID)
		var wg sync.WaitGroup
		var movieErr, tvErr error
		tmdbClient := media.GetTMDB()
		if needMovie {
			wg.Add(1)
			go func() {
				defer wg.Done()
				movies, movieErr = tmdbClient.Discover(media.DiscoverQuery{
					MediaType: "movie", GenreID: genreID, Sort: sort, Year: year, Language: lang,
					MetadataLanguage: uiLang, Page: page,
				})
			}()
		}
		if needTV {
			wg.Add(1)
			go func() {
				defer wg.Done()
				tvShows, tvErr = tmdbClient.Discover(media.DiscoverQuery{
					MediaType: "tv", GenreID: genreID, Sort: sort, Year: year, Language: lang,
					MetadataLanguage: uiLang, Page: page,
				})
			}()
		}
		wg.Wait()
		if movieErr != nil {
			writeTMDBError(w, movieErr)
			return
		}
		if tvErr != nil {
			writeTMDBError(w, tvErr)
			return
		}
	} else {
		if movies, tvShows, err = tmdbClient.TrendingPageLang(page, uiLang); err != nil {
			writeTMDBError(w, err)
			return
		}
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"movies": convert(movies, "movie"),
		"tv":     convert(tvShows, "tv"),
		"genre":  genreID,
		"sort":   string(sort),
		"year":   year,
		"lang":   lang,
	})
}

// genreValidForMedia reports whether a genre id belongs to that media type.
func genreValidForMedia(mediaType string, id int) bool {
	for _, g := range media.TrendingGenres(mediaType) {
		if g.ID == id {
			return true
		}
	}
	return false
}

// handleTMDBGenres lists the genres available for one media type.
//
// The lists differ between films and series, so the caller says which it wants;
// an absent type returns both, keyed by media type, which lets a client preload
// without two round trips.
func (s *Server) handleTMDBGenres(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	lang := s.requestUILang(r)
	convert := func(list []media.TrendingGenre) []map[string]interface{} {
		out := make([]map[string]interface{}, 0, len(list))
		for _, g := range list {
			out = append(out, map[string]interface{}{"id": g.ID, "name": g.Name})
		}
		return out
	}

	switch r.URL.Query().Get("type") {
	case "movie":
		json.NewEncoder(w).Encode(map[string]interface{}{"genres": convert(media.TrendingGenresLang(lang, "movie"))})
	case "tv":
		json.NewEncoder(w).Encode(map[string]interface{}{"genres": convert(media.TrendingGenresLang(lang, "tv"))})
	default:
		json.NewEncoder(w).Encode(map[string]interface{}{
			"movie": convert(media.TrendingGenresLang(lang, "movie")),
			"tv":    convert(media.TrendingGenresLang(lang, "tv")),
		})
	}
}

// handleTMDBLanguages lists the original-language filters.
func (s *Server) handleTMDBLanguages(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	languages := media.TrendingLanguagesLang(s.requestUILang(r))
	out := make([]map[string]interface{}, 0, len(languages))
	for _, l := range languages {
		out = append(out, map[string]interface{}{"code": l.Code, "name": l.Name})
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"languages": out})
}

func (s *Server) handleTMDBDetail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	tmdbClient := media.GetTMDB()
	if tmdbClient == nil {
		writeTMDBKeyNeeded(w)
		return
	}
	mediaType := r.URL.Query().Get("type")
	idStr := r.URL.Query().Get("id")
	if mediaType == "" || idStr == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "missing type or id"})
		return
	}
	tmdbID, err := strconv.Atoi(idStr)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "invalid id"})
		return
	}
	detail, err := tmdbClient.GetDetailLang(tmdbID, mediaType, s.requestUILang(r))
	if err != nil {
		writeTMDBError(w, err)
		return
	}
	// Build response
	type seasonInfo struct {
		SeasonNumber int `json:"season_number"`
		EpisodeCount int `json:"episode_count"`
	}
	seasons := make([]seasonInfo, 0)
	for _, s := range detail.Seasons {
		if s.SeasonNumber > 0 {
			seasons = append(seasons, seasonInfo{SeasonNumber: s.SeasonNumber, EpisodeCount: s.EpisodeCount})
		}
	}
	genres := make([]string, 0)
	for _, g := range detail.Genres {
		genres = append(genres, g.Name)
	}
	title := detail.Title
	if title == "" {
		title = detail.Name
	}
	origTitle := detail.OriginalTitle
	if origTitle == "" {
		origTitle = detail.OriginalName
	}
	year := detail.YearStr()
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":             detail.TMDBID,
		"title":          title,
		"original_title": origTitle,
		"year":           year,
		"media_type":     mediaType,
		"poster":         detail.PosterURL(),
		"backdrop":       detail.BackdropURL(),
		"overview":       detail.Overview,
		"tagline":        detail.Tagline,
		"genres":         genres,
		"vote_average":   detail.VoteAvg,
		"vote_count":     detail.VoteCount,
		"runtime":        detail.Runtime,
		"status":         detail.Status,
		"seasons":        seasons,
		"num_seasons":    detail.NumSeasons,
		"num_episodes":   detail.NumEps,
	})
}

// buildAllTagsList returns tag strings as []string for JSON encoding
// Compiled once: these patterns used to be compiled inside the facet builders,
// and the two numeric tag checks inside the per-tag loop. On a 500-result search
// that was tens of thousands of regexp compilations and ~18 MB of garbage.
var (
	searchTagRe     = regexp.MustCompile(`[\[【]([^\]】]{1,40})[\]】]`)
	searchGroupRe   = regexp.MustCompile(`^[[【]([^\]】]{1,40})[\]】]`)
	searchEpRangeRe = regexp.MustCompile(`^\d+\(\d+\)$`)
	searchYearTagRe = regexp.MustCompile(`^\d{1,4}$`)
)

// normalizeFacetTag applies the spelling normalisations shared by the tag and
// group lists.
func normalizeFacetTag(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "DBD制作组", "DBD-Raws")
	s = strings.ReplaceAll(s, "桜都字幕組", "桜都字幕组")
	return s
}

// collectSearchFacets derives both chip-bar facet lists in a single pass over
// the results. Tags and groups come from the same bracketed title text, so two
// passes re-scanned and re-normalised every title for nothing.
func collectSearchFacets(results []indexer.SearchResult) (tags, groups []string) {
	seenTag := make(map[string]bool)
	seenGroup := make(map[string]bool)
	for i := range results {
		title := results[i].Title
		search := 0
		for search < len(title) {
			rel := strings.IndexAny(title[search:], "[【")
			if rel < 0 {
				break
			}
			raw, next, ok := bracketContentAt(title, search+rel)
			if !ok {
				search = next
				continue
			}
			search = next
			tag := normalizeFacetTag(raw)
			if tag == "" || len(tag) > 40 {
				continue
			}
			if searchEpRangeRe.MatchString(tag) || searchYearTagRe.MatchString(tag) {
				continue
			}
			lk := strings.ToLower(tag)
			if !seenTag[lk] {
				seenTag[lk] = true
				tags = append(tags, tag)
			}
		}
		if raw, ok := firstBracketContent(title); ok {
			g := normalizeFacetTag(raw)
			lk := strings.ToLower(g)
			if !seenGroup[lk] && isValidGroup(g) {
				seenGroup[lk] = true
				groups = append(groups, g)
			}
		}
	}
	if tags == nil {
		tags = []string{}
	}
	if groups == nil {
		groups = []string{}
	}
	return tags, groups
}

// bracketContentAt parses one bracket-delimited tag starting at start, with
// the same 1..40 rune content and []/【】 delimiters as searchTagRe. It returns
// the byte offset where the next match may begin: just past the closing
// delimiter on success, or just past the opening delimiter on failure so a
// nested opener can still match (as a regex engine would try).
func bracketContentAt(title string, start int) (content string, next int, ok bool) {
	openWidth := 0
	switch {
	case start < len(title) && title[start] == '[':
		openWidth = 1
	case start < len(title) && strings.HasPrefix(title[start:], "【"):
		openWidth = len("【")
	default:
		return "", start, false
	}
	contentStart := start + openWidth
	pos := contentStart
	count := 0
	for pos < len(title) {
		r, size := utf8.DecodeRuneInString(title[pos:])
		if r == ']' || r == '】' {
			if count == 0 {
				return "", contentStart, false
			}
			return title[contentStart:pos], pos + size, true
		}
		count++
		if count > 40 {
			return "", contentStart, false
		}
		pos += size
	}
	return "", contentStart, false
}

// firstBracketContent returns the content of a bracket-delimited prefix,
// matching the anchored searchGroupRe pattern without allocating submatches.
func firstBracketContent(title string) (string, bool) {
	content, _, ok := bracketContentAt(title, 0)
	return content, ok
}

func buildAllTagsList(results []indexer.SearchResult) []string {
	tags, _ := collectSearchFacets(results)
	return tags
}

// buildAllGroupsList returns validated group names as []string for JSON encoding
func buildAllGroupsList(results []indexer.SearchResult) []string {
	_, groups := collectSearchFacets(results)
	return groups
}

func buildAllTagsJSON(results []indexer.SearchResult) template.JS {
	tags, _ := collectSearchFacets(results)
	b, _ := json.Marshal(tags)
	return template.JS(b)
}

// buildAllGroupsJSON collects validated group names from full search results
// Used by client to pre-populate _serverGroups so classifyTag works across all pages
func buildAllGroupsJSON(results []indexer.SearchResult) template.JS {
	_, groups := collectSearchFacets(results)
	b, _ := json.Marshal(groups)
	return template.JS(b)
}

// isValidGroup checks if a first-bracket tag looks like a fansub group name
func isValidGroup(g string) bool {
	g = strings.TrimSpace(g)
	if g == "" || len(g) > 40 {
		return false
	}
	// Reject noise: episode ranges, labels, anime titles
	noise := []string{
		"合集", "全集", "总集", "新番", "特别篇", "前篇", "后篇", "番外",
		"剧场版", "第", "OVA", "OAD",
	}
	for _, n := range noise {
		if strings.Contains(g, n) {
			return false
		}
	}
	// Reject if starts with digit (episode range like "01-24TV全集")
	if len(g) > 0 && g[0] >= '0' && g[0] <= '9' {
		return false
	}
	// Accept if: has CJK, or "&", or "-Raws" suffix, or known Latin group
	hasCJK := false
	for _, r := range g {
		if r >= 0x4E00 && r <= 0x9FFF {
			hasCJK = true
			break
		}
		if r >= 0x3040 && r <= 0x30FF {
			hasCJK = true
			break
		}
	}
	if hasCJK {
		return true
	}
	if strings.Contains(g, "&") {
		return true
	}
	if strings.HasSuffix(strings.ToLower(g), "-raws") {
		return true
	}
	// Known Latin group patterns
	known := []string{"DBD", "VCB", "ANK", "Moozzi2", "ReinForce", "Beatrice",
		"Snow", "LowPower", "U3-Project", "AI-Raws", "NC-Raws", "Lilith",
		"GJ.Y", "c.c", "MCE", "7³", "ANi", "Porter"}
	for _, k := range known {
		if strings.HasPrefix(g, k) {
			return true
		}
	}
	// Short ASCII name (2-10 chars, starts with uppercase) = likely a group
	if len(g) >= 2 && len(g) <= 10 && g[0] >= 'A' && g[0] <= 'Z' {
		allASCII := true
		for _, r := range g {
			if r > 127 {
				allASCII = false
				break
			}
		}
		if allASCII {
			return true
		}
	}
	return false
}

// applyTitleFilter drops results whose title does not contain the query.
//
// Torznab indexers match loosely: a search for a short or common title (the
// documented case is "TARI TARI") comes back with a long tail of unrelated
// releases, because the tracker matched on a fragment, a different season, or
// simply ranked it for the query. Those entries are noise in a long list and,
// worse, they get pushed to 115 if the result is grabbed.
//
// Matching rules:
//
//   - Every term must appear, case-insensitively, and a repeated term must
//     appear as many times as it was written. "TARI TARI" is a title, not an
//     emphasis, so a release named "TARI - 01" is a different show and is
//     rejected.
//   - Terms must appear in the order given, which is how a title reads. This is
//     what keeps "TARI TARI" from matching "TARI something TARI", where the two
//     occurrences are unrelated parts of the name.
//   - Punctuation and whitespace are ignored on both sides, so the query
//     "TARI TARI" matches "TARI.TARI", "TARI_TARI", "TARI[TARI]" and
//     "TARITARI" as well as the spaced form.
//
// The query is the one the user typed; the keyword filter (applyKeywordFilter)
// is separate and still applies on top, since it expresses tag requirements
// rather than the search itself.
func applyTitleFilter(results []indexer.SearchResult, query string) []indexer.SearchResult {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return results
	}
	needle := strings.Join(terms, " ")

	out := make([]indexer.SearchResult, 0, len(results))
	for _, r := range results {
		if matchQueryTerms(normalizeForMatch(r.Title), needle, terms) {
			out = append(out, r)
		}
	}
	return out
}

// matchQueryTerms reports whether the normalised title contains every term, in
// order and with the right multiplicity.
//
// A repeated term is handled by matching the whole query as a phrase first:
// "tari tari" matches "tari tari 01" directly. Only when that fails do the terms
// get matched individually, which covers a title that separates them with other
// words ("tari the animation tari") while still requiring each occurrence.
//
// Individual terms must start at a word boundary. Without that constraint a
// term is found inside unrelated words, and the Romanised Japanese title
// "...sare tari sarenakattaridesuga..." matched "TARI TARI" because "tari"
// appears at the end of "sarenakatta" followed by the "ri" of the next word.
// Release names separate words with spaces, dots and brackets, all of which
// normalisation turns into spaces, so the boundary is well defined.
func matchQueryTerms(title, needle string, terms []string) bool {
	if strings.Contains(title, needle) {
		return true
	}
	// A single term that was already rejected as a phrase cannot match in any
	// other way.
	if len(terms) == 1 {
		return false
	}
	// Walk the terms from the left, consuming the title as each is found at a
	// word boundary. The position advances past every match, so a repeated term
	// needs a second, later occurrence rather than reusing the first.
	rest := title
	for _, t := range terms {
		i := indexAtWordStart(rest, t)
		if i < 0 {
			return false
		}
		rest = rest[i+len(t):]
	}
	return true
}

// indexAtWordStart returns the index of the first occurrence of term in s that
// begins at a word boundary, or -1.
//
// A boundary is the start of the string or a space. Concatenated forms such as
// "taritari" still match their first term (the string starts with it), and the
// second occurrence is then found in what remains.
func indexAtWordStart(s, term string) int {
	for off := 0; ; {
		i := strings.Index(s[off:], term)
		if i < 0 {
			return -1
		}
		abs := off + i
		if abs == 0 || s[abs-1] == ' ' {
			return abs
		}
		off = abs + 1
		if off >= len(s) {
			return -1
		}
	}
}

// queryTerms splits a search query into lower-case terms worth matching on.
//
// Single-character terms are dropped: they match almost everything and would
// make the filter ineffective. Repeated terms are kept as written — a title that
// genuinely repeats a word must appear repeated in the release name.
func queryTerms(query string) []string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		// Strip punctuation that never appears meaningfully in a title search
		// but does appear in queries, e.g. a trailing colon from an operator.
		f = strings.Trim(f, `"'()[]{}:,;!?*/\|`)
		if len([]rune(f)) < 2 {
			continue
		}
		n := normalizeForMatch(f)
		if n == "" {
			continue
		}
		out = append(out, n)
	}
	return out
}

// normalizeForMatch lower-cases a title and collapses the punctuation that
// differs between a query and how a release names the same thing.
//
// Releases separate words with dots, underscores or brackets
// ("TARI.TARI", "TARI_TARI", "TARI[TARI]"), so a plain substring test against
// the raw title would miss matches the user expects. Everything except letters,
// digits and CJK is turned into a single space, and runs of spaces collapse.
func normalizeForMatch(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	lastSpace := true // avoid a leading space
	for _, r := range s {
		r = unicode.ToLower(r)
		if isMatchRune(r) {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// isMatchRune reports whether r survives normalisation.
//
// Letters, digits and any non-ASCII rune are kept: the last case covers CJK,
// which is common in the titles this project targets and must not be stripped
// as punctuation.
func isMatchRune(r rune) bool {
	if r >= 'a' && r <= 'z' {
		return true
	}
	if r >= '0' && r <= '9' {
		return true
	}
	return r > 0x7f
}

// applyKeywordFilter filters results using group-aware keyword matching.
// Format: "group:tag1|tag2 othergroup:tag3"
// Within each group: OR. Across groups: AND.
// If keyword is empty, returns all results unchanged.
func applyKeywordFilter(results []indexer.SearchResult, keyword string) []indexer.SearchResult {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return results
	}
	groups := keywordfilter.SplitGroups(kw)
	// Lower-case every alternative once up front. This used to happen inside
	// the per-result loop, re-allocating the same strings for every title.
	terms := make([][]string, 0, len(groups))
	for _, g := range groups {
		var ts []string
		if idx := strings.IndexByte(g, ':'); idx > 0 {
			for _, tag := range strings.Split(g[idx+1:], "|") {
				ts = append(ts, strings.ToLower(tag))
			}
		} else {
			ts = []string{strings.ToLower(g)}
		}
		terms = append(terms, ts)
	}
	filtered := make([]indexer.SearchResult, 0, len(results))
	for i := range results {
		titleLower := strings.ToLower(results[i].Title)
		match := true
		for _, ts := range terms {
			any := false
			for _, t := range ts {
				if strings.Contains(titleLower, t) {
					any = true
					break
				}
			}
			if !any {
				match = false
				break
			}
		}
		if match {
			filtered = append(filtered, results[i])
		}
	}
	return filtered
}

// handleAPILogs serves log lines for the live log panel.
//
// Lines are returned newest-first, matching the panel's display order, so the
// client can prepend an incremental block verbatim.
//
// The `since` marker names the newest line the client already has. Everything
// before it in the buffer is newer, and is returned as-is.
//
// The marker is matched by content, not index: log lines are not unique (a
// recurring message such as "no enabled subscriptions" repeats verbatim), so an
// index-based cursor would jump to the wrong place once the buffer wrapped.
func (s *Server) handleAPILogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// Already newest-first.
	all := logBuf.Lines()

	since := r.URL.Query().Get("since")
	resp := map[string]interface{}{}

	if since == "" {
		resp["lines"] = all
	} else {
		idx := -1
		for i, l := range all {
			if l == since {
				idx = i
				break
			}
		}
		switch {
		case idx < 0:
			// The marker scrolled out of the ring buffer, or the client is
			// stale. Send the whole log and flag it, so the client replaces
			// its content: prepending here would duplicate every line.
			resp["lines"] = all
			resp["reset"] = true
		case idx == 0:
			// Nothing new since the last poll. Returning an empty slice keeps
			// the client from re-adding the line it already shows.
			resp["lines"] = []string{}
		default:
			resp["lines"] = all[:idx]
		}
	}

	json.NewEncoder(w).Encode(resp)
}

// handleWebhooks is the CRUD endpoint for webhook channels.
//
// Actions: list, add, update, delete, toggle, test. Keeping them on one endpoint
// matches how the rest of this panel works (a single POST with an action field)
// and avoids a route per operation. Testing lives here too, so a channel is
// always verified with the configuration that will actually be used.
func (s *Server) handleWebhooks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	hooks := s.loadWebhookConfigs()

	if r.Method == http.MethodGet {
		lang := requestLang(r)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":       true,
			"webhooks": redactWebhookConfigs(hooks),
			"events":   eventTypeList(lang),
		})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, false, "GET 或 POST required")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeJSON(w, false, err.Error())
		return
	}

	action := strings.TrimSpace(r.FormValue("webhook_action"))
	switch action {
	case "add", "update":
		cfg, err := webhookConfigFromForm(r)
		if err != nil {
			writeJSON(w, false, err.Error())
			return
		}
		if action == "add" {
			if cfg.ID == "" {
				cfg.ID = notify.NewWebhookID()
			}
			if cfg.Name == "" {
				cfg.Name = "Webhook " + strconv.Itoa(len(hooks)+1)
			}
			hooks = append(hooks, cfg)
		} else {
			found := false
			for i := range hooks {
				if hooks[i].ID == cfg.ID {
					// An empty secret submitted by the edit form means "keep the
					// stored one": the value is never rendered back into the
					// page, so the form cannot resubmit it.
					if cfg.Secret == "" {
						cfg.Secret = hooks[i].Secret
					}
					hooks[i] = cfg
					found = true
					break
				}
			}
			if !found {
				writeJSON(w, false, "未找到该 Webhook")
				return
			}
		}
		if err := s.saveWebhookConfigs(hooks); err != nil {
			log.Printf("[notify] 保存 webhook 失败: %v", err)
			writeJSON(w, false, "保存失败: "+err.Error())
			return
		}
		log.Printf("[notify] webhook %s: id=%s events=%v enabled=%v",
			action, cfg.ID, cfg.Events, cfg.Enabled)
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "msg": "已保存", "webhooks": redactWebhookConfigs(hooks)})

	case "delete":
		id := strings.TrimSpace(r.FormValue("id"))
		kept := make([]notify.WebhookConfig, 0, len(hooks))
		for _, h := range hooks {
			if h.ID != id {
				kept = append(kept, h)
			}
		}
		if len(kept) == len(hooks) {
			writeJSON(w, false, "未找到该 Webhook")
			return
		}
		if err := s.saveWebhookConfigs(kept); err != nil {
			writeJSON(w, false, "保存失败: "+err.Error())
			return
		}
		log.Printf("[notify] webhook deleted: id=%s", id)
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "msg": "已删除", "webhooks": redactWebhookConfigs(kept)})

	case "toggle":
		id := strings.TrimSpace(r.FormValue("id"))
		on := r.FormValue("enabled") == "1"
		found := false
		for i := range hooks {
			if hooks[i].ID == id {
				hooks[i].Enabled = on
				found = true
				break
			}
		}
		if !found {
			writeJSON(w, false, "未找到该 Webhook")
			return
		}
		if err := s.saveWebhookConfigs(hooks); err != nil {
			writeJSON(w, false, "保存失败: "+err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "msg": "已更新", "webhooks": redactWebhookConfigs(hooks)})

	case "test":
		// A saved channel is tested exactly as stored — including its kind, which
		// decides the payload format. Testing from the form alone used to lose
		// the kind (the test request carries only an id), so a WeChat Work entry
		// was tested as a generic JSON webhook, which that endpoint rejects:
		// subscribing worked while the test button always failed.
		//
		// An unsaved entry is tested from the form values, so a URL can be
		// verified before committing it.
		cfg, err := webhookConfigFromForm(r)
		if err != nil {
			writeJSON(w, false, err.Error())
			return
		}
		if id := cfg.ID; id != "" {
			found := false
			for _, h := range hooks {
				if h.ID != id {
					continue
				}
				found = true
				// Take the stored entry wholesale, then let the form override the
				// fields it actually submitted. This keeps the kind, and it also
				// means a test uses the saved URL rather than depending on the
				// page having sent it.
				merged := h
				if cfg.Name != "" {
					merged.Name = cfg.Name
				}
				if cfg.URL != "" {
					merged.URL = cfg.URL
				}
				if cfg.Secret != "" {
					merged.Secret = cfg.Secret
				}
				if len(cfg.Events) > 0 {
					merged.Events = cfg.Events
				}
				// Kind comes from the form only when it was actually submitted;
				// otherwise the stored one wins.
				if k := strings.TrimSpace(r.FormValue("kind")); k != "" {
					merged.Kind = notify.NormalizeKind(k)
				}
				cfg = merged
				break
			}
			if !found {
				writeJSON(w, false, "未找到该 Webhook")
				return
			}
		}
		if err := notify.TestWebhookChannel(cfg); err != nil {
			log.Printf("[notify] webhook 测试失败: %v", err)
			writeJSON(w, false, "测试失败: "+err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "msg": "测试通知已发送"})

	default:
		writeJSON(w, false, "未知操作: "+action)
	}
}

// webhookConfigFromForm reads a webhook configuration from submitted form data.
func webhookConfigFromForm(r *http.Request) (notify.WebhookConfig, error) {
	rawURL := strings.TrimSpace(r.FormValue("url"))
	if rawURL != "" {
		if err := netguard.ValidateHTTPURL(rawURL); err != nil {
			return notify.WebhookConfig{}, fmt.Errorf("invalid webhook URL: %w", err)
		}
	}
	cfg := notify.WebhookConfig{
		ID:      strings.TrimSpace(r.FormValue("id")),
		Name:    strings.TrimSpace(r.FormValue("name")),
		Kind:    notify.NormalizeKind(r.FormValue("kind")),
		URL:     rawURL,
		Secret:  strings.TrimSpace(r.FormValue("secret")),
		Events:  r.Form["events"],
		Enabled: r.FormValue("enabled") == "1",
	}
	return cfg, nil
}

// redactWebhookConfigs removes stored signing secrets from API responses; the
// edit form leaves the secret blank to keep the existing value.
func redactWebhookConfigs(hooks []notify.WebhookConfig) []notify.WebhookConfig {
	out := make([]notify.WebhookConfig, len(hooks))
	for i, h := range hooks {
		h.Secret = ""
		out[i] = h
	}
	return out
}

// eventTypeList renders the subscribable event types for the settings page.
func eventTypeList(lang string) []map[string]string {
	out := make([]map[string]string, 0, len(notify.AllEventTypes()))
	for _, t := range notify.AllEventTypes() {
		out = append(out, map[string]string{
			"value": string(t),
			"label": eventTypeLabel(lang, t),
		})
	}
	return out
}

// eventTypeLabel gives an event type a translated description.
func eventTypeLabel(lang string, t notify.EventType) string {
	switch t {
	case notify.EventTaskSubmitted:
		return tr(lang, "event_task_submitted")
	case notify.EventTaskFailed:
		return tr(lang, "event_task_failed")
	case notify.EventRSSFound:
		return tr(lang, "event_rss_found")
	case notify.EventSubFailed:
		return tr(lang, "event_sub_failed")
	case notify.EventSubRecovered:
		return tr(lang, "event_sub_recovered")
	case notify.EventUpdateAvailable:
		return tr(lang, "event_update_available")
	case notify.EventJackettUpdateAvailable:
		return tr(lang, "event_jackett_update")
	case notify.EventServerStarted:
		return tr(lang, "event_server_started")
	case notify.EventLog:
		return tr(lang, "event_log")
	}
	return string(t)
}

// requestLang reads the panel language from the request cookie.
func requestLang(r *http.Request) string {
	if c, err := r.Cookie("r2c_lang"); err == nil && c.Value == "en" {
		return "en"
	}
	return "zh"
}

// requestUILang resolves the same interface language pageData uses for the
// rendered page: the logged-in agent's setting first, then web-settings.json.
// AJAX handlers on the discover page need this so TMDB metadata, genres and
// language chips follow the selected UI language rather than staying Chinese.
func (s *Server) requestUILang(r *http.Request) string {
	if s.agent() != nil {
		if st := s.agent().GetSettings(); st.Lang == "en" || st.Lang == "zh" {
			return st.Lang
		}
	}
	if ws := s.loadWebSettings(); ws.Lang == "en" || ws.Lang == "zh" {
		return ws.Lang
	}
	if r != nil {
		if c, err := r.Cookie("r2c_lang"); err == nil && (c.Value == "en" || c.Value == "zh") {
			return c.Value
		}
	}
	return "zh"
}

func (s *Server) handleAPILang(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	lang := strings.TrimSpace(r.FormValue("lang"))
	if lang != "zh" && lang != "en" {
		lang = "zh"
	}
	ws := s.loadWebSettings()
	ws.Lang = lang
	s.saveWebSettings(ws)
	// Also update agent settings
	if s.agent() != nil {
		st := s.agent().GetSettings()
		st.Lang = lang
		s.agent().UpdateSettings(st)
	}
	// Set cookie for login page language consistency
	http.SetCookie(w, &http.Cookie{Name: "r2c_lang", Value: lang, Path: "/", MaxAge: 365 * 24 * 3600})
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"ok":true}`)
}

// ---------- login ----------

func (s *Server) handleQRLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		img, err := p115pkg.StartQrcodeLogin()
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"qrcode":"data:image/png;base64,%s"}`, base64Encode(img))
		return
	}
	if r.URL.Query().Get("poll") == "1" {
		success, err := p115pkg.PollQrcodeLogin()
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"status": err.Error()})
			return
		}
		if success {
			newAgent, err := p115pkg.FinishQrcodeLogin()
			if err != nil {
				json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
				return
			}
			s.SetAgent(newAgent)
			fmt.Fprint(w, `{"status":"ok"}`)
		} else {
			fmt.Fprint(w, `{"status":"waiting"}`)
		}
		return
	}
	data := s.pageData("", "")
	data.Page = "settings"
	data.ShowQR = true
	if s.agent() != nil {
		data.Settings = s.agent().GetSettings()
		data.ProxyHTTP = s.proxyHTTP()
	}
	dashboardTemplate.Execute(w, data)
}

func (s *Server) handleCookiesLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderResult(w, "", err.Error())
		return
	}
	cookies := strings.TrimSpace(r.FormValue("cookies"))
	if cookies == "" {
		s.renderMsg(w, "", "err_cookies_empty")
		return
	}
	newAgent, err := p115pkg.ReloginWithCookies(cookies)
	if err != nil {
		log.Printf("[auth] cookies login failed: %v", err)
		s.renderResult(w, "", tr(s.langFromAgent(), "err_login_failed")+err.Error())
		return
	}
	s.SetAgent(newAgent)
	log.Printf("[auth] cookies updated successfully")
	s.renderMsg(w, "cookies_updated", "")
}

func (s *Server) handleTestJackett(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	url := strings.TrimSpace(r.FormValue("url"))
	apikey := strings.TrimSpace(r.FormValue("apikey"))
	if url == "" || apikey == "" {
		writeJSON(w, false, tr(s.langFromAgent(), "jk_test_empty"))
		return
	}
	if err := netguard.ValidateHTTPURL(url); err != nil {
		writeJSON(w, false, err.Error())
		return
	}
	if err := jackett.Test(jackett.Config{URL: url, APIKey: apikey}); err != nil {
		writeJSON(w, false, err.Error())
		return
	}
	writeJSON(w, true, tr(s.langFromAgent(), "jk_test_ok"))
}

func (s *Server) handleTest115(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.agent() == nil {
		fmt.Fprint(w, `{"ok":false,"msg":"`+tr(s.langFromAgent(), "err_not_logged_in")+`"}`)
		return
	}
	if err := s.agent().TestConnection(); err != nil {
		if isP115AuthError(err) {
			runtimeIssues.Raise("auth:115", IssueError, "auth", "", err.Error())
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": err.Error()})
		return
	}
	runtimeIssues.Resolve("auth:115")
	fmt.Fprintf(w, `{"ok":true,"msg":"%s"}`, tr(s.langFromAgent(), "conn_ok"))
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"ok":true,"msg":"%s"}`, tr(s.langFromAgent(), "restarting_json"))

	go func() {
		time.Sleep(500 * time.Millisecond)
		// Reuse doRestart so both paths handle systemd identically: delegating
		// the restart matters here too, and a second copy of the spawn logic
		// would drift from it.
		doRestart()
	}()
}

// handleCheckUpdate queries GitHub for the latest release.
func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	type updateInfo struct {
		Latest    string `json:"latest"`
		Current   string `json:"current"`
		HasUpdate bool   `json:"has_update"`
		URL       string `json:"url,omitempty"`
	}
	w.Header().Set("Content-Type", "application/json")

	info := updateInfo{Current: Version}

	// Prefer what the background poll already knows, so the page answers without
	// a GitHub round trip. Fall back to querying directly if it has not run yet.
	s.updateNoticeMu.Lock()
	cached := s.updateNotice
	s.updateNoticeMu.Unlock()

	if cached != "" {
		info.Latest = cached
		info.HasUpdate = compareVersion(cached, Version) > 0
		if info.HasUpdate {
			info.URL = "https://github.com/lingeringdawn/pan-fetcher/releases/tag/" + cached
		}
		json.NewEncoder(w).Encode(info)
		return
	}

	resp, err := s.httpClient().Get("https://api.github.com/repos/lingeringdawn/pan-fetcher/releases/latest")
	if err != nil {
		json.NewEncoder(w).Encode(info)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		json.NewEncoder(w).Encode(info)
		return
	}

	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		json.NewEncoder(w).Encode(info)
		return
	}

	info.Latest = release.TagName
	info.HasUpdate = compareVersion(release.TagName, Version) > 0
	info.URL = release.HTMLURL

	json.NewEncoder(w).Encode(info)
}

// handleDoUpdate downloads the latest binary from GitHub and replaces self.
func (s *Server) handleDoUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	lang := s.langFromAgent()
	w.Header().Set("Content-Type", "application/json")

	// pan-fetcher is Linux-only, so the release asset is unambiguous.
	const binaryName = "pan-fetcher"
	goarch := runtime.GOARCH

	// Get latest release info
	resp, err := s.httpClient().Get("https://api.github.com/repos/lingeringdawn/pan-fetcher/releases/latest")
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_fetch_failed") + ": " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_fetch_failed") + fmt.Sprintf(": HTTP %d", resp.StatusCode)})
		return
	}

	var release struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release); err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_parse_failed")})
		return
	}

	if release.TagName == Version {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_already_latest")})
		return
	}

	// Find the exact Linux asset for this architecture. Substring matching used
	// to be enough to pick a file, but integrity checks need the exact name.
	assetName := fmt.Sprintf("pan-fetcher-%s-linux-%s.tar.gz", release.TagName, goarch)
	var downloadURL, expectedSHA string
	var checksumsURL string
	for _, a := range release.Assets {
		if a.Name == assetName {
			downloadURL = a.URL
			if d, ok := normalizeSHA256(a.Digest); ok {
				expectedSHA = d
			}
		}
		if a.Name == "checksums.txt" || a.Name == "checksums-"+goarch+".txt" {
			checksumsURL = a.URL
		}
	}
	if downloadURL == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": trf(lang, "update_no_asset", "linux/"+goarch)})
		return
	}
	// Prefer the signed-in-transport digest GitHub computed for the asset; fall
	// back to checksums.txt published with the release.
	if expectedSHA == "" && checksumsURL != "" {
		sumResp, err := s.httpClient().Get(checksumsURL)
		if err == nil {
			if sumResp.StatusCode == http.StatusOK {
				if data, rerr := io.ReadAll(io.LimitReader(sumResp.Body, maxChecksumFileBytes+1)); rerr == nil && len(data) <= maxChecksumFileBytes {
					if sum, perr := parseChecksumFor(string(data), assetName); perr == nil {
						expectedSHA = sum
					}
				}
			}
			sumResp.Body.Close()
		}
	}
	if expectedSHA == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": "release asset has no SHA-256 digest; refusing to install an unverifiable binary"})
		return
	}

	// Download the archive
	dlResp, err := s.httpClient().Get(downloadURL)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_download_failed") + ": " + err.Error()})
		return
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_download_failed") + fmt.Sprintf(": HTTP %d", dlResp.StatusCode)})
		return
	}
	archive, err := io.ReadAll(io.LimitReader(dlResp.Body, maxUpdateArchiveBytes+1))
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_download_failed") + ": " + err.Error()})
		return
	}
	if len(archive) > maxUpdateArchiveBytes {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": fmt.Sprintf("update archive exceeds %d MB", maxUpdateArchiveBytes>>20)})
		return
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != expectedSHA {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": "update archive SHA-256 mismatch; refusing to install"})
		return
	}

	// Extract the binary from the tar.gz archive.
	binaryData, err := extractFromTarGz(bytes.NewReader(archive), binaryName)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": tr(lang, "update_download_failed") + ": " + err.Error()})
		return
	}

	exe, err := os.Executable()
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": "executable: " + err.Error()})
		return
	}

	// Write new binary next to the executable (same filesystem = atomic rename works)
	tmpPath := exe + ".new"
	if err := os.WriteFile(tmpPath, binaryData, 0755); err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": updateWriteError(lang, tmpPath, err)})
		return
	}

	// Replace the running binary. On Linux the running executable may be renamed
	// over, so this succeeds in place and we then restart ourselves.
	if err := os.Rename(tmpPath, exe); err != nil {
		os.Remove(tmpPath)
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": updateWriteError(lang, exe, err)})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "msg": tr(lang, "update_ok")})
	go func() { time.Sleep(500 * time.Millisecond); doRestart() }()
}

// updateWriteError turns a failed binary replacement into an actionable message.
//
// A bare os error ("open /opt/.../pan-fetcher.new: permission denied") gives the
// user no idea what to do. The usual cause is an install directory owned by
// root while the service runs unprivileged, so name the directory and the fix.
func updateWriteError(lang, path string, err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return trf(lang, "update_need_sudo_fmt", filepath.Dir(path))
	}
	return tr(lang, "update_install_failed") + ": " + err.Error()
}

// extractFromTarGz extracts a named file from a .tar.gz stream.
func extractFromTarGz(r io.Reader, name string) ([]byte, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	// Bound decompressed bytes so a gzip/tar bomb cannot exhaust memory.
	tr := tar.NewReader(io.LimitReader(gz, maxUpdateBinaryBytes+64<<20))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("tar: %w", err)
		}
		if hdr.Name == name || filepath.Base(hdr.Name) == name {
			if !hdr.FileInfo().Mode().IsRegular() {
				return nil, fmt.Errorf("archive entry %q is not a regular file", hdr.Name)
			}
			data, err := io.ReadAll(io.LimitReader(tr, maxUpdateBinaryBytes+1))
			if err != nil {
				return nil, err
			}
			if len(data) > maxUpdateBinaryBytes {
				return nil, fmt.Errorf("binary %q exceeds %d MB", name, maxUpdateBinaryBytes>>20)
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("binary %q not found in archive", name)
}

// compareVersion compares two semver strings (e.g. "v2.0.1" vs "v2.0.0").
// Returns positive if a > b, zero if equal, negative if a < b.
//
// Pre-release suffixes are understood: a version carrying one (-rc1, -beta2)
// sorts below the same version without it, so "v2.0.1-rc1" < "v2.0.1" but
// "v2.0.1-rc1" > "v2.0.0". Parsing previously ignored the suffix entirely,
// which made "v2.0.1-rc1" compare equal to "v2.0.0" and hid the update.
func compareVersion(a, b string) int {
	va, pa := parseVersion(a)
	vb, pb := parseVersion(b)

	for i := 0; i < len(va) && i < len(vb); i++ {
		if va[i] != vb[i] {
			return va[i] - vb[i]
		}
	}
	if d := len(va) - len(vb); d != 0 {
		return d
	}
	// Numeric parts equal: a release outranks its own pre-release.
	switch {
	case pa == "" && pb != "":
		return 1
	case pa != "" && pb == "":
		return -1
	case pa == pb:
		return 0
	case pa < pb:
		return -1
	default:
		return 1
	}
}

// parseVersion splits "v1.2.3-rc1" into its numeric parts and pre-release tag.
// Non-numeric segments are skipped rather than silently becoming zero, so a
// malformed version cannot masquerade as a valid one.
func parseVersion(s string) ([]int, string) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")

	prerelease := ""
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		prerelease = s[i+1:]
		s = s[:i]
	}

	parts := strings.Split(s, ".")
	nums := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			continue // drop unparsable segments instead of counting them as 0
		}
		nums = append(nums, n)
	}
	return nums, prerelease
}

// runningUnderSystemd reports whether this process was started by systemd.
//
// It is detected from the unit in the cgroup path, which systemd sets for every
// service process. INIT_PROCESS / NOTIFY_SOCKET alone are not enough: the first
// is only set for PID 1, and the second can be absent depending on unit type.
func runningUnderSystemd() bool {
	if os.Getenv("INVOCATION_ID") != "" {
		// Set by systemd for each unit invocation (v232+). Unambiguous and
		// inherited by children, but only consulted here, never exported.
		return true
	}
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return false
	}
	return strings.Contains(string(data), ".service")
}

// doRestart replaces the running process with a fresh one.
//
// Under systemd the restart is delegated to the service manager: exiting with a
// non-zero status makes systemd start a new main process, which keeps the unit's
// supervision (restart policy, cgroup, kill mode) authoritative.
//
// Spawning a detached child and exiting — what this did before — conflicts with
// that. With KillMode=process systemd does not clean up the unit's processes, so
// the detached child and the process systemd starts after the exit both try to
// bind the port; one wins, the other dies, and the unit restarts forever.
func doRestart() {
	if runningUnderSystemd() {
		log.Printf("[update] exiting for systemd to restart the service")
		os.Exit(1)
	}

	exe, err := os.Executable()
	if err != nil {
		log.Printf("[update] failed to get executable: %v", err)
		os.Exit(1)
	}
	var args []string
	skipNext := false
	for i, a := range os.Args {
		if i == 0 {
			continue
		}
		if skipNext {
			skipNext = false
			continue
		}
		if a == "--port" || a == "-p" {
			args = append(args, a)
			if i+1 < len(os.Args) {
				args = append(args, os.Args[i+1])
			}
			skipNext = true
			continue
		}
		args = append(args, a)
	}
	cmd := exec.Command(exe, args...)
	// Keep the current working directory.
	//
	// It used to be set to the binary's folder, which broke every relative path
	// in the new process: config.toml was no longer found, so the database path
	// fell back to a default beside the binary and the data directory (and with
	// it web-settings.json and the Jackett connection) moved out from under the
	// deployment. Leaving the working directory alone preserves whatever the
	// service manager or operator established.
	cmd.Dir = ""
	// Detach into a new session so the replacement process survives our exit.
	// Setsid also creates a new process group; Setpgid must not be combined with
	// it, since setpgid(2) rejects a session leader with EPERM.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		log.Printf("[update] failed to spawn: %v", err)
		os.Exit(1)
	}
	log.Printf("[update] new process started (pid %d), exiting", cmd.Process.Pid)
	os.Exit(0)
}

// ---------- search ----------

func (s *Server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	data := s.pageData("", "")
	data.Page = "discover"
	ws := s.loadWebSettings()
	data.PageSize = ws.PageSize
	if data.PageSize <= 0 {
		data.PageSize = 50
	}
	data.TMDBMissing = strings.TrimSpace(ws.TMDBAPIKey) == ""
	dashboardTemplate.Execute(w, data)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	data := s.pageData("", "")
	data.Page = "search"
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		// /discover and saved-search links can land here with a query already
		// filled in; the client starts the asynchronous search when requested.
		data.SearchQuery = q
	}
	ws := s.loadWebSettings()
	pageSize := ws.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}

	// Populate the indexer filter checkboxes from Jackett's activated indexers.
	// Copy the cached slice under jackettCacheMu: a background refresh replaces
	// the slice concurrently, and reading it here without the lock was a race.
	s.jackettCacheMu.Lock()
	jackettLibrary := append([]jackett.IndexerInfo(nil), s.jackettCache...)
	s.jackettCacheMu.Unlock()
	s.jackettActiveMu.Lock()
	s.loadJackettEnabled()
	for _, jk := range jackettLibrary {
		if !s.jackettActive[jk.ID] {
			continue
		}
		data.IndexerList = append(data.IndexerList, indexer.IndexerInfo{
			ID:       "jackett:" + jk.ID,
			Name:     jk.Name,
			Type:     jk.Type,
			Language: jk.Language,
			SiteLink: jk.SiteLink,
			Enabled:  true,
			Source:   "jackett",
		})
	}
	s.jackettActiveMu.Unlock()
	// Load saved searches
	data.SavedSearches = s.loadSavedSearches()

	if r.Method == http.MethodPost {
		if r.FormValue("action") == "unsubscribe" {
			s.handleSearchUnsubscribe(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		q := strings.TrimSpace(r.FormValue("q"))
		if q == "" {
			data.Error = tr(s.langFromAgent(), "enter_search_kw")
			dashboardTemplate.Execute(w, data)
			return
		}
		if !s.jackettConfigured() {
			data.Error = tr(s.langFromAgent(), "err_jackett_not_configured")
			dashboardTemplate.Execute(w, data)
			return
		}

		// Parse filters. A sort field without a direction defaults to descending;
		// the selection is only the initial display state of the browser-side
		// cache, where all later sorting/filtering/paging happens.
		sortBy, sortDir := parseSearchSort(r)
		keyword := strings.TrimSpace(r.FormValue("keyword"))
		indexers := r.Form["indexer"]

		// Determine which Jackett indexers participate in this search.
		s.jackettActiveMu.Lock()
		s.loadJackettEnabled()
		jackettActiveSet := make(map[string]bool)
		for id := range s.jackettActive {
			jackettActiveSet[id] = true
		}
		s.jackettActiveMu.Unlock()

		// Selected IDs arrive either prefixed ("jackett:foo") or bare, depending
		// on which page issued the request; normalise both forms.
		var selectedIDs []string
		for _, id := range indexers {
			id = strings.TrimPrefix(id, "jackett:")
			if id != "" {
				selectedIDs = append(selectedIDs, id)
			}
		}

		// A selection queries the chosen indexers directly and in parallel. The
		// aggregate endpoint waits for every configured indexer, so mikan's slow
		// upstream used to stall a search that only wanted acgrip. Without a
		// selection the aggregate result is filtered to the activated set, as
		// before.
		selectedLower := make(map[string]bool, len(selectedIDs))
		for _, id := range selectedIDs {
			selectedLower[strings.ToLower(id)] = true
		}
		data.SearchQuery = q
		data.SearchKeyword = keyword
		data.SearchSort = sortBy
		data.SearchSortDir = sortDir
		data.SearchIndexers = indexers
		data.PageSize = pageSize
		payload, searchErrors := buildSearchPayloadFromOutcome(
			q, keyword, sortBy, sortDir, pageSize, indexers,
			selectedLower, jackettActiveSet, s.searchJackettSelected(selectedIDs, q, 0), ws.filterSearchTitle(),
		)
		data.SearchErrors = searchErrors
		data.SearchPayloadJSON = buildSearchPayloadJSON(payload)
	}
	data.PageSize = pageSize
	dashboardTemplate.Execute(w, data)
}

// ---------- indexer management ----------

func (s *Server) handleIndexers(w http.ResponseWriter, r *http.Request) {
	data := s.pageData("", "")
	data.Page = "indexers"

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		action := r.FormValue("action")
		id := r.FormValue("id")

		switch action {
		case "jk_add_to_jackett":
			s.handleJKAddToJackett(w, r, id)
			return
		case "jk_remove_from_jackett":
			s.handleJKRemoveFromJackett(w, r, id)
			return
		case "jk_activate":
			s.jackettActiveMu.Lock()
			if s.jackettActive == nil {
				s.jackettActive = make(map[string]bool)
			}
			s.jackettActive[id] = true
			s.saveJackettEnabled()
			s.jackettActiveMu.Unlock()
			log.Printf("[jackett] %s activated", id)
		case "jk_deactivate":
			s.jackettActiveMu.Lock()
			if s.jackettActive != nil {
				delete(s.jackettActive, id)
				s.saveJackettEnabled()
			}
			s.jackettActiveMu.Unlock()
			log.Printf("[jackett] %s deactivated", id)
		case "jk_activate_batch":
			ids := r.Form["ids"]
			s.jackettActiveMu.Lock()
			if s.jackettActive == nil {
				s.jackettActive = make(map[string]bool)
			}
			for _, bid := range ids {
				if bid != "" {
					s.jackettActive[bid] = true
				}
			}
			s.saveJackettEnabled()
			s.jackettActiveMu.Unlock()
			log.Printf("[jackett] batch activated %d indexers", len(ids))
		case "jk_deactivate_all":
			s.jackettActiveMu.Lock()
			s.jackettActive = make(map[string]bool)
			s.saveJackettEnabled()
			s.jackettActiveMu.Unlock()
			log.Printf("[jackett] all indexers deactivated")
		case "jk_test":
			s.handleJKTestIndexer(w, r, id)
			return
		}
		if r.Header.Get("X-Requested-With") == "XMLHttpRequest" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		http.Redirect(w, r, "/indexers", http.StatusSeeOther)
		return
	}

	// Use cached Jackett data; trigger background refresh for next request.
	data.JackettURL = s.jackettURL()
	data.JackettAPIKey = s.jackettAPIKey()
	data.JackettAdminPassword = s.jackettAdminPassword()
	data.JackettInstalled = s.jackettInstalled()
	s.jackettCacheMu.Lock()
	data.JackettLibrary = append([]jackett.IndexerInfo(nil), s.jackettCache...)
	s.jackettCacheMu.Unlock()
	// Refresh in the background, at most one run in flight and only when the
	// cache is stale. Page reloads used to fire a Jackett list request each time.
	s.scheduleJackettRefresh()

	// Build the activated list from Jackett's configured indexers.
	s.jackettActiveMu.Lock()
	s.loadJackettEnabled()
	for _, jk := range data.JackettLibrary {
		if !s.jackettActive[jk.ID] {
			continue
		}
		data.IndexerList = append(data.IndexerList, indexer.IndexerInfo{
			ID:       jk.ID,
			Name:     jk.Name,
			Type:     jk.Type,
			Language: jk.Language,
			SiteLink: jk.SiteLink,
			Enabled:  true,
			Healthy:  true,
			Source:   "jackett",
		})
	}
	s.jackettActiveMu.Unlock()
	for i := range data.IndexerList {
		fillIndexerHealth(&data.IndexerList[i])
	}
	dashboardTemplate.Execute(w, data)
}

// handleJKTestIndexer actively probes one indexer for the "test" button.
//
// It sends a real search request to the indexer's own Torznab endpoint, because
// that is the path subscriptions use; a caps call would be answered by Jackett
// without ever touching the upstream. The outcome goes through the same passive
// stats the search path records, so the row and the runtime-issue list update
// exactly as they would after an ordinary search.
func (s *Server) handleJKTestIndexer(w http.ResponseWriter, r *http.Request, id string) {
	w.Header().Set("Content-Type", "application/json")
	id = strings.TrimSpace(strings.TrimPrefix(id, "jackett:"))
	if id == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": "missing id"})
		return
	}
	start := time.Now()
	_, err := jackett.SearchIndexer(s.jackettConfig(), id, "", nil, 0)
	latency := time.Since(start)
	recordIndexerOutcome(id, latency, err)
	st, _ := indexerHealth.Get(id)
	resp := map[string]interface{}{
		"ok":         err == nil,
		"status":     indexerStatusOf(st),
		"latency_ms": latency.Milliseconds(),
		"last_test":  st.LastAttempt.Format("01-02 15:04"),
	}
	if err != nil {
		resp["msg"] = err.Error()
	}
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleJackettList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.jackettURL() == "" || s.jackettAPIKey() == "" {
		fmt.Fprint(w, `{"ok":false,"msg":"not configured"}`)
		return
	}

	jk := s.refreshJackettCache()
	if len(jk) == 0 {
		fmt.Fprint(w, `{"ok":true,"data":[],"active":[]}`)
		return
	}

	// Build active ID list from server state (always up-to-date)
	s.jackettActiveMu.Lock()
	activeIDs := make([]string, 0, len(s.jackettActive))
	for id := range s.jackettActive {
		activeIDs = append(activeIDs, id)
	}
	s.jackettActiveMu.Unlock()

	data, _ := json.Marshal(jk)
	activeJSON, _ := json.Marshal(activeIDs)
	fmt.Fprintf(w, `{"ok":true,"data":%s,"active":%s}`, data, activeJSON)
}

// handleJackettAll returns ALL Jackett indexers (including unconfigured).
func (s *Server) handleJackettAll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.jackettURL() == "" || s.jackettAPIKey() == "" {
		fmt.Fprint(w, `{"ok":false,"msg":"not configured"}`)
		return
	}
	all, err := jackett.ListAllIndexers(s.jackettConfig())
	if err != nil {
		// Encode through json rather than Fprintf: Jackett errors contain
		// quotes (e.g. Get "http://...": deadline exceeded), which broke the
		// response body and surfaced in the UI as a JSON parse error.
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": err.Error()})
		return
	}
	data, _ := json.Marshal(all)
	fmt.Fprintf(w, `{"ok":true,"data":%s}`, data)
}

// handleJackettAdd configures an indexer in Jackett via the admin API.
func (s *Server) handleJackettAdd(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		fmt.Fprint(w, `{"ok":false,"msg":"POST required"}`)
		return
	}
	id := r.FormValue("id")
	if id == "" {
		fmt.Fprint(w, `{"ok":false,"msg":"missing id"}`)
		return
	}
	jc := s.jackettConfig()
	if err := jackett.AddIndexer(jc, id); err != nil {
		// Encoded via json so quotes in the error cannot corrupt the body.
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": err.Error()})
		return
	}
	log.Printf("[jackett] added indexer: %s", id)
	fmt.Fprint(w, `{"ok":true,"msg":"added"}`)
}

// jackettCacheTTL bounds how often a page load may trigger a background refresh
// of Jackett's indexer list.
const jackettCacheTTL = 10 * time.Second

// scheduleJackettRefresh starts a background refresh unless one is already
// running or the cached list is still fresh.
func (s *Server) scheduleJackettRefresh() {
	s.jackettCacheMu.Lock()
	if s.jackettRefreshing || (!s.jackettCacheTime.IsZero() && time.Since(s.jackettCacheTime) < jackettCacheTTL) {
		s.jackettCacheMu.Unlock()
		return
	}
	s.jackettRefreshing = true
	// Record the attempt, not just the last success: when Jackett is unreachable
	// the list keeps its old timestamp, and every page load would retry at once.
	s.jackettCacheTime = time.Now()
	s.jackettCacheMu.Unlock()
	go func() {
		defer func() {
			s.jackettCacheMu.Lock()
			s.jackettRefreshing = false
			s.jackettCacheMu.Unlock()
		}()
		s.refreshJackettCache()
	}()
}

// refreshJackettCache fetches the latest indexer list from Jackett,
// updates the cache, and prunes stale entries from the active set.
func (s *Server) refreshJackettCache() []jackett.IndexerInfo {
	if s.jackettURL() == "" || s.jackettAPIKey() == "" {
		return nil
	}

	jk, err := jackett.ListIndexers(s.jackettConfig())
	if err != nil {
		log.Printf("[jackett] list indexers: %v", err)
		s.jackettCacheMu.Lock()
		cached := s.jackettCache
		s.jackettCacheMu.Unlock()
		return cached
	}

	// Build set of current Jackett IDs
	currentIDs := make(map[string]bool, len(jk))
	for _, idx := range jk {
		currentIDs[idx.ID] = true
	}

	// Update cache; log only if count changed
	s.jackettCacheMu.Lock()
	oldCount := len(s.jackettCache)
	s.jackettCache = jk
	s.jackettCacheTime = time.Now()
	s.jackettCacheMu.Unlock()

	if len(jk) != oldCount {
		log.Printf("[jackett] loaded %d configured indexers (was %d)", len(jk), oldCount)
	}

	// Prune stale entries from jackettActive
	s.jackettActiveMu.Lock()
	s.loadJackettEnabled()
	changed := false
	for id := range s.jackettActive {
		if !currentIDs[id] {
			delete(s.jackettActive, id)
			changed = true
			log.Printf("[jackett] removed stale activation: %s", id)
		}
	}
	if changed {
		s.saveJackettEnabled()
	}
	s.jackettActiveMu.Unlock()

	return jk
}

// ---------- Jackett discovery / install ----------

// handleJackettDiscover probes the local machine for a Jackett instance and
// returns what it found so the settings form can be pre-filled.
//
// The API key is deliberately not persisted here: the caller decides whether to
// save it, so that merely opening the page never overwrites a working config.
func (s *Server) handleJackettDiscover(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	d := jackett.Discover()
	log.Printf("[jackett] discover: found=%v running=%v url=%q config=%q",
		d.Found, d.Running, d.URL, d.ConfigPath)

	resp := map[string]interface{}{
		"ok":             true,
		"found":          d.Found,
		"running":        d.Running,
		"url":            d.URL,
		"apikey":         d.APIKey,
		"admin_password": d.AdminPassword,
		"port":           d.Port,
		"config_path":    d.ConfigPath,
		"source":         d.Source,
		// The install directory is reported so the UI can show where Jackett
		// would be placed before the user commits to downloading it.
		"install_dir": s.jackettInstallDir(),
	}
	json.NewEncoder(w).Encode(resp)
}

// handleJackettInstall downloads and extracts Jackett, then optionally starts it.
//
// The download is large (roughly 50 MB) so the operation runs synchronously but
// reports its progress trail in the response; the UI shows a spinner meanwhile.
func (s *Server) handleJackettInstall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		writeJSON(w, false, "POST required")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeJSON(w, false, err.Error())
		return
	}
	force := r.FormValue("force") == "1"
	startAfter := r.FormValue("start") != "0" // default: start it

	dir := s.jackettInstallDir()
	log.Printf("[jackett] install requested: dir=%s force=%v start=%v", dir, force, startAfter)

	res, err := jackett.Install(r.Context(), dir, force, log.Printf)
	if err != nil {
		log.Printf("[jackett] install failed: %v", err)
		writeJSON(w, false, err.Error())
		return
	}

	// Adopt the freshly installed instance's settings automatically.
	url := s.jackettURL()
	apiKey := s.jackettAPIKey()
	adminPassword := s.jackettAdminPassword()
	if d := jackett.Discover(); d.Found {
		if d.URL != "" {
			url = d.URL
		}
		if d.APIKey != "" {
			apiKey = d.APIKey
		}
		if d.AdminPassword != "" {
			adminPassword = d.AdminPassword
		}
	}
	if url == "" {
		url = fmt.Sprintf("http://127.0.0.1:%d", jackett.DefaultPort)
	}

	if startAfter {
		// Start reports the endpoint that actually answered, which may differ
		// from the requested one: Jackett reads its port from an OS-level data
		// folder rather than from the install directory.
		actualURL, err := jackett.Start(r.Context(), dir, url, log.Printf)
		if err != nil {
			// The install itself succeeded, so report the start failure but keep
			// the discovered settings so the user can retry manually.
			s.applyJackettSettings(url, apiKey, adminPassword)
			writeJSON(w, false, "安装完成，但启动失败: "+err.Error())
			return
		}
		url = actualURL
		res.Started = true
		// Re-read the config now that Jackett has initialised its data folder;
		// this is when a freshly generated API key becomes available.
		if d := jackett.Discover(); d.Found {
			if d.APIKey != "" {
				apiKey = d.APIKey
			}
			if d.AdminPassword != "" {
				adminPassword = d.AdminPassword
			}
		}
	}

	s.applyJackettSettings(url, apiKey, adminPassword)
	go s.refreshJackettCache()

	log.Printf("[jackett] install complete: %s (started=%v)", res.Dir, res.Started)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":      true,
		"msg":     "Jackett 安装完成",
		"url":     url,
		"apikey":  apiKey,
		"started": res.Started,
		"version": res.Version,
		"dir":     res.Dir,
		"log":     res.Log,
	})
}

// normalizeJackettMode maps an arbitrary value onto a known mode.
//
// Empty means managed: that is the behaviour of every config written before the
// switch existed, so an upgrade keeps working without touching settings.
func normalizeJackettMode(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), JackettModeExternal) {
		return JackettModeExternal
	}
	return JackettModeManaged
}

// handleJackettUninstall stops the managed Jackett and removes its files.
//
// The data directory is kept by default: it holds the API key and the user's
// indexer configuration, and losing it silently would be a nasty surprise. A
// purge is available explicitly.
func (s *Server) handleJackettUninstall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		writeJSON(w, false, "POST required")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeJSON(w, false, err.Error())
		return
	}
	purge := r.FormValue("purge") == "1"
	dir := s.jackettInstallDir()

	if _, err := os.Stat(dir); os.IsNotExist(err) {
		writeJSON(w, false, "未找到 Jackett 安装目录: "+dir)
		return
	}

	log.Printf("[jackett] uninstall requested: dir=%s purge=%v", dir, purge)
	steps, err := jackett.Uninstall(dir, purge)
	if err != nil {
		log.Printf("[jackett] uninstall failed: %v", err)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":  false,
			"msg": err.Error(),
			"log": steps,
		})
		return
	}

	// Clear the connection details only when the data directory went too;
	// otherwise the config may still point at an instance the user keeps.
	if purge {
		s.applyJackettSettings("", "", "")
		s.jackettCacheMu.Lock()
		s.jackettCache = nil
		s.jackettCacheMu.Unlock()
	}

	log.Printf("[jackett] uninstalled (purge=%v)", purge)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":    true,
		"msg":   uninstallResultMessage(purge),
		"log":   steps,
		"purge": purge,
		"dir":   dir,
	})
}

func uninstallResultMessage(purge bool) string {
	if purge {
		return "已卸载 Jackett 并清除其数据（含索引器配置与 API Key）"
	}
	return "已卸载 Jackett，数据目录保留（含索引器配置与 API Key）"
}

// handleJackettEnv reports what the host provides for running Jackett.
//
// The panel calls this before offering an install so a missing dependency is
// surfaced with the exact command that fixes it, rather than letting the user
// download 50 MB that cannot start.
func (s *Server) handleJackettEnv(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rep := jackett.DetectEnv(s.jackettInstallDir())
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":     true,
		"env":    rep,
		"usable": rep.Supported(),
	})
}

// handleJackettInstallDeps installs the system packages Jackett needs.
//
// It only runs when the environment check says it can (root plus a known
// package manager); otherwise the response explains what to run by hand.
func (s *Server) handleJackettInstallDeps(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		writeJSON(w, false, "POST required")
		return
	}

	rep := jackett.DetectEnv(s.jackettInstallDir())
	// Only ICU is installable here. Other problems (an unwritable install
	// directory, no disk space) would not be fixed by a package manager, so say
	// so instead of running one for nothing.
	if rep.HasICU {
		writeJSON(w, true, "系统依赖已满足，无需安装")
		return
	}
	if !rep.IsRoot || rep.PackageManager == "" {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":   false,
			"msg":  "无法自动安装：" + strings.Join(rep.Problems, "；"),
			"log":  []string{},
			"env":  rep,
			"hint": jackett.InstallHint(rep),
		})
		return
	}

	log.Printf("[jackett] installing dependencies (distro=%s pm=%s root=%v)",
		rep.Distro, rep.PackageManager, rep.IsRoot)

	steps, err := jackett.InstallMissingDeps(rep)
	if err != nil {
		log.Printf("[jackett] dependency install failed: %v", err)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":   false,
			"msg":  err.Error(),
			"log":  steps,
			"env":  rep,
			"hint": jackett.InstallHint(rep),
		})
		return
	}

	// Re-check: the install may have succeeded without actually providing the
	// library (a wrong package name, a stale index), and reporting success then
	// would mislead the user.
	after := jackett.DetectEnv(s.jackettInstallDir())
	log.Printf("[jackett] dependencies installed: ICU=%v usable=%v", after.HasICU, after.Supported())
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":     after.Supported(),
		"msg":    dependencyResultMessage(after),
		"log":    steps,
		"env":    after,
		"usable": after.Supported(),
	})
}

// dependencyResultMessage summarises the post-install state in one line.
func dependencyResultMessage(after jackett.EnvReport) string {
	if after.Supported() {
		return "系统依赖安装完成"
	}
	if len(after.Problems) > 0 {
		return "安装命令已执行，但环境仍不满足：" + after.Problems[0]
	}
	return "安装命令已执行，但环境仍不满足"
}

// handleJackettCheckUpdate compares the managed install against the latest
// release.
func (s *Server) handleJackettCheckUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	dir := s.jackettInstallDir()

	st := fetchJackettUpdateStatus(r.Context(), dir)
	log.Printf("[jackett] update check: installed=%q latest=%q hasUpdate=%v err=%q",
		st.Installed, st.Latest, st.HasUpdate, st.Error)

	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok": true,
		"st": st,
	})
}

// handleJackettUpdate replaces the managed install with the latest release.
//
// The running instance is stopped first: replacing files underneath a live
// process leaves it serving from a half-swapped tree. It is not restarted
// automatically so the caller can decide, but the response reports whether it
// was running so the UI can offer to start it again.
func (s *Server) handleJackettUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		writeJSON(w, false, "POST required")
		return
	}
	dir := s.jackettInstallDir()

	if _, err := os.Stat(filepath.Join(dir, "jackett")); err != nil {
		writeJSON(w, false, "尚未安装 Jackett，请先安装")
		return
	}

	wasRunning := jackett.HealthCheck(s.jackettURL()) == nil
	if wasRunning {
		log.Printf("[jackett] stopping before update")
		if err := jackett.Stop(dir); err != nil {
			// Replacing the tree underneath a live process leaves it serving
			// from a half-swapped install. Refuse rather than risk that.
			log.Printf("[jackett] stop before update failed: %v", err)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"ok":          false,
				"msg":         "无法停止正在运行的 Jackett，已取消更新以免文件被替换到运行中的进程下：" + err.Error(),
				"was_running": true,
			})
			return
		}
	}

	res, err := jackett.Update(r.Context(), dir, log.Printf)
	if err != nil {
		log.Printf("[jackett] update failed: %v", err)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":          false,
			"msg":         err.Error(),
			"log":         res.Log,
			"was_running": wasRunning,
		})
		return
	}

	log.Printf("[jackett] updated to %s in %s", res.Version, res.Dir)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":          true,
		"msg":         "Jackett 已更新到 " + res.Version,
		"version":     res.Version,
		"log":         res.Log,
		"was_running": wasRunning,
		"dir":         res.Dir,
	})
}

// handleJackettStart launches an already-installed Jackett instance.
func (s *Server) handleJackettStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		writeJSON(w, false, "POST required")
		return
	}

	dir := s.jackettInstallDir()
	url := s.jackettURL()
	if url == "" {
		url = fmt.Sprintf("http://127.0.0.1:%d", jackett.DefaultPort)
	}
	log.Printf("[jackett] start requested: dir=%s url=%s", dir, url)

	actualURL, err := jackett.Start(r.Context(), dir, url, log.Printf)
	if err != nil {
		log.Printf("[jackett] start failed: %v", err)
		writeJSON(w, false, err.Error())
		return
	}
	// Adopt the endpoint that actually answered; Jackett's effective port comes
	// from its OS-level data folder, not from our install directory.
	if actualURL != url {
		log.Printf("[jackett] started on %s (requested %s), adopting", actualURL, url)
		apiKey := s.jackettAPIKey()
		adminPassword := s.jackettAdminPassword()
		if d := jackett.Discover(); d.Found {
			if d.APIKey != "" {
				apiKey = d.APIKey
			}
			if d.AdminPassword != "" {
				adminPassword = d.AdminPassword
			}
		}
		s.applyJackettSettings(actualURL, apiKey, adminPassword)
	}
	go s.refreshJackettCache()
	writeJSON(w, true, "Jackett 已启动")
}

// AutoDiscoverJackett probes for a local Jackett instance and adopts its
// settings when nothing has been configured yet.
//
// This is what makes a fresh install work out of the box: if Jackett is already
// running (or its config file is present) the connection details are filled in
// automatically. Explicit user settings always win.
func (s *Server) AutoDiscoverJackett() {
	hadURL := strings.TrimSpace(s.jackettURL()) != ""
	hadKey := strings.TrimSpace(s.jackettAPIKey()) != ""

	d := jackett.Discover()
	if !d.Found {
		log.Printf("[jackett] no local instance detected")
		return
	}

	url := s.jackettURL()
	apiKey := s.jackettAPIKey()
	adminPassword := s.jackettAdminPassword()
	changed := false

	// Only fill in what is missing; never overwrite a working configuration.
	if !hadURL && d.URL != "" {
		url = d.URL
		changed = true
	}
	if !hadKey && d.APIKey != "" {
		apiKey = d.APIKey
		changed = true
	}
	if strings.TrimSpace(adminPassword) == "" && d.AdminPassword != "" {
		adminPassword = d.AdminPassword
	}

	if changed {
		s.applyJackettSettings(url, apiKey, adminPassword)
		log.Printf("[jackett] auto-discovered %s (running=%v, config=%s)", url, d.Running, d.ConfigPath)
	} else {
		log.Printf("[jackett] existing configuration kept (discovered %s)", d.URL)
	}

	// Jackett shares this service's cgroup, so stopping or restarting
	// pan-fetcher stops it too — including the restart after a self-update. It
	// is started again here rather than trying to escape the cgroup: systemd's
	// process tracking cannot be opted out of from inside the unit (systemd-run
	// --scope has no way to adopt an existing pid on this systemd version), and
	// being restarted together is harmless as long as it comes back.
	if !d.Running {
		s.startManagedJackettOnBoot()
	}
}

// startManagedJackettOnBoot brings up the managed Jackett when the panel is
// configured to manage it.
//
// Only managed mode is touched: an external instance belongs to the operator, so
// starting one here would be wrong even if it happened to be installed locally.
func (s *Server) startManagedJackettOnBoot() {
	if normalizeJackettMode(s.loadWebSettings().JackettMode) != JackettModeManaged {
		return
	}
	dir := s.jackettInstallDir()
	if _, err := os.Stat(filepath.Join(dir, "jackett")); err != nil {
		// Nothing installed; the panel's install button is the way forward.
		return
	}

	log.Printf("[jackett] managed install is not running, starting it")
	// Detached from startup: bringing Jackett up takes a few seconds, and the
	// panel should not wait for it.
	go func() {
		url := fmt.Sprintf("http://127.0.0.1:%d", jackett.DefaultPort)
		actual, err := jackett.Start(context.Background(), dir, url, log.Printf)
		if err != nil {
			log.Printf("[jackett] auto-start failed: %v", err)
			return
		}
		log.Printf("[jackett] auto-started at %s", actual)
		// The port Jackett really uses may differ from the requested one, so
		// adopt what answered instead of assuming.
		if actual != "" && actual != s.jackettURL() {
			s.applyJackettSettings(actual, s.jackettAPIKey(), s.jackettAdminPassword())
		}
		s.refreshJackettCache()
	}()
}

// databasePathAbs returns the absolute path of the SQLite database file.
//
// It is made absolute so that derived locations (such as the managed Jackett
// install) do not depend on the process working directory, which may change or
// be unset under a service manager.
func (s *Server) databasePathAbs() string {
	dbPath := ""
	if s.agent() != nil {
		dbPath = s.agent().GetSettings().DatabasePath
	}
	if dbPath == "" {
		dbPath = "db.sqlite"
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return dbPath
	}
	return abs
}

// InitDataDir anchors every runtime file to the directory holding dbPath and
// returns that directory.
//
// It must run before anything reads or writes a sidecar file. New() calls it,
// but the login password is loaded even earlier (the password gates every
// handler, so it has to be in place before the server is constructed). That
// ordering bug meant LoadPersistedPassword resolved web-settings.json against
// the process working directory: after a self-update restarted the server with
// its working directory set to the binary's folder, the file was not found and
// the panel silently came back with no password at all.
func InitDataDir(dbPath string) string {
	if strings.TrimSpace(dbPath) == "" {
		dbPath = "db.sqlite"
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		abs = dbPath
	}
	dataDir = filepath.Dir(abs)

	// Re-resolve the package-level paths that were captured at init time.
	dedupCachePath = resolveDataFile("dedup-cache.json")
	rssJsonPath = resolveDataFile("rss.json")
	issuesPath = resolveDataFile("issues.json")
	indexerHealthPath = resolveDataFile("indexer-health.json")
	return dataDir
}

// dataDir is the directory holding all runtime state: the database and the
// sidecar files (web-settings.json, rss.json, dedup-cache.json, ...).
//
// Every runtime file is resolved through here rather than by bare relative
// name. The process working directory is not a stable anchor: self-update
// restarts the server with its working directory set to the binary's folder,
// so relative names silently resolved to a different directory afterwards and
// the settings (including the Jackett connection) appeared to be lost.
func (s *Server) dataDir() string {
	return filepath.Dir(s.databasePathAbs())
}

// dataFile resolves a runtime file name against dataDir.
func (s *Server) dataFile(name string) string {
	return resolveDataFile(name)
}

// resolveDataFile resolves a runtime file name against the data directory
// derived from the configured database path. It exists for the package-level
// helpers (dedup cache, search cache) that have no Server receiver.
func resolveDataFile(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(dataDir, name)
}

// jackettInstallDir is where a Jackett instance installed by pan-fetcher lives:
// a "jackett" folder beside the database, so a single data volume carries both.
func (s *Server) jackettInstallDir() string {
	return jackett.InstallDir(s.dataDir())
}

// jackettInstalled reports whether a built-in Jackett executable exists. The
// settings page uses it to show install or uninstall, never both at once.
func (s *Server) jackettInstalled() bool {
	_, err := os.Stat(filepath.Join(s.jackettInstallDir(), "jackett"))
	return err == nil
}

// applyJackettSettings stores Jackett connection details in memory and persists
// them to web-settings.json.
func (s *Server) applyJackettSettings(url, apiKey, adminPassword string) {
	cleanURL := strings.TrimRight(strings.TrimSpace(url), "/")
	cleanKey := strings.TrimSpace(apiKey)
	cleanAdmin := strings.TrimSpace(adminPassword)
	s.setJackettFields(cleanURL, cleanKey, cleanAdmin)

	ws := s.loadWebSettings()
	ws.JackettURL = cleanURL
	ws.JackettAPIKey = cleanKey
	ws.JackettAdminPassword = cleanAdmin
	s.saveWebSettings(ws)

	jackett.SetProxy(s.proxyHTTP())
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if c, err := r.Cookie("r2c_session"); err == nil {
		webSessMu.Lock()
		delete(webSessions, c.Value)
		webSessMu.Unlock()
	}
	clearSessionCookie(w, r)
	log.Printf("[auth] user logged out")
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	// Read language preference from cookie
	lang := "zh"
	if c, err := r.Cookie("r2c_lang"); err == nil && c.Value == "en" {
		lang = "en"
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ip := clientIP(r)
		if wait, blocked := webLoginLimiter.blocked(ip); blocked {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			w.WriteHeader(http.StatusTooManyRequests)
			msg := "登录尝试过于频繁，请稍后再试。"
			if lang == "en" {
				msg = "Too many login attempts. Please try again later."
			}
			errMsg := `<div class="err">` + msg + `</div>`
			fmt.Fprint(w, loginPage(lang, errMsg))
			return
		}
		pw := sanitizePassword(r.FormValue("password"))
		if verifyPassword(currentWebPassword(), pw) {
			token := newSessionToken()
			createSession(token)
			webLoginLimiter.reset(ip)
			setSessionCookie(w, r, token)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		webLoginLimiter.fail(ip)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		errMsg := `<div class="err">` + tr(lang, "wrong_password_html") + `</div>`
		fmt.Fprint(w, loginPage(lang, errMsg))
		return
	}
	if currentWebPassword() == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if c, err := r.Cookie("r2c_session"); err == nil && validSession(c.Value) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, loginPage(lang, ""))
}

func sanitizePassword(s string) string {
	// Trim spaces, remove control characters, limit to 128 runes.
	s = strings.TrimSpace(s)
	// Strip control characters and null bytes
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= 0x20 && r != 0x7F && b.Len() < 512 {
			b.WriteRune(r)
		}
	}
	out := []rune(b.String())
	if len(out) > 128 {
		out = out[:128]
	}
	return string(out)
}

func loginPage(lang, errHTML string) string {
	title := "🔐 pan-fetcher"
	pageTitle := tr(lang, "login_page_title")
	ph := tr(lang, "login_pw_ph")
	btn := tr(lang, "login_btn")
	htmlLang := "zh-CN"
	if lang == "en" {
		htmlLang = "en"
		htmlLang = "en"
	}
	return `<!doctype html>
<html lang="` + htmlLang + `">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>` + pageTitle + `</title>
<style>
*{box-sizing:border-box}body{margin:0;font-family:-apple-system,sans-serif;background:linear-gradient(180deg,#eef3ff,#f5f7fb);min-height:100vh;display:flex;align-items:center;justify-content:center}
.card{background:#fff;border-radius:18px;padding:32px;width:360px;box-shadow:0 12px 40px rgba(0,0,0,.08)}
h1{text-align:center;margin:0 0 20px;font-size:24px}
input{width:100%;border:1px solid #dce3ec;border-radius:12px;padding:12px;font:inherit;margin-bottom:12px}
button{width:100%;border:0;border-radius:12px;padding:12px;background:#1d4ed8;color:#fff;font:inherit;cursor:pointer;font-size:16px}
.err{color:#b42318;text-align:center;margin-bottom:10px;font-size:14px}
</style></head>
<body><div class="card">
<h1>` + title + `</h1>
` + errHTML + `<form method="post"><input name="password" type="password" placeholder="` + ph + `" maxlength="128" autofocus><button>` + btn + `</button></form>
</div></body></html>`
}

func base64Encode(data []byte) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	n := (len(data) + 2) / 3 * 4
	out := make([]byte, n)
	for i, j := 0, 0; i < len(data); i += 3 {
		chunk := int(data[i]) << 16
		if i+1 < len(data) {
			chunk |= int(data[i+1]) << 8
		}
		if i+2 < len(data) {
			chunk |= int(data[i+2])
		}
		out[j] = alphabet[(chunk>>18)&0x3F]
		out[j+1] = alphabet[(chunk>>12)&0x3F]
		if i+1 < len(data) {
			out[j+2] = alphabet[(chunk>>6)&0x3F]
		} else {
			out[j+2] = '='
		}
		if i+2 < len(data) {
			out[j+3] = alphabet[chunk&0x3F]
		} else {
			out[j+3] = '='
		}
		j += 4
	}
	return string(out)
}

// ---------- helpers ----------

// ---------- subscription management ----------

type subRow struct {
	ID        int
	Name      string
	MediaType string
	Season    int
	Cid       string
	Savepath  string
	Enabled   bool
	Status    string
}

type rssSubRow struct {
	ID             int64
	Site           string
	Name           string
	URL            string
	Filter         string
	Cid            string
	SavePath       string
	Enabled        bool
	CacheCount     int
	IndexerDisplay string
	DedupKey       string
	CreatedAt      string
	LastRunAt      string
}

func (s *Server) handleSubscriptions(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.handleSubsAction(w, r)
		return
	}
	data := s.pageData("", "")
	data.Page = "subs"
	// Load RSS subscriptions from rss.json
	data.RssSubs = s.loadRssSubs()
	if err := dashboardTemplate.Execute(w, data); err != nil {
		log.Printf("[subs] template render error: %v", err)
	}
}

func (s *Server) handleSubsAction(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	action := r.FormValue("action")
	site := r.FormValue("site")
	name := r.FormValue("name")
	id, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("id")), 10, 64)

	if action == "toggle" {
		s.toggleRssSub(id, site, name)
		log.Printf("[subs] toggle #%d %q on %s", id, name, site)
		http.Redirect(w, r, "/subs", http.StatusSeeOther)
		return
	}
	if action == "delete" {
		s.deleteRssSub(id, site, name)
		log.Printf("[subs] delete #%d %q from %s", id, name, site)
		http.Redirect(w, r, "/subs", http.StatusSeeOther)
		return
	}
	if action == "edit" {
		cid := strings.TrimSpace(r.FormValue("cid"))
		savepath := strings.TrimSpace(r.FormValue("savepath"))
		filter := strings.TrimSpace(r.FormValue("filter"))
		s.updateRssSub(id, site, name, cid, savepath, filter)
		log.Printf("[subs] edit #%d %q on %s (cid=%s, savepath=%q, filter=%q)", id, name, site, cid, savepath, filter)
		http.Redirect(w, r, "/subs", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/subs", http.StatusSeeOther)
}

func (s *Server) loadRssSubs() []rssSubRow {
	feeds := s.readRssFeeds()
	ws := s.loadWebSettings()
	var rows []rssSubRow
	for site, entries := range feeds {
		for _, e := range entries {
			rows = append(rows, rssSubRow{
				ID:   e.ID,
				Site: site, Name: e.Name, URL: e.URL,
				// The keyword lives in the URL; fall back to the legacy field.
				Filter:         effectiveFilter(e.URL, e.Filter),
				Cid:            e.Cid,
				SavePath:       e.SavePath,
				Enabled:        e.Enabled,
				CacheCount:     globalDedup.SubCount(e.runKey()),
				IndexerDisplay: parseIndexerFromRSSURL(e.URL),
				DedupKey:       e.runKey(),
				CreatedAt:      formatSubscriptionTime(e.CreatedAt, ws.Timezone),
				LastRunAt:      formatSubscriptionTime(e.LastRunAt, ws.Timezone),
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

// parseIndexerFromRSSURL extracts indexer names from an RSS URL's indexers parameter.
func parseIndexerFromRSSURL(rssURL string) string {
	u, err := url.Parse(rssURL)
	if err != nil {
		return ""
	}
	raw := u.Query().Get("indexers")
	if raw == "" {
		return "全部"
	}
	parts := strings.Split(raw, ",")
	for i, p := range parts {
		// Strip jackett: prefix for display
		parts[i] = strings.TrimPrefix(strings.TrimSpace(p), "jackett:")
	}
	return strings.Join(parts, ", ")
}

// readRssFeedsErr reads the subscription file and reports why it failed.
//
// The difference matters to the scheduler: a missing file on first run is normal,
// but an unreadable or corrupt one is a fault that should be logged as such
// rather than reported as "no subscriptions".
func (s *Server) readRssFeedsErr() (map[string][]rssFeedEntry, error) {
	rssFeedsMu.Lock()
	defer rssFeedsMu.Unlock()
	feeds, changed, err := loadRssFeedsLocked()
	if err != nil {
		return feeds, err
	}
	if changed {
		if err := saveRssFeedsLocked(feeds); err != nil {
			log.Printf("[subs] persist migrated subscriptions: %v", err)
		}
	}
	return feeds, nil
}

func (s *Server) readRssFeeds() map[string][]rssFeedEntry {
	feeds, err := s.readRssFeedsErr()
	if err != nil {
		log.Printf("[subs] %v", err)
	}
	return feeds
}

func (s *Server) writeRssFeeds(feeds map[string][]rssFeedEntry) {
	rssFeedsMu.Lock()
	defer rssFeedsMu.Unlock()
	if err := saveRssFeedsLocked(feeds); err != nil {
		log.Printf("[subs] save subscriptions: %v", err)
	}
}

func (s *Server) toggleRssSub(id int64, site, name string) {
	rssFeedsMu.Lock()
	defer rssFeedsMu.Unlock()
	feeds, changed, err := loadRssFeedsLocked()
	if err != nil {
		log.Printf("[subs] toggle: %v", err)
		return
	}
	if targetSite, idx, ok := findRssSubEntry(feeds, id, site, name); ok {
		feeds[targetSite][idx].Enabled = !feeds[targetSite][idx].Enabled
		changed = true
	}
	if changed {
		if err := saveRssFeedsLocked(feeds); err != nil {
			log.Printf("[subs] toggle save: %v", err)
		}
	}
}

func (s *Server) deleteRssSub(id int64, site, name string) {
	rssFeedsMu.Lock()
	feeds, changed, err := loadRssFeedsLocked()
	if err != nil {
		rssFeedsMu.Unlock()
		log.Printf("[subs] delete: %v", err)
		return
	}
	removedKey := ""
	if targetSite, idx, ok := findRssSubEntry(feeds, id, site, name); ok {
		removedKey = feeds[targetSite][idx].runKey()
		entries := feeds[targetSite]
		entries = append(entries[:idx], entries[idx+1:]...)
		if len(entries) == 0 {
			delete(feeds, targetSite)
		} else {
			feeds[targetSite] = entries
		}
		changed = true
	}
	if changed {
		if err := saveRssFeedsLocked(feeds); err != nil {
			log.Printf("[subs] delete save: %v", err)
		}
	}
	rssFeedsMu.Unlock()
	if removedKey != "" {
		// Clean up only this subscription's dedup bucket, not every subscription
		// that shares its display name.
		globalDedup.ClearSub(removedKey)
	}
}

// updateRssSub applies edits from the subscription edit form.
//
// The edit form is a complete-edit form: it always submits cid, savepath and
// filter together, so an empty value means "the user cleared this field" rather
// than "leave it unchanged". Assigning unconditionally is therefore required —
// guarding each field with `!= ""` made filter (and savepath) impossible to
// clear once set.
//
// The filter is written into the URL's keyword parameter as well as the field,
// because that is where ProcessRSSFeed reads it from. Updating only the field
// would leave the old keyword in the URL still winning, so the edit would
// appear to save and then have no effect.
func (s *Server) updateRssSub(id int64, site, name, cid, savepath, filter string) {
	rssFeedsMu.Lock()
	defer rssFeedsMu.Unlock()
	feeds, changed, err := loadRssFeedsLocked()
	if err != nil {
		log.Printf("[subs] edit: %v", err)
		return
	}
	if targetSite, idx, ok := findRssSubEntry(feeds, id, site, name); ok {
		e := &feeds[targetSite][idx]
		e.Cid = cid
		e.SavePath = savepath
		e.Filter = filter
		e.URL = setURLKeyword(e.URL, filter)
		changed = true
	}
	if changed {
		if err := saveRssFeedsLocked(feeds); err != nil {
			log.Printf("[subs] edit save: %v", err)
		}
	}
}

func (s *Server) handleSubsRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.agent() == nil {
		s.renderMsg(w, "", "err_not_logged_in_subs")
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var (
		rssURL   string
		cid      string
		savepath string
		filter   string
		subKey   string
	)
	if rawID := strings.TrimSpace(r.FormValue("sub_id")); rawID != "" {
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id <= 0 {
			s.renderMsg(w, "", "err_sub_not_found")
			return
		}
		feeds, err := s.readRssFeedsErr()
		if err != nil {
			s.renderResult(w, "", err.Error())
			return
		}
		targetSite, idx, ok := findRssSubEntry(feeds, id, "", "")
		if !ok {
			s.renderMsg(w, "", "err_sub_not_found")
			return
		}
		e := feeds[targetSite][idx]
		// Resolve everything from the stored entry: the id is the identity, so
		// two subscriptions with the same name can never run each other's feed.
		rssURL = strings.TrimSpace(e.URL)
		cid = strings.TrimSpace(e.Cid)
		savepath = strings.TrimSpace(e.SavePath)
		filter = effectiveFilter(e.URL, e.Filter)
		subKey = e.runKey()
	} else {
		// Compatibility path for older pages/tests that do not send an id.
		rssURL = strings.TrimSpace(r.FormValue("rss_url"))
		cid = strings.TrimSpace(r.FormValue("cid"))
		savepath = strings.TrimSpace(r.FormValue("savepath"))
		filter = strings.TrimSpace(r.FormValue("filter"))
		subKey = strings.TrimSpace(r.FormValue("sub_key"))
		if subKey == "" {
			subKey = strings.TrimSpace(r.FormValue("sub_name"))
		}
	}
	if rssURL == "" {
		s.renderMsg(w, "", "err_rss_empty")
		return
	}
	if !strings.HasPrefix(rssURL, "/") {
		if err := netguard.ValidateHTTPURL(rssURL); err != nil {
			s.renderResult(w, "", "invalid RSS URL: "+err.Error())
			return
		}
	}
	// Resolve relative URLs to absolute for local RSS endpoints
	if strings.HasPrefix(rssURL, "/") {
		rssURL = fmt.Sprintf("http://127.0.0.1:%d%s", s.Port, rssURL)
	}
	if subKey == "" {
		subKey = rssURL
	}
	// Merge the filter field into the URL. ProcessRSSFeed only reads the keyword
	// parameter from the URL, so passing filter separately would silently drop it.
	// subKey is derived above, keeping dedup cache keys stable across filter edits.
	// runSubscription owns the keyword merge, the dedup accounting and the
	// notification, so this path and the scheduler behave identically. subKey is
	// derived above, keeping dedup cache keys stable across filter edits.
	go func() {
		newItems, err := s.runSubscription(subKey, rssURL, cid, savepath, filter)
		if err != nil {
			log.Printf("[subs] run failed: %s: %v", subKey, err)
			return
		}
		log.Printf("[subs] run completed: %s, new=%d", subKey, newItems)
	}()
	log.Printf("[subs] run triggered: %s (filter=%q)", subKey, filter)
	if r.Header.Get("X-Requested-With") == "XMLHttpRequest" {
		w.Header().Set("Content-Type", "application/json")
		lang := s.langFromAgent()
		// rssURL is user-supplied and may contain quotes; encode it properly.
		json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":  true,
			"msg": trf(lang, "subs_processing_fmt", rssURL),
		})
		return
	}
	http.Redirect(w, r, "/subs", http.StatusSeeOther)
}

// handleSubsToggleAll enables or disables all RSS subscriptions.
func (s *Server) handleSubsToggleAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	enabled := r.FormValue("enabled") == "1"
	rssFeedsMu.Lock()
	feeds, _, err := loadRssFeedsLocked()
	if err == nil {
		for site, entries := range feeds {
			for i := range entries {
				entries[i].Enabled = enabled
			}
			feeds[site] = entries
		}
		if err := saveRssFeedsLocked(feeds); err != nil {
			log.Printf("[subs] toggle all save: %v", err)
		}
	} else {
		log.Printf("[subs] toggle all: %v", err)
	}
	rssFeedsMu.Unlock()
	lang := s.langFromAgent()
	msg := tr(lang, "disable_all")
	if enabled {
		msg = tr(lang, "enable_all")
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":  true,
		"msg": msg + " " + tr(lang, "settings_saved"),
	})
}

// handleDedupClearAll clears the entire deduplication cache.
func (s *Server) handleDedupClearAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	for _, subKey := range globalDedup.SubKeys() {
		globalDedup.ClearSub(subKey)
	}
	log.Printf("[dedup] cleared all cache")
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"ok":true,"msg":"%s"}`, tr(s.langFromAgent(), "clear_all_cache"))
}

func (s *Server) handleSubsDirs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.agent() == nil {
		fmt.Fprintf(w, `{"ok":false,"msg":"%s"}`, tr(s.langFromAgent(), "not_logged_in_json"))
		return
	}
	parentID := r.URL.Query().Get("pid")
	if parentID == "" {
		parentID = "0"
	}
	entries, err := s.agent().ListDir(parentID)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "msg": err.Error()})
		return
	}
	// Get actual parent of this directory for ".." navigation
	actualParent := "0"
	if parentID != "0" {
		if e, err := s.getEntryCached(parentID); err == nil {
			actualParent = e.ParentID
		}
	}
	type dirEntry struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var dirs []dirEntry
	for _, e := range entries {
		if e.IsDir {
			dirs = append(dirs, dirEntry{ID: e.ID, Name: e.Name})
		}
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"ok":      true,
		"parent":  actualParent,
		"entries": dirs,
	})
}

// ---------- helpers (continued) ----------

func (s *Server) renderResult(w http.ResponseWriter, message, errMsg string) {
	if err := dashboardTemplate.Execute(w, s.pageData(message, errMsg)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// langFromAgent returns the user's language preference, defaults to "zh".
func (s *Server) langFromAgent() string {
	if s.agent() != nil {
		if st := s.agent().GetSettings(); st.Lang != "" {
			return st.Lang
		}
	}
	return "zh"
}

// renderMsg renders a translated message/error through the template.
func (s *Server) renderMsg(w http.ResponseWriter, msgKey, errKey string) {
	lang := s.langFromAgent()
	s.renderResult(w, tr(lang, msgKey), tr(lang, errKey))
}

// renderMsgf renders a translated formatted message through the template.
func (s *Server) renderMsgf(w http.ResponseWriter, msgKey string, args ...interface{}) {
	lang := s.langFromAgent()
	s.renderResult(w, trf(lang, msgKey, args...), "")
}

func (s *Server) pageData(message, errMsg string) dashboardData {
	return s.pageDataWithCache("", message, errMsg)
}

func (s *Server) pageDataWithCache(page, message, errMsg string) dashboardData {
	// Language resolution, in order of authority:
	//
	//   1. the agent's setting, which is what the logged-in panel uses;
	//   2. web-settings.json, which is what /api/lang writes;
	//   3. Chinese.
	//
	// The web-settings fallback matters because the agent is nil until 115 is
	// logged in. Without it, switching to English on a fresh install did nothing
	// until a 115 login happened — the cookie and the stored preference were
	// both set, but the page kept rendering Chinese.
	lang := "zh"
	if s.agent() != nil {
		if st := s.agent().GetSettings(); st.Lang != "" {
			lang = st.Lang
		}
	}
	ws := s.loadWebSettings()
	if ws.Lang != "" && (s.agent() == nil || s.agent().GetSettings().Lang == "") {
		lang = ws.Lang
	}
	if lang != "zh" && lang != "en" {
		lang = "zh"
	}
	data := dashboardData{
		Message: message,
		Error:   errMsg,
		Lang:    lang,
		T:       langMap(lang),
	}
	data.PageSize = ws.PageSize
	if data.PageSize <= 0 {
		data.PageSize = 50
	}
	if s.agent() != nil {
		if s.isAgentLoggedIn(s.agent()) {
			data.LoggedIn = true
		}
		// 115 cookies are deliberately not rendered into page HTML. The settings
		// page offers a write-only field so the operator can replace them.

		// Only load full task list for the tasks page; dashboard just needs count
		if page == "tasks" {
			tasks, err := s.agent().ListTasks()
			if err == nil {
				data.TaskCount = len(tasks)
				data.Tasks = make([]taskRow, 0, len(tasks))
				for _, t := range tasks {
					row := taskRow{
						InfoHash: t.InfoHash,
						Name:     displayName(t),
						Size:     formatSize(t.Size),
						Percent:  t.Percent,
						URL:      t.URL,
					}
					switch {
					case t.Status == 2:
						row.Status = "done"
						row.RowClass = "row-done"
					case t.Status == -1:
						row.Status = "failed"
						row.RowClass = "row-failed"
					case t.Status == 1:
						row.Status = "downloading"
						row.RowClass = "row-running"
					default:
						row.Status = "waiting"
					}
					data.Tasks = append(data.Tasks, row)
				}
			}
		}
	}
	return data
}

func displayName(t p115pkg.TaskItem) string {
	if t.Name != "" && t.Name != t.InfoHash {
		return t.Name
	}
	if len(t.InfoHash) > 14 {
		return t.InfoHash[:14] + "…"
	}
	return t.InfoHash
}

func formatSize(bytes int64) string {
	switch {
	case bytes <= 0:
		return "-"
	case bytes < 1024:
		return strconv.FormatInt(bytes, 10) + "B"
	case bytes < 1024*1024:
		return strconv.FormatFloat(float64(bytes)/1024, 'f', 1, 64) + "KB"
	case bytes < 1024*1024*1024:
		return strconv.FormatFloat(float64(bytes)/(1024*1024), 'f', 1, 64) + "MB"
	default:
		return strconv.FormatFloat(float64(bytes)/(1024*1024*1024), 'f', 2, 64) + "GB"
	}
}

func formatJackettDate(s string) string {
	if t, ok := parseJackettDate(s); ok {
		return t.Format("2006-01-02 15:04")
	}
	if len(s) > 10 {
		return s[5:16]
	}
	return s
}

// parseJackettDate parses the two RFC 1123 variants Torznab feeds emit. The
// former format list also carried "Mon, 02 Jan 2006 15:04:05 -0700", which is
// byte-for-byte identical to RFC1123Z and was only ever tried a second time.
func parseJackettDate(s string) (time.Time, bool) {
	for _, layout := range jackettDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

var jackettDateLayouts = [...]string{time.RFC1123Z, time.RFC1123}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		m := int(d.Minutes())
		s := int(d.Seconds()) % 60
		return fmt.Sprintf("%dm%ds", m, s)
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh%dm", h, m)
	}
	days := h / 24
	h = h % 24
	return fmt.Sprintf("%dd%dh", days, h)
}

func decodeOfflineTask(r *http.Request) (OfflineTask, error) {
	var task OfflineTask
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&task); err != nil {
			return task, err
		}
	} else {
		if err := r.ParseForm(); err != nil {
			return task, err
		}
		task.Tasks = parseTasks(strings.TrimSpace(r.FormValue("tasks")))
		if len(task.Tasks) == 0 {
			task.Tasks = parseTasks(strings.TrimSpace(r.FormValue("task")))
		}
		task.Cid = strings.TrimSpace(r.FormValue("cid"))
		task.SavePath = strings.TrimSpace(r.FormValue("savepath"))
	}
	if len(task.Tasks) == 0 {
		return task, fmt.Errorf("tasks is empty")
	}
	return task, nil
}

func parseTasks(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == ',' || r == ';'
	})
	tasks := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			tasks = append(tasks, part)
		}
	}
	return tasks
}

func (s *Server) StartServer() {
	ctx, cancel := context.WithCancel(context.Background())

	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-c
		fmt.Printf("%s received.\n", sig.String())
		if err := s.Shutdown(ctx); err != nil {
			fmt.Printf("failed to shutdown server, error: %+v\n", err)
		}
		cancel()
	}()

	if err := s.Start(ctx); err != nil {
		if err != http.ErrServerClosed {
			fmt.Printf("failed to start server, error: %+v\n", err)
			cancel()
		}
	}

	<-ctx.Done()
}
