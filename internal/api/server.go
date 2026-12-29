// Package api exposes the REST API and serves the embedded web UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/catalog"
	"savehub/internal/db"
	"savehub/internal/discover"
	"savehub/internal/engine"
	"savehub/internal/migrate"
	"savehub/internal/plugins"
	"savehub/internal/syncthing"
	"savehub/internal/update"
	"savehub/internal/vault"
)

// Server wires HTTP handlers to the engine.
type Server struct {
	e   *engine.Engine
	st  *syncthing.Client
	log *slog.Logger
	ui  http.Handler
	upd *update.Updater
	lib *librarian

	connectMu sync.Mutex // see connectCompanion
}

// New creates the HTTP handler.
func New(e *engine.Engine, st *syncthing.Client, log *slog.Logger, ui http.Handler) http.Handler {
	s := &Server{e: e, st: st, log: log, ui: ui}
	s.startUpdater()
	s.lib = newLibrarian(s)
	e.OnUnmatched(s.lib.kick)
	if !e.Config().DryRun {
		s.lib.kickStuck(ctxBackground(), "") // saves an older version received but never used
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/address", s.address)
	mux.HandleFunc("PUT /api/address/port", s.setPort)
	mux.HandleFunc("GET /api/update", s.updateStatus)
	mux.HandleFunc("POST /api/update/check", s.updateCheck)
	mux.HandleFunc("POST /api/update/install", s.updateInstall)
	mux.HandleFunc("GET /api/systems", s.systems)
	mux.HandleFunc("GET /api/devices", s.devices)
	mux.HandleFunc("POST /api/devices", s.upsertDevice)
	mux.HandleFunc("GET /api/adapters", s.adapters)
	mux.HandleFunc("POST /api/adapters", s.upsertAdapter)
	mux.HandleFunc("DELETE /api/adapters/{id}", s.deleteAdapter)
	mux.HandleFunc("GET /api/presets", s.presets)
	mux.HandleFunc("GET /api/games", s.games)
	mux.HandleFunc("POST /api/games", s.createGame)
	mux.HandleFunc("POST /api/games/bulk", s.createGames)
	mux.HandleFunc("GET /api/devices/{id}/import", s.deviceImport)
	mux.HandleFunc("POST /api/aliases", s.createAlias)
	mux.HandleFunc("POST /api/games/crc", s.setCRC)
	mux.HandleFunc("GET /api/unmatched", s.unmatched)
	mux.HandleFunc("GET /api/matrix", s.matrix)
	mux.HandleFunc("PUT /api/subscriptions", s.setSubscription)
	mux.HandleFunc("GET /api/conflicts", s.conflicts)
	mux.HandleFunc("POST /api/conflicts/{id}/resolve", s.resolve)
	mux.HandleFunc("GET /api/timeline", s.timeline)
	mux.HandleFunc("GET /api/overview", s.overview)
	mux.HandleFunc("PUT /api/peers/{id}/ignored", s.setPeerIgnored)
	mux.HandleFunc("GET /api/onboarding", s.onboarding)
	mux.HandleFunc("POST /api/onboarding/devices", s.onboardDevice)
	mux.HandleFunc("DELETE /api/peers/{id}/pending", s.dismissPeer)
	mux.HandleFunc("GET /api/devices/{id}/connection", s.deviceConnection)
	mux.HandleFunc("POST /api/devices/{id}/folders/accept", s.acceptFolder)
	mux.HandleFunc("GET /api/devices/{id}/compat", s.deviceCompat)
	mux.HandleFunc("GET /api/devices/{id}/recommended-apps", s.recommendApps)
	mux.HandleFunc("POST /api/devices/{id}/link", s.linkPeer)
	mux.HandleFunc("GET /api/devices/{id}", s.deviceDetail)
	mux.HandleFunc("PATCH /api/devices/{id}", s.patchDevice)
	mux.HandleFunc("GET /api/devices/{id}/apps", s.deviceApps)
	mux.HandleFunc("PUT /api/devices/{id}/apps", s.saveDeviceApps)
	mux.HandleFunc("GET /api/devices/{id}/systems/{sys}", s.deviceSystemGames)
	mux.HandleFunc("GET /api/devices/{id}/cleanup", s.cleanupPreview)
	mux.HandleFunc("POST /api/devices/{id}/cleanup", s.cleanupApply)
	mux.HandleFunc("GET /api/game", s.gameDetail)
	mux.HandleFunc("GET /api/activity", s.activity)
	mux.HandleFunc("POST /api/rollback", s.rollback)
	mux.HandleFunc("POST /api/rescan", s.rescan)
	mux.HandleFunc("POST /api/discover", s.discover)
	mux.HandleFunc("POST /api/devices/{id}/companion/code", s.companionCode)
	mux.HandleFunc("GET /api/devices/{id}/companion", s.companionStatus)
	mux.HandleFunc("DELETE /api/devices/{id}/companion", s.companionUnpair)
	mux.HandleFunc("POST /api/companion/pair", s.companionPair)
	mux.HandleFunc("GET /api/companion/plan", s.companionPlan)
	mux.HandleFunc("POST /api/companion/report", s.companionReport)
	mux.HandleFunc("PUT /api/companion/mode", s.companionSetMode)
	mux.HandleFunc("GET /api/companion/files", s.companionListFiles)
	mux.HandleFunc("GET /api/companion/file", s.companionDownloadFile)
	mux.HandleFunc("PUT /api/companion/file", s.companionUploadFile)
	mux.HandleFunc("GET /api/pending", s.listPending)
	mux.HandleFunc("POST /api/pending/apply", s.applyPending)
	mux.HandleFunc("DELETE /api/pending", s.discardPending)
	mux.HandleFunc("DELETE /api/pending/{id}", s.discardPending)
	mux.HandleFunc("POST /api/adopt", s.adopt)
	mux.HandleFunc("POST /api/split", s.split)
	mux.HandleFunc("GET /api/splits", s.splits)
	mux.HandleFunc("GET /files/history/{path...}", s.historyFile)
	mux.HandleFunc("GET /files/covers/{path...}", s.coverFile)
	mux.Handle("GET /", ui)
	return logRequests(log, mux)
}

func logRequests(log *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet {
			log.Info("api", "method", r.Method, "path", r.URL.Path, "took", time.Since(start))
		}
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func ctxOf(r *http.Request) context.Context { return r.Context() }

func ctxBackground() context.Context { return context.Background() }

// ---------- health / status ----------

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out := map[string]any{"status": "ok"}
	code := http.StatusOK
	if err := s.e.Store().DB.PingContext(ctx); err != nil {
		out["sqlite"], out["status"], code = err.Error(), "degraded", http.StatusServiceUnavailable
	} else {
		var n int
		if err := s.e.Store().DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
			out["sqlite"], out["status"], code = err.Error(), "degraded", http.StatusServiceUnavailable
		} else {
			out["sqlite"] = "ok"
		}
	}
	if s.st == nil {
		out["syncthing"], out["status"], code = "not configured", "degraded", http.StatusServiceUnavailable
	} else if err := s.st.Ping(ctx); err != nil {
		out["syncthing"], out["status"], code = err.Error(), "degraded", http.StatusServiceUnavailable
	} else {
		out["syncthing"] = "ok"
	}
	writeJSON(w, code, out)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	open, _ := db.ListConflicts(ctx, s.e.Store().DB, db.StatusOpen)
	um, _ := db.ListUnmatched(ctx, s.e.Store().DB)
	writeJSON(w, http.StatusOK, map[string]any{
		"dry_run":        s.e.Config().DryRun,
		"queue":          s.e.QueueLen(),
		"open_conflicts": len(open),
		"unmatched":      len(um),
		"converters":     plugins.ConverterIDs(),
		"deferred":       s.e.Deferred(),
		"disabled":       s.e.Disabled(),
	})
}

// ---------- catalog ----------

func (s *Server) systems(w http.ResponseWriter, r *http.Request) {
	v, err := db.ListSystems(ctxOf(r), s.e.Store().DB)
	respond(w, v, err)
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	v, err := db.ListDevices(ctxOf(r), s.e.Store().DB)
	respond(w, v, err)
}

func (s *Server) upsertDevice(w http.ResponseWriter, r *http.Request) {
	var d db.Device
	if err := decode(r, &d); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := ValidateDeviceID(d.ID); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d = db.MergeExistingDevice(ctxOf(r), s.e.Store().DB, d)
	if d.DisplayName == "" {
		d.DisplayName = d.ID
	}
	if d.RootPath == "" {
		d.RootPath = d.ID
	}
	if err := CheckDeviceRoot(ctxOf(r), s.e.Store().DB, s.e.Config().DevicesDir, d); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := db.UpsertDevice(ctxOf(r), s.e.Store().DB, d); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.reload(r)
	writeJSON(w, http.StatusOK, d)
}

// CheckDeviceRoot rejects a device whose folder equals or nests with another
// device's folder (typically an old shared Syncthing folder registered twice).
func CheckDeviceRoot(ctx context.Context, q db.DBTX, devicesDir string, d db.Device) error {
	devs, err := db.ListDevices(ctx, q)
	if err != nil {
		return err
	}
	all := []db.Device{d}
	for _, x := range devs {
		if x.ID != d.ID {
			all = append(all, x)
		}
	}
	if why, bad := engine.RootOverlaps(devicesDir, all)[d.ID]; bad {
		return fmt.Errorf("device %s: %s; every device needs its own, separate Syncthing folder", d.ID, why)
	}
	return nil
}

var errBadIcon = errors.New("icon must be one of pc, handheld, console, dualscreen, phone, group")

// ValidateDeviceID enforces simple, path-safe device ids.
func ValidateDeviceID(id string) error {
	if id == "" {
		return errors.New("id is required")
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return errors.New("id may contain only a-z, 0-9, '_' and '-'")
		}
	}
	return nil
}

func (s *Server) adapters(w http.ResponseWriter, r *http.Request) {
	v, err := db.ListAdapters(ctxOf(r), s.e.Store().DB)
	respond(w, v, err)
}

type adapterReq struct {
	db.Adapter
	Preset  string `json:"preset,omitempty"`
	CoreDir string `json:"core_dir,omitempty"`
}

func (s *Server) upsertAdapter(w http.ResponseWriter, r *http.Request) {
	var req adapterReq
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// system_id may list several systems sharing one core folder ("gb,gbc").
	var saved []db.Adapter
	for _, system := range strings.Split(req.Adapter.SystemID, ",") {
		a := req.Adapter
		a.SystemID = strings.TrimSpace(system)
		if req.Preset != "" {
			p, err := adapter.FromPreset(req.Preset, a.DeviceID, a.SystemID, a.CoreName, req.CoreDir, a.BatteryExt)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
			p.CoreVersion, p.ConverterID, p.Companions = a.CoreVersion, a.ConverterID, expandCoreDir(a.Companions, req.CoreDir, a.CoreName)
			a = p
		}
		if err := ValidateAdapter(a); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		id, err := db.UpsertAdapter(ctxOf(r), s.e.Store().DB, a)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		a.ID = id
		saved = append(saved, a)
	}
	s.reload(r)
	writeJSON(w, http.StatusOK, saved)
}

// expandCoreDir substitutes {coredir} in companion templates (as presets do).
func expandCoreDir(s, coreDir, core string) string {
	if coreDir == "" {
		coreDir = core
	}
	return strings.ReplaceAll(s, "{coredir}", coreDir)
}

// ValidateAdapter compiles templates and checks the converter id.
func ValidateAdapter(a db.Adapter) error {
	if a.DeviceID == "" || a.SystemID == "" || a.CoreName == "" {
		return errors.New("device_id, system_id and core_name are required")
	}
	if _, err := adapter.Compile(a.BatteryTemplate, a.BatteryExt, a.CoreName); err != nil {
		return err
	}
	if a.StateTemplate != "" {
		if _, err := adapter.Compile(a.StateTemplate, a.BatteryExt, a.CoreName); err != nil {
			return err
		}
	}
	if a.StateThumbTemplate != "" {
		if _, err := adapter.Compile(a.StateThumbTemplate, a.BatteryExt, a.CoreName); err != nil {
			return err
		}
	}
	if _, err := plugins.Converter(a.ConverterID); err != nil {
		return err
	}
	comps, err := adapter.ParseCompanions(a.Companions)
	if err != nil {
		return err
	}
	for _, c := range comps {
		if _, err := adapter.Compile(c.Template, a.BatteryExt, a.CoreName); err != nil {
			return fmt.Errorf("companion %s: %w", c.Name, err)
		}
	}
	return nil
}

func (s *Server) deleteAdapter(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := db.DeleteAdapter(ctxOf(r), s.e.Store().DB, id); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.reload(r)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) presets(w http.ResponseWriter, r *http.Request) {
	var out []adapter.Preset
	for _, n := range adapter.PresetNames() {
		out = append(out, adapter.Presets[n])
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) reload(r *http.Request) {
	if err := s.e.Reload(ctxOf(r)); err != nil {
		s.log.Error("reload", "err", err)
	}
	s.e.RefreshWatches()
}

type gameView struct {
	db.Game
	CoverURL string   `json:"cover_url,omitempty"`
	Aliases  []string `json:"aliases,omitempty"`
}

func (s *Server) coverURL(g db.Game) string {
	if g.CoverPath != "" {
		return "/files/covers/" + g.CoverPath
	}
	rel := path.Join(g.SystemID, g.CanonicalStem+".png")
	if p, err := vault.SafeJoin(s.e.Config().CoversDir, rel); err == nil {
		if _, err := os.Stat(p); err == nil {
			return "/files/covers/" + rel
		}
	}
	return ""
}

func (s *Server) games(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	gs, err := db.ListGames(ctx, s.e.Store().DB)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out := []gameView{}
	for _, g := range gs {
		stems, _ := db.StemsForGame(ctx, s.e.Store().DB, g)
		out = append(out, gameView{Game: g, CoverURL: s.coverURL(g), Aliases: stems[1:]})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createGame(w http.ResponseWriter, r *http.Request) {
	var g db.Game
	if err := decode(r, &g); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if g.SystemID == "" || g.CanonicalStem == "" {
		writeErr(w, http.StatusBadRequest, errors.New("system_id and canonical_stem are required"))
		return
	}
	ctx := ctxOf(r)
	if g.ID == "" {
		id, err := engine.NewGameID(ctx, s.e.Store().DB, g.SystemID, g.CanonicalStem)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		g.ID = id
	}
	if err := db.InsertGame(ctx, s.e.Store().DB, g); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.e.RescanAll(true)
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) createAlias(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SystemID  string `json:"system_id"`
		AliasStem string `json:"alias_stem"`
		GameID    string `json:"game_id"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := ctxOf(r)
	g, err := db.GetGame(ctx, s.e.Store().DB, req.GameID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.SystemID == "" {
		req.SystemID = g.SystemID
	}
	if req.AliasStem == "" {
		writeErr(w, http.StatusBadRequest, errors.New("alias_stem is required"))
		return
	}
	if err := db.AddAlias(ctx, s.e.Store().DB, req.SystemID, req.AliasStem, req.GameID); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.e.RescanAll(true)
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) setCRC(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GameID string `json:"game_id"`
		CRC32  string `json:"rom_crc32"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.CRC32 = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(req.CRC32)), "CRC:")
	if len(req.CRC32) != 8 || strings.Trim(req.CRC32, "0123456789ABCDEF") != "" {
		writeErr(w, http.StatusBadRequest, errors.New("rom_crc32 must be 8 hex digits"))
		return
	}
	if _, err := db.GetGame(ctxOf(r), s.e.Store().DB, req.GameID); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := db.SetGameCRC(ctxOf(r), s.e.Store().DB, req.GameID, req.CRC32); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.e.RescanAll(true)
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) unmatched(w http.ResponseWriter, r *http.Request) {
	v, err := db.ListUnmatched(ctxOf(r), s.e.Store().DB)
	respond(w, v, err)
}

// ---------- matrix ----------

func (s *Server) matrix(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	devs, err1 := db.ListDevices(ctx, q)
	systems, err2 := db.ListSystems(ctx, q)
	games, err3 := db.ListGames(ctx, q)
	subs, err4 := db.ListSubscriptions(ctx, q, "")
	ads, err5 := db.ListAdapters(ctx, q)
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	adapterSystems := map[string]map[string]bool{}
	type coreRef struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	adapterCores := map[string]map[string][]coreRef{} // device -> system -> apps/folders serving it
	used := map[string]bool{}
	for _, a := range ads {
		if adapterSystems[a.DeviceID] == nil {
			adapterSystems[a.DeviceID] = map[string]bool{}
			adapterCores[a.DeviceID] = map[string][]coreRef{}
		}
		adapterSystems[a.DeviceID][a.SystemID] = true
		name := a.CoreName
		if c, ok := catalog.LookupID(a.CoreName); ok && c.Dir != "" {
			name = c.Dir
		} else if a.CoreName == "pokedaisy" {
			name = "Pokedaisy"
		}
		adapterCores[a.DeviceID][a.SystemID] = append(adapterCores[a.DeviceID][a.SystemID], coreRef{a.CoreName, name})
		used[a.SystemID] = true
	}
	for _, g := range games {
		used[g.SystemID] = true
	}
	var sysOut []db.System
	for _, sy := range systems {
		if used[sy.ID] {
			sysOut = append(sysOut, sy)
		}
	}
	effective := map[string]map[string]db.Policy{}
	for _, d := range devs {
		effective[d.ID] = map[string]db.Policy{}
		for _, g := range games {
			effective[d.ID][g.ID] = db.EffectivePolicy(subs, d.ID, g)
		}
	}
	gv := []gameView{}
	for _, g := range games {
		gv = append(gv, gameView{Game: g, CoverURL: s.coverURL(g)})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"devices": devs, "systems": sysOut, "games": gv, "subscriptions": subs,
		"adapter_systems": adapterSystems, "adapter_cores": adapterCores, "effective": effective,
	})
}

func (s *Server) setSubscription(w http.ResponseWriter, r *http.Request) {
	var req struct {
		db.Subscription
		DeleteFiles bool `json:"delete_files"`
		// ClearGames (with system_id) removes every per-game choice for this
		// system on the device first ("Off" / "All games" reset).
		ClearGames bool `json:"clear_games"`
		// Stage records the edit without applying it (UI "Apply changes").
		Stage bool `json:"stage"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Stage {
		if err := s.stageSubscription(ctxOf(r), engine.SubChange{Sub: req.Subscription, ClearGames: req.ClearGames, DeleteFiles: req.DeleteFiles}); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"staged": true})
		return
	}
	if req.ClearGames && req.SystemID != "" {
		if _, err := s.e.Store().DB.ExecContext(ctxOf(r), `DELETE FROM subscriptions WHERE device_id=? AND game_id IN (SELECT id FROM games WHERE system_id=?)`,
			req.DeviceID, req.SystemID); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if err := s.e.SetSubscription(ctxOf(r), req.Subscription, req.DeleteFiles); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- conflicts ----------

type revView struct {
	db.Revision
	Metadata map[string]any `json:"metadata,omitempty"`
	ThumbURL string         `json:"thumb_url,omitempty"`
	FileURL  string         `json:"file_url"`
}

func (s *Server) revView(rv db.Revision) revView {
	v := revView{Revision: rv, FileURL: "/files/history/" + rv.StoragePath}
	if rv.MetadataJSON != "" {
		json.Unmarshal([]byte(rv.MetadataJSON), &v.Metadata)
	}
	if rv.ThumbnailPath != "" {
		v.ThumbURL = "/files/history/" + rv.ThumbnailPath
	}
	return v
}

type conflictView struct {
	db.Conflict
	Game     gameView `json:"game"`
	Device   string   `json:"device_name"`
	Incoming *revView `json:"incoming,omitempty"`
	Active   *revView `json:"active,omitempty"`
	Expected *revView `json:"expected,omitempty"`
}

func (s *Server) conflicts(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	status := r.URL.Query().Get("status")
	if status == "" {
		status = db.StatusOpen
	}
	cs, err := db.ListConflicts(ctx, q, status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out := []conflictView{}
	for _, c := range cs {
		v := conflictView{Conflict: c, Device: c.DeviceID}
		if g, err := db.GetGame(ctx, q, c.GameID); err == nil {
			v.Game = gameView{Game: g, CoverURL: s.coverURL(g)}
		}
		if d, err := db.GetDevice(ctx, q, c.DeviceID); err == nil {
			v.Device = d.DisplayName
		}
		if rv, err := db.GetRevision(ctx, q, c.SaveKey, c.IncomingSHA256); err == nil {
			x := s.revView(rv)
			v.Incoming = &x
		}
		if a, err := db.GetActive(ctx, q, c.SaveKey); err == nil {
			if rv, err := db.GetRevision(ctx, q, c.SaveKey, a.ActiveSHA256); err == nil {
				x := s.revView(rv)
				v.Active = &x
			}
		}
		if c.ExpectedSHA256 != "" {
			if rv, err := db.GetRevision(ctx, q, c.SaveKey, c.ExpectedSHA256); err == nil {
				x := s.revView(rv)
				v.Expected = &x
			}
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.e.ResolveConflict(ctxOf(r), id, req.Action)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- timeline / rollback ----------

func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	gid := r.URL.Query().Get("game")
	g, err := db.GetGame(ctx, q, gid)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	revs, err1 := db.RevisionsForGame(ctx, q, gid)
	active, err2 := db.ActiveForGame(ctx, q, gid)
	if err := errors.Join(err1, err2); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	rv := []revView{}
	for _, x := range revs {
		rv = append(rv, s.revView(x))
	}
	if active == nil {
		active = []db.ActiveSave{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"game": gameView{Game: g, CoverURL: s.coverURL(g)}, "active": active, "revisions": rv})
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		db.SaveKey
		SHA256 string `json:"sha256"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.e.Rollback(ctxOf(r), req.SaveKey, req.SHA256); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) discover(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Apply     bool              `json:"apply"`
		Subscribe bool              `json:"subscribe"`
		Assume    map[string]string `json:"assume"`
	}
	if r.ContentLength > 0 {
		if err := decode(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if req.Apply && s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; discovery can only preview"))
		return
	}
	rep, err := discover.Run(ctxOf(r), s.e.Store(), s.e.Config().DevicesDir, discover.Options{Apply: req.Apply, Subscribe: req.Subscribe, Assume: req.Assume})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if req.Apply {
		s.reload(r)
		if req.Subscribe {
			go s.e.ReconcileAll(context.Background())
		}
		s.e.RescanAll(true)
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) adopt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Apply  bool              `json:"apply"`
		Assume map[string]string `json:"assume"`
	}
	if r.ContentLength > 0 {
		if err := decode(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if s.st == nil {
		writeErr(w, http.StatusBadRequest, errors.New("syncthing not configured"))
		return
	}
	if req.Apply && s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; adopt can only preview"))
		return
	}
	rep, err := migrate.Adopt(ctxOf(r), s.e.Store(), s.st, s.e.Config().DevicesDir, req.Apply, req.Assume)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if req.Apply {
		s.reload(r)
		s.e.RescanAll(true)
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) split(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Group  string `json:"group"`
		Member string `json:"member"`
		Apply  bool   `json:"apply"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.st == nil {
		writeErr(w, http.StatusBadRequest, errors.New("syncthing not configured"))
		return
	}
	p, err := migrate.PlanSplit(ctxOf(r), s.e.Store(), s.st, s.e.Config().DevicesDir, req.Group, req.Member)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Apply {
		if s.e.Config().DryRun {
			writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; split can only preview"))
			return
		}
		if _, err := migrate.ApplySplit(ctxOf(r), s.e.Store(), s.st, p); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		s.reload(r)
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": p, "applied": req.Apply})
}

func (s *Server) splits(w http.ResponseWriter, r *http.Request) {
	v, err := db.ListSplitJobs(ctxOf(r), s.e.Store().DB)
	respond(w, v, err)
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceID string `json:"device_id"`
		Force    bool   `json:"force"`
	}
	if r.ContentLength > 0 {
		if err := decode(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if req.DeviceID == "" {
		s.e.RescanAll(req.Force)
		if !s.e.Config().DryRun {
			s.e.InvalidateReady("")
			go s.e.ReconcileAll(ctxBackground())
		}
		writeJSON(w, http.StatusOK, map[string]any{"queued": "all"})
		return
	}
	n, err := s.e.RescanDevice(req.DeviceID, req.Force)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.e.Config().DryRun {
		s.e.InvalidateReady(req.DeviceID)
		go s.e.ReconcileAll(ctxBackground())
	}
	writeJSON(w, http.StatusOK, map[string]any{"queued": n})
}

// ---------- files ----------

func (s *Server) historyFile(w http.ResponseWriter, r *http.Request) {
	s.serveUnder(w, r, s.e.Config().HistoryDir(), r.PathValue("path"))
}

func (s *Server) coverFile(w http.ResponseWriter, r *http.Request) {
	s.serveUnder(w, r, s.e.Config().CoversDir, r.PathValue("path"))
}

func (s *Server) serveUnder(w http.ResponseWriter, r *http.Request, root, rel string) {
	p, err := vault.SafeJoin(root, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	if ext := strings.ToLower(path.Ext(rel)); ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		w.Header().Set("Content-Disposition", "attachment; filename=\""+path.Base(rel)+"\"")
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	http.ServeFile(w, r, p)
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if rv := reflect.ValueOf(v); !rv.IsValid() || (rv.Kind() == reflect.Slice && rv.IsNil()) {
		v = []any{}
	}
	writeJSON(w, http.StatusOK, v)
}

// cleanupPreview lists save files on a device for games it no longer syncs.
func (s *Server) cleanupPreview(w http.ResponseWriter, r *http.Request) {
	items, err := s.e.CleanupPreview(ctxOf(r), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": items, "dry_run": s.e.Config().DryRun})
}

// cleanupApply deletes the chosen files after copying each one into history.
func (s *Server) cleanupApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Paths) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("choose at least one file"))
		return
	}
	res, err := s.e.CleanupUnsynced(ctxOf(r), r.PathValue("id"), req.Paths)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
