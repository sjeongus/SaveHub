package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"savehub/internal/catalog"
	"savehub/internal/companion"
	"savehub/internal/db"
	"savehub/internal/formats"
	"savehub/internal/profiles"
)

// GuessIcon picks a form-factor icon from a device's name.
func GuessIcon(d db.Device) string {
	if d.Icon != "" {
		return d.Icon
	}
	if d.IsShared() {
		return "group"
	}
	n := strings.ToLower(d.DisplayName + " " + d.ID)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("thor", "dual", "3ds", " ds", "flip"):
		return "dualscreen"
	case has("deck", "miyoo", "rg35", "rg40", "rg5", "rg3", "anbernic", "retroid", "odin", "ayn", "ayaneo", "rog ally", "legion go", "trimui", "powkiddy", "handheld", "vita", "psp", "switch"):
		return "handheld"
	case has("phone", "pixel", "galaxy", "iphone", "android"):
		return "phone"
	case has("mister", "console", "tv", "shield", "mini pc"):
		return "console"
	case has("pc", "desktop", "laptop", "mac", "windows", "linux", "tower"):
		return "pc"
	}
	return "handheld"
}

type deviceCard struct {
	db.Device
	Icon            string   `json:"icon"`
	Systems         []string `json:"systems"`
	Games           int      `json:"games"`
	LastSync        int64    `json:"last_sync"`
	Deferred        string   `json:"deferred,omitempty"`
	Disabled        string   `json:"disabled,omitempty"`
	MemberNames     []string `json:"member_names,omitempty"`
	Connected       *bool    `json:"connected,omitempty"`
	CompanionPaired bool     `json:"companion_paired,omitempty"`
	Apps            []string `json:"apps"` // apps configured on the device (RetroArch, Pokedaisy, …)
}

type syncthingPeer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Adopted   bool   `json:"adopted"` // member of a registered device/group
	Ignored   bool   `json:"ignored"` // user chose never to manage it
}

// setPeerIgnored adds a Syncthing device to (or removes it from) the ignore list.
func (s *Server) setPeerIgnored(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ignored bool   `json:"ignored"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := db.SetPeerIgnored(ctxOf(r), s.e.Store().DB, r.PathValue("id"), req.Name, req.Ignored); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ignored": req.Ignored})
}

// overview powers the home screen.
func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	devs, err := db.ListDevices(ctx, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	sync, _ := db.SyncStates(ctx, q, "", "")
	open, _ := db.ListConflicts(ctx, q, db.StatusOpen)
	um, _ := db.ListUnmatched(ctx, q)
	games, _ := db.ListGames(ctx, q)
	deferred, disabled := s.e.Deferred(), s.e.Disabled()

	peers, names := s.peers(ctx)
	sysByDev := map[string]map[string]bool{}
	appsByDev := map[string][]string{}
	for _, d := range devs {
		ads, _, _ := s.effectiveAdapters(ctx, d.ID)
		for _, a := range ads {
			appsByDev[d.ID] = appendUniq(appsByDev[d.ID], appFamily(a.CoreName, a.BatteryTemplate))
			if sysByDev[d.ID] == nil {
				sysByDev[d.ID] = map[string]bool{}
			}
			sysByDev[d.ID][a.SystemID] = true
		}
	}
	// A game counts for a device only when it is still routed there: the
	// device has an app for its system and its policy syncs something.
	gameByID := map[string]db.Game{}
	for _, g := range games {
		gameByID[g.ID] = g
	}
	subsByDev := map[string][]db.Subscription{}
	for _, d := range devs {
		subsByDev[d.ID], _, _ = s.effectiveSubs(ctx, d.ID)
	}
	gamesByDev := map[string]map[string]bool{}
	last := map[string]int64{}
	for _, st := range sync {
		g, ok := gameByID[st.GameID]
		if !ok || !sysByDev[st.DeviceID][g.SystemID] {
			continue
		}
		pol := db.EffectivePolicy(subsByDev[st.DeviceID], st.DeviceID, g)
		if !(pol.Battery && st.SaveType != db.SaveState) && !(pol.States && st.SaveType == db.SaveState) {
			continue
		}
		if gamesByDev[st.DeviceID] == nil {
			gamesByDev[st.DeviceID] = map[string]bool{}
		}
		gamesByDev[st.DeviceID][st.GameID] = true
		if st.SyncedAt > last[st.DeviceID] {
			last[st.DeviceID] = st.SyncedAt
		}
	}
	adoptedPeers := map[string]bool{}
	paired := companion.PairedDeviceIDs(ctx, q)
	cards := []deviceCard{}
	for _, d := range devs {
		c := deviceCard{Device: d, Icon: GuessIcon(d), Games: len(gamesByDev[d.ID]), LastSync: last[d.ID],
			Deferred: deferred[d.ID], Disabled: disabled[d.ID], Systems: []string{}, CompanionPaired: paired[d.ID], Apps: appsByDev[d.ID]}
		if c.Apps == nil {
			c.Apps = []string{}
		}
		for sys := range sysByDev[d.ID] {
			c.Systems = append(c.Systems, sys)
		}
		sort.Strings(c.Systems)
		for _, m := range d.Members {
			adoptedPeers[m] = true
			c.MemberNames = append(c.MemberNames, nameOr(names, m))
		}
		// A single-device folder: connected if its only peer is connected.
		for _, f := range d.Folders {
			if s.st == nil {
				break
			}
			if cfg, err := s.st.FolderConfig(ctx, f.FolderID); err == nil {
				for _, fd := range cfg.Devices {
					adoptedPeers[fd.DeviceID] = true
					if !d.IsShared() {
						for _, p := range peers {
							if p.ID == fd.DeviceID {
								v := p.Connected
								c.Connected = &v
							}
						}
					}
				}
			}
		}
		cards = append(cards, c)
	}
	ignored, _ := db.ListIgnoredPeers(ctx, q)
	isIgnored := map[string]bool{}
	for i, p := range ignored {
		isIgnored[p.ID] = true
		if n := names[p.ID]; n != "" {
			ignored[i].Name = n
		}
	}
	for i := range peers {
		peers[i].Adopted = adoptedPeers[peers[i].ID]
		peers[i].Ignored = isIgnored[peers[i].ID]
	}
	stats := map[string]any{"games": len(games), "open_conflicts": len(open), "unmatched": len(um), "queue": s.e.QueueLen()}
	writeJSON(w, http.StatusOK, map[string]any{"devices": cards, "peers": peers, "ignored_peers": ignored, "stats": stats, "dry_run": s.e.Config().DryRun})
}

func nameOr(names map[string]string, id string) string {
	if n := names[id]; n != "" {
		return n
	}
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// peers lists Syncthing remote devices (best effort, cached briefly).
func (s *Server) peers(ctx context.Context) ([]syncthingPeer, map[string]string) {
	names := map[string]string{}
	out := []syncthingPeer{}
	if s.st == nil {
		return out, names
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	devs, err := s.st.Devices(cctx)
	if err != nil {
		return out, names
	}
	my, _ := s.st.MyID(cctx)
	conns := map[string]bool{}
	var c struct {
		Connections map[string]struct {
			Connected bool `json:"connected"`
		} `json:"connections"`
	}
	if raw, err := s.st.Raw(cctx, "/rest/system/connections"); err == nil {
		json.Unmarshal(raw, &c)
		for id, v := range c.Connections {
			conns[id] = v.Connected
		}
	}
	for _, d := range devs {
		names[d.DeviceID] = d.Name
		if d.DeviceID == my {
			continue
		}
		out = append(out, syncthingPeer{ID: d.DeviceID, Name: d.Name, Connected: conns[d.DeviceID]})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, names
}

func (s *Server) patchDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName string `json:"display_name"`
		Icon        string `json:"icon"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	switch req.Icon {
	case "", "pc", "handheld", "console", "dualscreen", "phone", "group":
	default:
		writeErr(w, http.StatusBadRequest, errBadIcon)
		return
	}
	if err := db.SetDeviceLook(ctxOf(r), s.e.Store().DB, r.PathValue("id"), req.DisplayName, req.Icon); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.reload(r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type systemCard struct {
	db.System
	Apps       []string  `json:"apps"`
	Policy     db.Policy `json:"policy"`
	RuleExists bool      `json:"rule_exists"`
	Games      int       `json:"games"` // registered games of this system
	OnDevice   int       `json:"games_on_device"`
	Supported  bool      `json:"supported"` // device has an app for it
	// Mode: "all" (system rule on; Excluded games opted out), "pick" (only
	// Picked games), or "off".
	Mode       string `json:"mode"`
	Pending    bool   `json:"pending"`     // has staged, not yet applied edits
	DefaultApp string `json:"default_app"` // app that gets new games when none is chosen
	Picked     int    `json:"picked"`
	Excluded   int    `json:"excluded"`
}

// deviceDetail powers the device page: device + its systems.
func (s *Server) deviceDetail(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	id := r.PathValue("id")
	d, err := db.GetDevice(ctx, q, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	ads, _, _ := s.effectiveAdapters(ctx, id)
	subs, staged, _ := s.effectiveSubs(ctx, id)
	games, _ := db.ListGames(ctx, q)
	systems, _ := db.ListSystems(ctx, q)
	sync, _ := db.SyncStates(ctx, q, id, "")
	onDev := map[string]bool{}
	for _, st := range sync {
		onDev[st.GameID] = true
	}
	apps := map[string][]string{}
	for _, a := range ads {
		apps[a.SystemID] = appendUniq(apps[a.SystemID], appName(a.CoreName))
	}
	cards := []systemCard{}
	for _, sy := range systems {
		c := systemCard{System: sy, Apps: apps[sy.ID], Supported: len(apps[sy.ID]) > 0, Pending: staged["system:"+sy.ID],
			DefaultApp: appName(defaultCore(ads, sy.ID))}
		for _, g := range games {
			if g.SystemID == sy.ID && staged["game:"+g.ID] {
				c.Pending = true
			}
		}
		for _, g := range games {
			if g.SystemID == sy.ID {
				c.Games++
				if onDev[g.ID] {
					c.OnDevice++
				}
			}
		}
		gameSys := map[string]string{}
		for _, g := range games {
			gameSys[g.ID] = g.SystemID
		}
		for _, sb := range subs {
			if sb.SystemID == sy.ID && sb.GameID == "" {
				c.RuleExists = true
				c.Policy = db.Policy{Battery: sb.Mode == "include" && sb.SyncBattery, States: sb.Mode == "include" && sb.SyncStates, PreferCore: sb.PreferCore, Source: "system"}
			}
			if sb.GameID != "" && gameSys[sb.GameID] == sy.ID {
				if sb.Mode == "include" && (sb.SyncBattery || sb.SyncStates) {
					c.Picked++
				} else {
					c.Excluded++
				}
			}
		}
		switch {
		case c.Policy.Battery || c.Policy.States:
			c.Mode = "all"
		case c.Picked > 0:
			c.Mode = "pick"
		default:
			c.Mode = "off"
		}
		if !c.Supported && c.Games == 0 {
			continue
		}
		cards = append(cards, c)
	}
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].Supported != cards[j].Supported {
			return cards[i].Supported
		}
		return cards[i].OnDevice > cards[j].OnDevice
	})
	var adapterViews []map[string]any
	for _, a := range ads {
		adapterViews = append(adapterViews, map[string]any{"id": a.ID, "system_id": a.SystemID, "core": a.CoreName, "app": appName(a.CoreName), "battery_template": a.BatteryTemplate, "state_template": a.StateTemplate, "companions": a.Companions})
	}
	_, names := s.peers(ctx)
	var members []string
	for _, m := range d.Members {
		members = append(members, nameOr(names, m))
	}
	var fam []string
	for _, a := range ads {
		fam = appendUniq(fam, appFamily(a.CoreName, a.BatteryTemplate))
	}
	if fam == nil {
		fam = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"device": d, "icon": GuessIcon(d), "systems": cards, "adapters": adapterViews, "member_names": members, "apps": fam,
		"os":       effectiveOS(d),
		"deferred": s.e.Deferred()[id], "disabled": s.e.Disabled()[id],
		"companion": companion.GetStatus(ctx, q, id),
	})
}

// defaultCore is the app that receives a system's new games on a device when
// no app is chosen: the highest-priority folder (see engine.batteryTargets).
func defaultCore(ads []db.Adapter, sys string) string {
	best := ""
	bestP := 0
	for _, a := range ads {
		if a.SystemID != sys {
			continue
		}
		if best == "" || a.Priority > bestP {
			best, bestP = a.CoreName, a.Priority
		}
	}
	return best
}

// appFamily names the frontend an adapter belongs to (for device-level chips).
func appFamily(core, battery string) string {
	switch {
	case core == "pokedaisy":
		return "Pokedaisy"
	case strings.Contains(battery, "Saves/CurrentProfile/"):
		return "OnionOS"
	case strings.Contains(battery, "MUOS/save/"):
		return "muOS"
	}
	return "RetroArch"
}

// effectiveOS is the device's chosen OS, or the guess from its name.
func effectiveOS(d db.Device) string {
	if d.OS != "" {
		return d.OS
	}
	return profiles.GuessOS(d.DisplayName + " " + d.ID)
}

func appName(core string) string {
	if core == "pokedaisy" {
		return "Pokedaisy"
	}
	if c, ok := catalog.LookupID(core); ok && c.Dir != "" {
		return c.Dir
	}
	return core
}

func appendUniq(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

type gameRow struct {
	gameView
	Policy      db.Policy `json:"policy"`
	Override    bool      `json:"override"`
	OnDevice    bool      `json:"on_device"`
	LastSaved   int64     `json:"last_saved"`
	Revisions   int       `json:"revisions"`
	HasConflict bool      `json:"has_conflict"`
	Pending     bool      `json:"pending"`
	StatesCount int       `json:"states"`
}

// deviceSystemGames powers the system page for a device.
func (s *Server) deviceSystemGames(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	id, sys := r.PathValue("id"), r.PathValue("sys")
	subs, staged, _ := s.effectiveSubs(ctx, id)
	games, _ := db.ListGames(ctx, q)
	sync, _ := db.SyncStates(ctx, q, id, "")
	open, _ := db.ListConflicts(ctx, q, db.StatusOpen)
	onDev := map[string]bool{}
	for _, st := range sync {
		onDev[st.GameID] = true
	}
	conf := map[string]bool{}
	for _, c := range open {
		conf[c.GameID] = true
	}
	rows := []gameRow{}
	for _, g := range games {
		if g.SystemID != sys {
			continue
		}
		row := gameRow{gameView: gameView{Game: g, CoverURL: s.coverURL(g)}, Policy: db.EffectivePolicy(subs, id, g), OnDevice: onDev[g.ID], HasConflict: conf[g.ID], Pending: staged["game:"+g.ID]}
		for _, sb := range subs {
			if sb.GameID == g.ID {
				row.Override = true
			}
		}
		if revs, err := db.RevisionsForGame(ctx, q, g.ID); err == nil {
			row.Revisions = len(revs)
			for _, rv := range revs {
				if rv.SourceMtime > row.LastSaved {
					row.LastSaved = rv.SourceMtime
				}
				if rv.SaveType == db.SaveState {
					row.StatesCount++
				}
			}
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].OnDevice != rows[j].OnDevice {
			return rows[i].OnDevice
		}
		return rows[i].LastSaved > rows[j].LastSaved
	})
	sysName := sys
	if all, err := db.ListSystems(ctx, q); err == nil {
		for _, x := range all {
			if x.ID == sys {
				sysName = x.DisplayName
			}
		}
	}
	ads, _, _ := s.effectiveAdapters(ctx, id)
	var apps []map[string]any
	def := defaultCore(ads, sys)
	for _, a := range ads {
		if a.SystemID == sys {
			apps = append(apps, map[string]any{"id": a.CoreName, "name": appName(a.CoreName), "default": a.CoreName == def})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"system": map[string]string{"id": sys, "display_name": sysName}, "games": rows, "apps": apps})
}

// gameDetail powers the game page: every save part and state with history and
// which device holds what.
func (s *Server) gameDetail(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	gid := r.URL.Query().Get("id")
	g, err := db.GetGame(ctx, q, gid)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	revs, _ := db.RevisionsForGame(ctx, q, gid)
	active, _ := db.ActiveForGame(ctx, q, gid)
	sync, _ := db.SyncStates(ctx, q, "", gid)
	stems, _ := db.StemsForGame(ctx, q, g)
	devs, _ := db.ListDevices(ctx, q)
	devName := map[string]string{}
	devIcon := map[string]string{}
	for _, d := range devs {
		devName[d.ID] = d.DisplayName
		devIcon[d.ID] = GuessIcon(d)
	}
	type slotView struct {
		Key       db.SaveKey       `json:"key"`
		Label     string           `json:"label"`
		Active    string           `json:"active_sha256"`
		Revisions []revView        `json:"revisions"`
		Holders   []map[string]any `json:"holders"`
	}
	slots := map[string]*slotView{}
	var order []string
	for _, rv := range revs {
		k := rv.Key().String()
		sv := slots[k]
		if sv == nil {
			sv = &slotView{Key: rv.Key(), Label: slotLabel(rv.Key())}
			slots[k] = sv
			order = append(order, k)
		}
		sv.Revisions = append(sv.Revisions, s.revView(rv))
	}
	for _, a := range active {
		if sv := slots[a.SaveKey.String()]; sv != nil {
			sv.Active = a.ActiveSHA256
		}
	}
	for _, st := range sync {
		k := db.SaveKey{GameID: st.GameID, SaveType: st.SaveType, CoreName: st.CoreName, Slot: st.Slot}.String()
		if sv := slots[k]; sv != nil {
			sv.Holders = append(sv.Holders, map[string]any{"device_id": st.DeviceID, "name": devName[st.DeviceID], "icon": devIcon[st.DeviceID],
				"sha256": st.SHA256, "current": st.SHA256 == sv.Active, "synced_at": st.SyncedAt})
		}
	}
	out := []slotView{}
	sort.SliceStable(order, func(i, j int) bool { return slotSort(slots[order[i]].Key) < slotSort(slots[order[j]].Key) })
	for _, k := range order {
		out = append(out, *slots[k])
	}
	cs, _ := db.ListConflicts(ctx, q, "all")
	var mine []db.Conflict
	for _, c := range cs {
		if c.GameID == gid {
			mine = append(mine, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"game": gameView{Game: g, CoverURL: s.coverURL(g), Aliases: stems[1:]}, "slots": out, "conflicts": mine, "device_names": devName})
}

func slotLabel(k db.SaveKey) string {
	if p := k.PartOf(); p != "" {
		return "Companion: " + p
	}
	if k.SaveType == db.SaveBattery {
		return "Battery save"
	}
	app := appName(db.CoreBase(k.CoreName))
	if f := db.CoreFormat(k.CoreName); f != "" {
		if _, v, ok := formats.SplitFormat(f); ok {
			app += " (format v" + strconv.Itoa(v) + ")"
		}
	}
	switch k.Slot {
	case db.SlotAuto:
		return app + " · auto state"
	default:
		return app + " · state slot " + itoa(k.Slot)
	}
}

func slotSort(k db.SaveKey) string {
	switch {
	case k.SaveType == db.SaveBattery && k.PartOf() == "":
		return "0"
	case k.SaveType == db.SaveBattery:
		return "1" + k.CoreName
	}
	return "2" + k.CoreName + itoa(k.Slot+1000)
}

func itoa(i int) string { return strconv.Itoa(i) }

// activity lists recent revisions across all games.
func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	revs, _ := db.RecentRevisions(ctx, q, 40)
	games := map[string]db.Game{}
	if all, err := db.ListGames(ctx, q); err == nil {
		for _, g := range all {
			games[g.ID] = g
		}
	}
	devs, _ := db.ListDevices(ctx, q)
	names := map[string]string{}
	for _, d := range devs {
		names[d.ID] = d.DisplayName
	}
	out := []map[string]any{}
	for _, rv := range revs {
		g := games[rv.GameID]
		out = append(out, map[string]any{"revision": s.revView(rv), "game": g.CanonicalStem, "system_id": g.SystemID, "label": slotLabel(rv.Key()),
			"device": names[rv.SourceDeviceID]})
	}
	writeJSON(w, http.StatusOK, out)
}
