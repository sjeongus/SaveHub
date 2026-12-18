package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"savehub/internal/companion"
	"savehub/internal/db"
	"savehub/internal/discover"
	"savehub/internal/migrate"
	"savehub/internal/profiles"
)

type layoutView struct {
	profiles.Layout
	Available bool `json:"available"`
}

// deviceApps powers the device's "Apps & folders" configuration.
func (s *Server) deviceApps(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	d, err := db.GetDevice(ctx, q, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	saved, err := profiles.Load(ctx, q, d.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	osName, guessed := d.OS, false
	if osName == "" {
		osName, guessed = profiles.GuessOS(d.DisplayName+" "+d.ID), true
	}
	var layouts []layoutView
	for _, l := range profiles.Layouts {
		layouts = append(layouts, layoutView{Layout: l, Available: l.AvailableOn(osName)})
	}
	sugg := discover.DetectOne(s.e.Config().DevicesDir, d)
	ads, _ := db.AdaptersForDevice(ctx, q, d.ID)
	manual := []db.Adapter{}
	if rows, err := q.QueryContext(ctx, `SELECT id FROM device_adapters WHERE device_id=? AND profile_id IS NULL`, d.ID); err == nil {
		ids := map[int64]bool{}
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids[id] = true
		}
		rows.Close()
		for _, a := range ads {
			if ids[a.ID] {
				manual = append(manual, a)
			}
		}
	}
	systems, _ := db.ListSystems(ctx, q)
	if saved == nil {
		saved = []profiles.Profile{}
	}
	var staged []profiles.Profile
	if pend, err := db.ListPending(ctx, q, d.ID); err == nil {
		for _, p := range pend {
			if p.Kind == "apps" {
				staged = []profiles.Profile{}
				json.Unmarshal([]byte(p.Payload), &staged)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"os": osName, "os_guessed": guessed, "oses": profiles.OSes,
		"profiles": saved, "staged_profiles": staged, "suggestion": sugg.Profiles, "unknown_folders": sugg.Unknown,
		"layouts": layouts, "catalog": profiles.Catalog(), "systems": systems,
		"folders": d.Folders, "manual_adapters": manual,
		"companion": companion.GetStatus(ctx, q, d.ID),
	})
}

func (s *Server) saveDeviceApps(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OS       *string            `json:"os"`
		Profiles []profiles.Profile `json:"profiles"`
		Stage    bool               `json:"stage"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := ctxOf(r)
	id := r.PathValue("id")
	if _, err := db.GetDevice(ctx, s.e.Store().DB, id); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; configuration changes are disabled"))
		return
	}
	if req.OS != nil {
		if err := db.SetDeviceOS(ctx, s.e.Store().DB, id, *req.OS); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if req.Profiles != nil && req.Stage {
		if _, err := profiles.Adapters(id, req.Profiles); err != nil { // validate now, apply later
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		js, _ := json.Marshal(req.Profiles)
		if err := db.StagePending(ctx, s.e.Store().DB, "apps", id, "apps", string(js)); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"staged": true})
		return
	}
	if req.Profiles != nil {
		if err := profiles.Save(ctx, s.e.Store(), id, req.Profiles); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if created, ferr := migrate.EnsureProfileFolders(ctx, s.e.Store(), s.st, s.e.Config().DevicesDir, id, req.Profiles); ferr != nil {
			s.log.Warn("provision app folders", "device", id, "err", ferr)
		} else if len(created) > 0 {
			s.log.Info("provisioned Syncthing folders for app profiles", "device", id, "folders", created)
		}
	}
	s.reload(r)
	go s.e.ReconcileAll(ctxBackground())
	s.e.RescanDevice(id, true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
