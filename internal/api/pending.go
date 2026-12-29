package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/migrate"
	"savehub/internal/profiles"
)

// Configuration edits from the UI are staged as pending changes and only
// reach devices when the user presses "Apply changes".

func subTarget(s db.Subscription) string {
	if s.GameID != "" {
		return "game:" + s.GameID
	}
	return "system:" + s.SystemID
}

func (s *Server) stageSubscription(ctx context.Context, c engine.SubChange) error {
	if c.Sub.DeviceID == "" || (c.Sub.SystemID == "" && c.Sub.GameID == "") {
		return fmt.Errorf("device_id and system_id or game_id are required")
	}
	if c.Sub.Mode != "" && c.Sub.Mode != "include" && c.Sub.Mode != "exclude" {
		return fmt.Errorf("mode must be include, exclude or empty")
	}
	q := s.e.Store().DB
	if c.ClearGames && c.Sub.SystemID != "" {
		if err := db.DeletePendingGamesOfSystem(ctx, q, c.Sub.DeviceID, c.Sub.SystemID); err != nil {
			return err
		}
	}
	js, _ := json.Marshal(c)
	return db.StagePending(ctx, q, "subscription", c.Sub.DeviceID, subTarget(c.Sub), string(js))
}

// effectiveSubs returns a device's subscriptions with staged edits applied,
// so the UI shows what will happen once the changes are applied.
func (s *Server) effectiveSubs(ctx context.Context, device string) ([]db.Subscription, map[string]bool, error) {
	q := s.e.Store().DB
	subs, err := db.ListSubscriptions(ctx, q, device)
	if err != nil {
		return nil, nil, err
	}
	pend, err := db.ListPending(ctx, q, device)
	if err != nil {
		return nil, nil, err
	}
	staged := map[string]bool{}
	if len(pend) == 0 {
		return subs, staged, nil
	}
	games, _ := db.ListGames(ctx, q)
	sysOf := map[string]string{}
	for _, g := range games {
		sysOf[g.ID] = g.SystemID
	}
	for _, p := range pend {
		if p.Kind != "subscription" {
			staged[p.Target] = true
			continue
		}
		var c engine.SubChange
		if json.Unmarshal([]byte(p.Payload), &c) != nil {
			continue
		}
		staged[p.Target] = true
		var keep []db.Subscription
		for _, x := range subs {
			if c.ClearGames && c.Sub.SystemID != "" && x.GameID != "" && sysOf[x.GameID] == c.Sub.SystemID {
				continue
			}
			if subTarget(x) == subTarget(c.Sub) {
				continue
			}
			keep = append(keep, x)
		}
		if c.Sub.Mode != "" {
			ns := c.Sub
			if ns.GameID != "" {
				ns.SystemID = ""
			}
			keep = append(keep, ns)
		}
		subs = keep
	}
	return subs, staged, nil
}

// effectiveAdapters returns a device's adapters with staged app profiles
// applied, so the UI previews newly added apps before "Apply changes" runs.
func (s *Server) effectiveAdapters(ctx context.Context, device string) ([]db.Adapter, bool, error) {
	q := s.e.Store().DB
	ads, err := db.AdaptersForDevice(ctx, q, device)
	if err != nil {
		return nil, false, err
	}
	pend, err := db.ListPending(ctx, q, device)
	if err != nil {
		return ads, false, err
	}
	var stagedRaw string
	for _, p := range pend {
		if p.Kind == "apps" {
			stagedRaw = p.Payload
		}
	}
	if stagedRaw == "" {
		return ads, false, nil
	}
	var stagedProfiles []profiles.Profile
	if err := json.Unmarshal([]byte(stagedRaw), &stagedProfiles); err != nil {
		return ads, false, err
	}
	gen, err := profiles.Adapters(device, stagedProfiles)
	if err != nil {
		return ads, false, err
	}
	manualIDs := map[int64]bool{}
	if rows, qerr := q.QueryContext(ctx, `SELECT id FROM device_adapters WHERE device_id=? AND profile_id IS NULL`, device); qerr == nil {
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				manualIDs[id] = true
			}
		}
		rows.Close()
	}
	seen := make(map[string]bool, len(gen))
	out := make([]db.Adapter, 0, len(ads)+len(gen))
	for _, a := range gen {
		seen[a.SystemID+"|"+a.CoreName] = true
		out = append(out, a)
	}
	for _, a := range ads {
		if !manualIDs[a.ID] {
			continue
		}
		if seen[a.SystemID+"|"+a.CoreName] {
			continue
		}
		out = append(out, a)
	}
	return out, true, nil
}

type pendingView struct {
	db.PendingChange
	DeviceName  string `json:"device_name"`
	Description string `json:"description"`
}

func (s *Server) listPending(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	pend, err := db.ListPending(ctx, q, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	devName := map[string]string{}
	if devs, err := db.ListDevices(ctx, q); err == nil {
		for _, d := range devs {
			devName[d.ID] = d.DisplayName
		}
	}
	sysName := map[string]string{}
	if sys, err := db.ListSystems(ctx, q); err == nil {
		for _, x := range sys {
			sysName[x.ID] = x.DisplayName
		}
	}
	gameName := map[string]string{}
	if gs, err := db.ListGames(ctx, q); err == nil {
		for _, g := range gs {
			gameName[g.ID] = g.CanonicalStem
		}
	}
	out := []pendingView{}
	for _, p := range pend {
		v := pendingView{PendingChange: p, DeviceName: devName[p.DeviceID]}
		switch p.Kind {
		case "apps":
			var ps []profiles.Profile
			json.Unmarshal([]byte(p.Payload), &ps)
			var names []string
			for _, pr := range ps {
				if l, ok := profiles.LayoutByID(pr.Layout); ok {
					names = append(names, l.Name)
				}
			}
			if len(names) == 0 {
				v.Description = "Remove all apps"
			} else {
				v.Description = "Apps: " + strings.Join(names, ", ")
			}
			if d, err := db.GetDevice(ctx, q, p.DeviceID); err == nil && !d.IsShared() {
				if nb := migrate.UncoveredBases(d.Folders, ps); len(nb) > 0 {
					v.Description += " · creates new Syncthing folder(s): " + strings.Join(nb, ", ")
				}
			}
		case "subscription":
			var c engine.SubChange
			json.Unmarshal([]byte(p.Payload), &c)
			what := sysName[c.Sub.SystemID]
			if c.Sub.GameID != "" {
				what = gameName[c.Sub.GameID]
			}
			on := c.Sub.Mode == "include" && (c.Sub.SyncBattery || c.Sub.SyncStates)
			switch {
			case on:
				var parts []string
				if c.Sub.SyncBattery {
					parts = append(parts, "saves")
				}
				if c.Sub.SyncStates {
					parts = append(parts, "states")
				}
				scope := "all games"
				if c.Sub.GameID != "" {
					scope = "sync"
				}
				v.Description = fmt.Sprintf("%s: %s (%s)", what, scope, strings.Join(parts, " + "))
				if c.Sub.PreferCore != "" {
					v.Description += ", new games → " + appName(c.Sub.PreferCore)
				}
			case c.Sub.GameID != "" && c.Sub.Mode == "":
				v.Description = what + ": follow the system setting"
			case c.Sub.GameID != "":
				v.Description = what + ": don't sync"
			case c.ClearGames:
				v.Description = what + ": off"
			default:
				v.Description = what + ": only picked games"
			}
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) discardPending(w http.ResponseWriter, r *http.Request) {
	var id int64
	if v := r.PathValue("id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		id = n
	}
	if err := db.DeletePending(ctxOf(r), s.e.Store().DB, id); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// applyPending sends every staged change: app configurations first (so new
// folders exist), then all subscription edits in one batch.
func (s *Server) applyPending(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	pend, err := db.ListPending(ctx, q, "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if len(pend) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"applied": 0})
		return
	}
	if s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("DRY_RUN is enabled; changes cannot be applied"))
		return
	}
	applied := 0
	for _, p := range pend {
		if p.Kind != "apps" {
			continue
		}
		var ps []profiles.Profile
		if err := json.Unmarshal([]byte(p.Payload), &ps); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if err := profiles.Save(ctx, s.e.Store(), p.DeviceID, ps); err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("%s apps: %w", p.DeviceID, err))
			return
		}
		db.SetAutoSetup(ctx, q, p.DeviceID, false) // edited by hand: SaveHub leaves the folders alone from here on
		if created, ferr := migrate.EnsureProfileFolders(ctx, s.e.Store(), s.st, s.e.Config().DevicesDir, p.DeviceID, ps); ferr != nil {
			s.log.Warn("provision app folders", "device", p.DeviceID, "err", ferr)
		} else if len(created) > 0 {
			s.log.Info("provisioned Syncthing folders for app profiles", "device", p.DeviceID, "folders", created)
		}
		db.DeletePending(ctx, q, p.ID)
		applied++
	}
	if err := s.e.Reload(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.e.RefreshWatches()
	var changes []engine.SubChange
	var ids []int64
	for _, p := range pend {
		if p.Kind != "subscription" {
			continue
		}
		var c engine.SubChange
		if err := json.Unmarshal([]byte(p.Payload), &c); err != nil {
			continue
		}
		changes = append(changes, c)
		ids = append(ids, p.ID)
	}
	if len(changes) > 0 {
		if err := s.e.ApplySubscriptions(ctx, changes); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		for _, id := range ids {
			db.DeletePending(ctx, q, id)
		}
		applied += len(changes)
	} else {
		go s.e.ReconcileAll(ctxBackground())
		for _, p := range pend {
			s.e.RescanDevice(p.DeviceID, true)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied})
}
