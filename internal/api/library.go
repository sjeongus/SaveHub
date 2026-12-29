package api

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/db"
	"savehub/internal/discover"
	"savehub/internal/engine"
)

// librarian builds the library from saves devices send: when a device has
// saves SaveHub doesn't know, it waits for the stream to calm down and then
// registers what it can (see discover.Import).
type librarian struct {
	s    *Server
	calm time.Duration // quiet time before importing
	max  time.Duration // but never wait longer than this

	mu      sync.Mutex
	waiting map[string]*time.Timer
	since   map[string]time.Time

	run sync.Mutex // one import at a time
}

func newLibrarian(s *Server) *librarian {
	return &librarian{s: s, calm: 2 * time.Second, max: 10 * time.Second, waiting: map[string]*time.Timer{}, since: map[string]time.Time{}}
}

// kick schedules an import for a device. Never blocks.
func (l *librarian) kick(device string) {
	if l.s.e.Config().DryRun {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if t := l.waiting[device]; t != nil {
		if time.Since(l.since[device]) < l.max {
			t.Reset(l.calm)
		}
		return
	}
	l.since[device] = time.Now()
	l.waiting[device] = time.AfterFunc(l.calm, func() {
		l.mu.Lock()
		delete(l.waiting, device)
		delete(l.since, device)
		l.mu.Unlock()
		l.importDevice(ctxBackground(), device)
	})
}

// kickStuck schedules every device that has saves without a game, other than
// skip: at startup, and when newly registered games may settle more of them.
func (l *librarian) kickStuck(ctx context.Context, skip string) {
	un, err := db.ListUnmatched(ctx, l.s.e.Store().DB)
	if err != nil {
		return
	}
	seen := map[string]bool{skip: true}
	for _, u := range un {
		if !seen[u.DeviceID] {
			seen[u.DeviceID] = true
			l.kick(u.DeviceID)
		}
	}
}

func (l *librarian) importDevice(ctx context.Context, device string) {
	l.run.Lock()
	defer l.run.Unlock()
	e := l.s.e
	changed, err := discover.Import(ctx, e.Store(), e.Config().DevicesDir, device)
	if err != nil {
		l.s.log.Warn("add new saves to the library", "device", device, "err", err)
	}
	if !changed {
		return // nothing new: don't scan again, or unknown files would loop forever
	}
	l.s.log.Info("added new saves to the library", "device", device)
	if err := e.Reload(ctx); err != nil {
		l.s.log.Error("reload", "err", err)
		return
	}
	e.RefreshWatches()
	l.s.connectCompanion(ctx, device) // its apps may only just have been set up
	if _, err := e.RescanDevice(device, true); err != nil {
		l.s.log.Warn("rescan after import", "device", device, "err", err)
	}
	l.kickStuck(ctx, device)
}

// ---------- progress and questions ----------

type importAsk struct {
	Folder  string   `json:"folder"`
	Systems []string `json:"systems"`
	Stems   []string `json:"stems"`
}

type importUnknown struct {
	Folder string `json:"folder"`
	Files  int    `json:"files"`
}

// deviceImport reports how far a device's saves are on their way into the
// library, and what SaveHub can't decide by itself.
func (s *Server) deviceImport(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	d, err := db.GetDevice(ctx, q, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	root := s.e.DeviceRoot(d)
	received := 0
	present := map[string]bool{}
	filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel != "." && adapter.IsIgnored(rel) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !de.IsDir() {
			present[rel] = true
			if discover.IsSaveFile(path.Base(rel)) {
				received++
			}
		}
		return nil
	})
	var synced int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(DISTINCT game_id) FROM device_path_state WHERE device_id=?`, d.ID).Scan(&synced); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	on, err := discover.SyncedSystems(ctx, q, d.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	subs, err := db.ListSubscriptions(ctx, q, d.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	choosing := true // nothing has ever been turned on
	for _, x := range subs {
		choosing = choosing && x.Mode != "include"
	}
	un, err := db.ListUnmatched(ctx, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	asks := map[string]*importAsk{}
	unknown := map[string]int{}
	for _, u := range un {
		if u.DeviceID != d.ID || !present[u.RelPath] {
			continue
		}
		dir := path.Dir(u.RelPath)
		if u.Reason == "no_adapter_match" {
			if discover.IsSaveFile(path.Base(u.RelPath)) && !(d.OS == "slot" && slotOnly(u.RelPath)) {
				unknown[dir]++
			}
			continue
		}
		systems := strings.Split(u.SystemID, ",")
		wanted := false
		for _, x := range systems {
			wanted = wanted || on[x]
		}
		if u.Reason != "unknown_game" || len(systems) < 2 || !wanted || u.Stem == "" || strings.HasPrefix(u.Stem, "crc:") {
			continue
		}
		// Saves and states of one core make one question.
		folder := path.Base(dir)
		k := folder + "\x00" + u.SystemID
		if asks[k] == nil {
			asks[k] = &importAsk{Folder: folder, Systems: systems}
		}
		if !containsID(asks[k].Stems, u.Stem) {
			asks[k].Stems = append(asks[k].Stems, u.Stem)
		}
	}
	out := struct {
		Direct   bool            `json:"direct"`
		Received int             `json:"received"`
		Games    int             `json:"games"`
		Choosing bool            `json:"choosing"`
		Asks     []importAsk     `json:"asks"`
		Unknown  []importUnknown `json:"unknown_folders"`
	}{Direct: db.IsCompanionDirectSync(ctx, q, d.ID), Received: received, Games: synced, Choosing: choosing, Asks: []importAsk{}, Unknown: []importUnknown{}}
	for _, a := range asks {
		sort.Strings(a.Stems)
		out.Asks = append(out.Asks, *a)
	}
	sort.Slice(out.Asks, func(i, j int) bool {
		a, b := out.Asks[i], out.Asks[j]
		return a.Folder+strings.Join(a.Systems, ",") < b.Folder+strings.Join(b.Systems, ",")
	})
	for f, n := range unknown {
		out.Unknown = append(out.Unknown, importUnknown{f, n})
	}
	sort.Slice(out.Unknown, func(i, j int) bool { return out.Unknown[i].Folder < out.Unknown[j].Folder })
	writeJSON(w, http.StatusOK, out)
}

// slotOnly reports files only slot itself can read: states in its own format
// and its GBA video saves. They are kept, but there is nothing to set up.
func slotOnly(rel string) bool {
	parts := strings.Split(strings.ToLower(rel), "/")
	for i, p := range parts[:len(parts)-1] {
		if p == "gbav" {
			return true
		}
		if p == "states" || p == "state" {
			switch parts[i+1] {
			case "gb", "gbc", "gba":
				return true
			}
		}
	}
	return false
}

// createGames registers several games at once, then scans every device once.
func (s *Server) createGames(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Games []struct {
			SystemID string `json:"system_id"`
			Stem     string `json:"stem"`
		} `json:"games"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; adding games is disabled"))
		return
	}
	ctx := ctxOf(r)
	q := s.e.Store().DB
	added := 0
	var first error
	for _, g := range req.Games {
		if g.SystemID == "" || strings.TrimSpace(g.Stem) == "" {
			first = errors.New("system_id and stem are required")
			continue
		}
		if _, err := db.ResolveStem(ctx, q, g.SystemID, g.Stem); err == nil {
			continue // added meanwhile
		}
		id, err := engine.NewGameID(ctx, q, g.SystemID, g.Stem)
		if err == nil {
			err = db.InsertGame(ctx, q, db.Game{ID: id, SystemID: g.SystemID, CanonicalStem: g.Stem})
		}
		if err != nil {
			first = err
			continue
		}
		added++
	}
	if added > 0 {
		s.e.RescanAll(true)
		s.lib.kickStuck(ctx, "")
	}
	if first != nil {
		writeErr(w, http.StatusBadRequest, first)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": added})
}
