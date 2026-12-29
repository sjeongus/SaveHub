// Package engine implements ingestion, snapshotting, conflict detection,
// promotion and fan-out. All mutating operations are serialized by Engine.mu,
// which keeps the logic simple and SQLite-friendly.
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/fsnotify/fsnotify"

	"savehub/internal/adapter"
	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/syncthing"
	"savehub/internal/vault"
)

// Engine is the SaveHub core.
type Engine struct {
	cfg   config.Config
	store *db.Store
	vault *vault.Vault
	st    *syncthing.Client // nil disables scan hints
	log   *slog.Logger

	mu sync.Mutex // serializes ingest / push / resolve / rollback

	cacheMu    sync.RWMutex
	devices    map[string]db.Device
	byFolder   map[string]folderRef   // syncthing folder id -> device + sub-path
	devFolders map[string][]folderRef // device -> its folders, longest sub-path first
	matchers   map[string]*adapter.Matcher
	statCache  map[string]fileStat // device|rel -> last processed stat

	q *queue

	onUnmatched atomic.Pointer[func(device string)]

	watchMu       sync.Mutex
	watcher       *fsnotify.Watcher
	watched       map[string]bool
	missingLogged map[string]bool

	// Ready decides whether SaveHub may write into a device folder right now
	// (see syncthing.Client.Readiness). nil means always ready (CLI/tests).
	Ready func(ctx context.Context, d db.Device, folderID string) (bool, string)

	readyMu    sync.Mutex
	readyCache map[string]readyEntry
	deferred   map[string]string // device -> why pushes are waiting
	disabled   map[string]string // device -> why it is excluded from routing
}

// folderRef is one Syncthing folder of a device.
type folderRef struct {
	device, folderID, sub string
}

type readyEntry struct {
	ok     bool
	reason string
	at     time.Time
}

type fileStat struct {
	size  int64
	mtime int64
}

// New builds an engine. Call Reload before use.
func New(cfg config.Config, store *db.Store, st *syncthing.Client, log *slog.Logger) *Engine {
	e := &Engine{
		cfg:        cfg,
		store:      store,
		vault:      &vault.Vault{Root: cfg.HistoryDir()},
		st:         st,
		log:        log,
		statCache:  map[string]fileStat{},
		readyCache: map[string]readyEntry{},
		deferred:   map[string]string{},
		disabled:   map[string]string{},
	}
	e.q = newQueue(cfg.Debounce, e.stable)
	if st != nil {
		e.Ready = func(ctx context.Context, d db.Device, folderID string) (bool, string) {
			if d.IsShared() {
				return st.ReadinessShared(ctx, folderID) // members may be offline; that is normal
			}
			return st.Readiness(ctx, folderID)
		}
	}
	return e
}

// ready reports (cached for 10s) whether SaveHub may write rel into device d
// now, by checking the Syncthing folder that contains rel.
func (e *Engine) ready(ctx context.Context, d db.Device, rel string) (bool, string) {
	if e.Ready == nil {
		return true, ""
	}
	if e.store != nil && db.IsCompanionDirectSync(ctx, e.store.DB, d.ID) {
		return true, ""
	}
	f, ok := e.folderFor(d.ID, rel)
	if !ok {
		if len(e.foldersOf(d.ID)) == 0 {
			return false, "device has no Syncthing folder registered, so SaveHub cannot confirm it is in sync"
		}
		return false, fmt.Sprintf("%s is not inside any of the device's registered Syncthing folders", rel)
	}
	key := d.ID + "|" + f.folderID
	e.readyMu.Lock()
	if c, ok := e.readyCache[key]; ok && time.Since(c.at) < 10*time.Second {
		e.readyMu.Unlock()
		return c.ok, c.reason
	}
	e.readyMu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ok, reason := e.Ready(cctx, d, f.folderID)
	if !ok {
		reason = fmt.Sprintf("folder %s: %s", f.folderID, reason)
	}
	e.readyMu.Lock()
	e.readyCache[key] = readyEntry{ok, reason, time.Now()}
	e.readyMu.Unlock()
	return ok, reason
}

func (e *Engine) foldersOf(device string) []folderRef {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	return e.devFolders[device]
}

// folderFor returns the device folder containing rel (longest sub-path wins).
func (e *Engine) folderFor(device, rel string) (folderRef, bool) {
	for _, f := range e.foldersOf(device) {
		if f.sub == "" || rel == f.sub || strings.HasPrefix(rel, f.sub+"/") {
			return f, true
		}
	}
	return folderRef{}, false
}

func (e *Engine) deferPush(device, reason string) {
	e.readyMu.Lock()
	defer e.readyMu.Unlock()
	if e.deferred[device] != reason {
		e.log.Warn("pushes to device deferred until its Syncthing folder is in sync", "device", device, "reason", reason)
	}
	e.deferred[device] = reason
}

// InvalidateReady forgets cached readiness (e.g. on a Syncthing state change).
// Passing an empty device clears all cached entries.
func (e *Engine) InvalidateReady(device string) {
	e.readyMu.Lock()
	defer e.readyMu.Unlock()
	for k := range e.readyCache {
		if device == "" || strings.HasPrefix(k, device+"|") {
			delete(e.readyCache, k)
		}
	}
}

// Deferred lists devices whose pushes are waiting, with the reason.
func (e *Engine) Deferred() map[string]string {
	e.readyMu.Lock()
	defer e.readyMu.Unlock()
	out := map[string]string{}
	for k, v := range e.deferred {
		out[k] = v
	}
	return out
}

// Disabled lists devices excluded from routing (overlapping folders), with the reason.
func (e *Engine) Disabled() map[string]string {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	out := map[string]string{}
	for k, v := range e.disabled {
		out[k] = v
	}
	return out
}

// RootOverlaps finds devices whose folders are identical or nested inside each
// other. Such a pair would make SaveHub's pushes into one device show up as
// incoming changes from another (and usually means an old shared Syncthing
// folder was registered as a device). Returns device -> reason.
func RootOverlaps(devicesDir string, devs []db.Device) map[string]string {
	out := map[string]string{}
	roots := make([]string, len(devs))
	for i, d := range devs {
		roots[i] = filepath.Clean(ResolveRoot(devicesDir, d))
	}
	for i := range devs {
		for j := range devs {
			if i == j {
				continue
			}
			if roots[i] == roots[j] {
				out[devs[i].ID] = fmt.Sprintf("folder %s is the same as device %s", roots[i], devs[j].ID)
			} else if rel, err := filepath.Rel(roots[j], roots[i]); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				out[devs[i].ID] = fmt.Sprintf("folder %s is inside device %s's folder", roots[i], devs[j].ID)
				out[devs[j].ID] = fmt.Sprintf("folder %s contains device %s's folder", roots[j], devs[i].ID)
			}
		}
	}
	return out
}

// OnUnmatched sets the function told about a device whose save matched no known
// folder or game. It runs with the engine locked, so it must not block.
func (e *Engine) OnUnmatched(fn func(device string)) { e.onUnmatched.Store(&fn) }

// Vault exposes the history store (read-only use by the API).
func (e *Engine) Vault() *vault.Vault { return e.vault }

// Store exposes the database.
func (e *Engine) Store() *db.Store { return e.store }

// Config exposes the configuration.
func (e *Engine) Config() config.Config { return e.cfg }

// Reload refreshes cached devices and compiled adapter matchers.
func (e *Engine) Reload(ctx context.Context) error {
	devs, err := db.ListDevices(ctx, e.store.DB)
	if err != nil {
		return err
	}
	ads, err := db.ListAdapters(ctx, e.store.DB)
	if err != nil {
		return err
	}
	byDev := map[string][]db.Adapter{}
	for _, a := range ads {
		byDev[a.DeviceID] = append(byDev[a.DeviceID], a)
	}
	devices := map[string]db.Device{}
	byFolder := map[string]folderRef{}
	devFolders := map[string][]folderRef{}
	matchers := map[string]*adapter.Matcher{}
	disabled := RootOverlaps(e.cfg.DevicesDir, devs)
	for _, d := range devs {
		if why, bad := disabled[d.ID]; bad {
			e.log.Error("device excluded from routing: overlapping folders", "device", d.ID, "reason", why)
			continue
		}
		devices[d.ID] = d
		for _, f := range d.Folders {
			r := folderRef{device: d.ID, folderID: f.FolderID, sub: f.SubPath}
			byFolder[f.FolderID] = r
			devFolders[d.ID] = append(devFolders[d.ID], r)
		}
		sort.Slice(devFolders[d.ID], func(i, j int) bool { return len(devFolders[d.ID][i].sub) > len(devFolders[d.ID][j].sub) })
		m := adapter.NewMatcher(byDev[d.ID])
		for _, err := range m.Errors {
			e.log.Warn("adapter template error", "device", d.ID, "err", err)
		}
		matchers[d.ID] = m
	}
	e.cacheMu.Lock()
	e.devices, e.byFolder, e.devFolders, e.matchers, e.disabled = devices, byFolder, devFolders, matchers, disabled
	e.cacheMu.Unlock()
	return nil
}

func (e *Engine) device(id string) (db.Device, *adapter.Matcher, bool) {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	d, ok := e.devices[id]
	return d, e.matchers[id], ok
}

func (e *Engine) deviceIDs() []string {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	var ids []string
	for id := range e.devices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// DeviceForFolder maps a Syncthing folder ID to its device and the folder's
// sub-path inside the device root.
func (e *Engine) DeviceForFolder(folderID string) (string, string, bool) {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	f, ok := e.byFolder[folderID]
	return f.device, f.sub, ok
}

// DeviceRoot returns the absolute root folder of a device.
func (e *Engine) DeviceRoot(d db.Device) string {
	return ResolveRoot(e.cfg.DevicesDir, d)
}

// ResolveRoot returns d.RootPath if absolute, else DEVICES_DIR/root_path.
func ResolveRoot(devicesDir string, d db.Device) string {
	r := d.RootPath
	if r == "" {
		r = d.ID
	}
	if filepath.IsAbs(r) || strings.HasPrefix(r, "/") {
		return filepath.FromSlash(r)
	}
	return filepath.Join(devicesDir, filepath.FromSlash(r))
}

// DeviceRelFromAbs converts an absolute path into (device, rel) if it lies under a device root.
func (e *Engine) DeviceRelFromAbs(abs string) (string, string, bool) {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	abs = filepath.Clean(abs)
	best, bestRel := "", ""
	bestLen := -1
	for id, d := range e.devices {
		root := filepath.Clean(ResolveRoot(e.cfg.DevicesDir, d))
		rel, err := filepath.Rel(root, abs)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		if len(root) > bestLen {
			best, bestRel, bestLen = id, filepath.ToSlash(rel), len(root)
		}
	}
	return best, bestRel, best != ""
}

func cacheKey(device, rel string) string { return device + "|" + rel }

func (e *Engine) statChanged(device, rel string, st os.FileInfo) bool {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	c, ok := e.statCache[cacheKey(device, rel)]
	return !ok || c.size != st.Size() || c.mtime != st.ModTime().UnixNano()
}

func (e *Engine) remember(device, rel string, st os.FileInfo) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	if st == nil {
		delete(e.statCache, cacheKey(device, rel))
		return
	}
	e.statCache[cacheKey(device, rel)] = fileStat{st.Size(), st.ModTime().UnixNano()}
}

func (e *Engine) rememberPath(device, rel string) {
	d, _, ok := e.device(device)
	if !ok {
		return
	}
	if st, err := os.Stat(filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel))); err == nil {
		e.remember(device, rel, st)
	}
}

// ---------- queue / workers ----------

// Enqueue schedules a device-relative path for debounced ingestion.
// Thumbnail paths are folded onto their paired state file.
func (e *Engine) Enqueue(device, rel string) {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
	if adapter.IsIgnored(rel) {
		// A finished Syncthing temp file means the real file is about to land;
		// the real file's own event will enqueue it.
		return
	}
	_, m, ok := e.device(device)
	if !ok {
		return
	}
	if mt, ok := m.Match(rel); ok && mt.Kind == adapter.KindThumb && !mt.ConflictCopy {
		if srel, err := mt.StateRel(); err == nil {
			rel = srel
		}
	}
	e.q.add(device, rel)
}

// Run processes the queue until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	retry := time.NewTicker(30 * time.Second)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retry.C:
			e.RefreshWatches()
			if len(e.Deferred()) > 0 {
				e.readyMu.Lock()
				e.readyCache = map[string]readyEntry{}
				e.readyMu.Unlock()
				if err := e.ReconcileAll(ctx); err != nil {
					e.log.Error("deferred push retry", "err", err)
				}
			}
		case <-t.C:
			for _, it := range e.q.ready(time.Now()) {
				e.ProcessPath(ctx, it.device, it.rel)
			}
		}
	}
}

// QueueLen reports how many paths are waiting for debounce.
func (e *Engine) QueueLen() int { return e.q.Len() }

// Result is the outcome of ingesting one path.
type Result struct {
	Device  string  `json:"device"`
	Path    string  `json:"path"`
	Outcome Outcome `json:"outcome"`
}

// Drain processes the queue until it is empty, ignoring debounce (CLI, simulate, tests).
func (e *Engine) Drain(ctx context.Context) []Result {
	var out []Result
	for round := 0; round < 50; round++ {
		items := e.q.all()
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			out = append(out, Result{it.device, it.rel, e.ProcessPath(ctx, it.device, it.rel)})
		}
	}
	return out
}

// stable re-stats the file: returns (size, mtime, tmpSiblingPresent, exists).
func (e *Engine) stable(device, rel string) (int64, int64, bool, bool) {
	d, _, ok := e.device(device)
	if !ok {
		return 0, 0, false, false
	}
	abs := filepath.Join(e.DeviceRoot(d), filepath.FromSlash(rel))
	st, err := os.Stat(abs)
	if err != nil {
		return 0, 0, hasTmpSibling(abs), false
	}
	return st.Size(), st.ModTime().UnixNano(), hasTmpSibling(abs), true
}

// hasTmpSibling reports an in-progress Syncthing transfer of the same file.
func hasTmpSibling(abs string) bool {
	dir, base := filepath.Split(abs)
	for _, p := range []string{".syncthing." + base + ".tmp", "~syncthing~" + base + ".tmp"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			return true
		}
	}
	return false
}

// RescanDevice walks a device folder and enqueues changed files (all files if force).
func (e *Engine) RescanDevice(device string, force bool) (int, error) {
	d, m, ok := e.device(device)
	if !ok {
		return 0, fmt.Errorf("unknown device %q", device)
	}
	root := e.DeviceRoot(d)
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return 0, nil // Syncthing has not created the folder yet
	}
	n := 0
	err := filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if de.IsDir() {
			if rel != "." && adapter.IsIgnored(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if adapter.IsIgnored(rel) {
			return nil
		}
		if _, ok := m.Match(rel); !ok {
			return nil
		}
		st, err := de.Info()
		if err != nil {
			return nil
		}
		if force || e.statChanged(device, rel, st) {
			e.Enqueue(device, rel)
			n++
		}
		return nil
	})
	return n, err
}

// RescanAll rescans every device.
func (e *Engine) RescanAll(force bool) {
	for _, id := range e.deviceIDs() {
		if n, err := e.RescanDevice(id, force); err != nil {
			e.log.Warn("rescan failed", "device", id, "err", err)
		} else if n > 0 {
			e.log.Info("rescan queued files", "device", id, "count", n)
		}
	}
}

// ---------- game ids ----------

// Slug converts a stem into an id segment: lowercase ASCII alnum and underscores.
func Slug(s string) string {
	var b strings.Builder
	us := false
	for _, r := range strings.ToLower(s) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			us = false
		} else if !us && b.Len() > 0 {
			b.WriteByte('_')
			us = true
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if out == "" {
		out = "game"
	}
	return out
}

// NewGameID returns a free id "<system>/<slug>[_N]".
func NewGameID(ctx context.Context, q db.DBTX, systemID, stem string) (string, error) {
	base := systemID + "/" + Slug(stem)
	id := base
	for i := 2; ; i++ {
		exists, err := db.GameIDExists(ctx, q, id)
		if err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
		id = fmt.Sprintf("%s_%d", base, i)
	}
}

// gameDir is the history directory segment for a game id ("gba/foo" -> "foo").
func gameDir(gameID string) string {
	if i := strings.IndexByte(gameID, '/'); i >= 0 {
		return gameID[i+1:]
	}
	return gameID
}
