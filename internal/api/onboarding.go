package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"savehub/internal/catalog"
	"savehub/internal/companion"
	"savehub/internal/db"
	"savehub/internal/discover"
	"savehub/internal/engine"
	"savehub/internal/migrate"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
)

// ---------- setup wizard state ----------

type obSyncthing struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	HubID   string `json:"hub_id,omitempty"`
	HubName string `json:"hub_name,omitempty"`
}

type obDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	OS        string `json:"os"`
	Icon      string `json:"icon"`
	PeerID    string `json:"peer_id,omitempty"`
	Connected bool   `json:"connected"`
	Folders   int    `json:"folders"`
	Apps      int    `json:"apps"`
	Companion bool   `json:"companion"`
	Direct    bool   `json:"direct"`
}

type obMember struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Move      string `json:"move,omitempty"`       // split job status ("" = still shared)
	NewDevice string `json:"new_device,omitempty"` // device created by the move
}

type obGroup struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Members []obMember `json:"members"`
}

type obPeer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Address   string `json:"address,omitempty"`
	Pending   bool   `json:"pending"` // asked to connect; not yet added to the hub's Syncthing
	Time      int64  `json:"time,omitempty"`
}

// onboarding powers the setup wizard: everything it needs in one poll.
func (s *Server) onboarding(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(ctxOf(r), 8*time.Second)
	defer cancel()
	q := s.e.Store().DB
	out := map[string]any{"dry_run": s.e.Config().DryRun}
	sy := obSyncthing{}
	switch {
	case s.st == nil:
		sy.Error = "SaveHub isn't connected to Syncthing. Set SYNCTHING_URL and SYNCTHING_API_KEY, then restart SaveHub."
	default:
		if err := s.st.Ping(ctx); err != nil {
			sy.Error = "SaveHub can't reach Syncthing: " + err.Error()
		} else if id, err := s.st.MyID(ctx); err != nil {
			sy.Error = err.Error()
		} else {
			sy.OK, sy.HubID = true, id
			sy.HubName = s.st.DeviceName(ctx, id)
		}
	}
	out["syncthing"] = sy
	if sy.OK {
		out["hub_path"] = migrate.DetectHubPath(ctx, q, s.st, s.e.Config().DevicesDir)
	}

	devs, _ := db.ListDevices(ctx, q)
	conns := map[string]syncthing.Connection{}
	names := map[string]string{}
	if sy.OK {
		conns, _ = s.st.Connections(ctx)
		if cfg, err := s.st.Devices(ctx); err == nil {
			for _, d := range cfg {
				names[d.DeviceID] = d.Name
			}
		}
	}
	jobs, _ := db.ListSplitJobs(ctx, q)
	linked := map[string]bool{}
	devices := []obDevice{}
	groups := []obGroup{}
	for _, d := range devs {
		peer := s.devicePeer(ctx, d)
		for _, m := range d.Members {
			linked[m] = true
		}
		if peer != "" {
			linked[peer] = true
		}
		ps, _ := profiles.Load(ctx, q, d.ID)
		cs := companion.GetStatus(ctx, q, d.ID)
		od := obDevice{ID: d.ID, Name: d.DisplayName, Kind: d.Kind, OS: effectiveOS(d), Icon: GuessIcon(d), PeerID: peer,
			Connected: conns[peer].Connected, Folders: len(d.Folders), Apps: len(ps), Companion: cs.Paired, Direct: cs.SyncMode == companion.SyncModeDirect}
		if od.Kind == "" {
			od.Kind = "device"
		}
		devices = append(devices, od)
		if d.IsShared() {
			g := obGroup{ID: d.ID, Name: d.DisplayName, Members: []obMember{}}
			for _, m := range d.Members {
				om := obMember{ID: m, Name: nameOr(names, m), Connected: conns[m].Connected}
				for _, j := range jobs {
					if j.GroupDeviceID == d.ID && j.MemberSyncthing == m {
						om.Move, om.NewDevice = j.Status, j.NewDeviceID
					}
				}
				g.Members = append(g.Members, om)
			}
			// Members already moved out are no longer in d.Members; show them as done.
			for _, j := range jobs {
				if j.GroupDeviceID == d.ID && !containsID(d.Members, j.MemberSyncthing) {
					g.Members = append(g.Members, obMember{ID: j.MemberSyncthing, Name: nameOr(names, j.MemberSyncthing),
						Connected: conns[j.MemberSyncthing].Connected, Move: j.Status, NewDevice: j.NewDeviceID})
				}
			}
			groups = append(groups, g)
		}
	}
	for _, j := range jobs {
		linked[j.MemberSyncthing] = true
	}
	out["devices"], out["shared"] = devices, groups

	ignored, _ := db.ListIgnoredPeers(ctx, q)
	isIgnored := map[string]bool{}
	for _, p := range ignored {
		isIgnored[p.ID] = true
	}
	peers := []obPeer{}
	if sy.OK {
		if pend, err := s.st.PendingDevices(ctx); err == nil {
			for _, p := range pend {
				if isIgnored[p.ID] || linked[p.ID] {
					continue
				}
				peers = append(peers, obPeer{ID: p.ID, Name: p.Name, Address: hostOf(p.Address), Pending: true, Time: p.Time.Unix()})
			}
		}
		if cfg, err := s.st.Devices(ctx); err == nil {
			for _, d := range cfg {
				if d.DeviceID == sy.HubID || isIgnored[d.DeviceID] || linked[d.DeviceID] {
					continue
				}
				c := conns[d.DeviceID]
				peers = append(peers, obPeer{ID: d.DeviceID, Name: d.Name, Connected: c.Connected, Address: hostOf(c.Address)})
			}
		}
	}
	out["peers"] = peers
	writeJSON(w, http.StatusOK, out)
}

func containsID(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// hostOf strips the scheme and port from a Syncthing address.
func hostOf(addr string) string {
	a := addr
	if i := strings.Index(a, "://"); i >= 0 {
		a = a[i+3:]
	}
	if h, _, err := net.SplitHostPort(a); err == nil {
		return h
	}
	return a
}

// devicePeer is the Syncthing device behind a (non-shared) SaveHub device.
func (s *Server) devicePeer(ctx context.Context, d db.Device) string {
	if d.IsShared() {
		return ""
	}
	if len(d.Members) == 1 {
		return d.Members[0]
	}
	if s.st != nil {
		my, _ := s.st.MyID(ctx)
		for _, f := range d.Folders {
			if cfg, err := s.st.FolderConfig(ctx, f.FolderID); err == nil {
				for _, fd := range cfg.Devices {
					if fd.DeviceID != my {
						return fd.DeviceID
					}
				}
			}
		}
	}
	return companion.GetStatus(ctx, s.e.Store().DB, d.ID).SyncthingID
}

// ---------- add a device ----------

func (s *Server) onboardDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		OS          string `json:"os"`
		Icon        string `json:"icon"`
		SyncthingID string `json:"syncthing_id"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("DRY_RUN is enabled; adding devices is disabled"))
		return
	}
	ctx := ctxOf(r)
	q := s.e.Store().DB
	req.Name = strings.TrimSpace(req.Name)
	req.SyncthingID = strings.ToUpper(strings.TrimSpace(req.SyncthingID))
	if req.Name == "" && req.SyncthingID != "" && s.st != nil {
		req.Name = s.st.DeviceName(ctx, req.SyncthingID)
	}
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, errors.New("give the device a name"))
		return
	}
	devs, _ := db.ListDevices(ctx, q)
	taken := map[string]bool{}
	for _, d := range devs {
		taken[d.ID] = true
		if req.SyncthingID != "" && (containsID(d.Members, req.SyncthingID) || s.devicePeer(ctx, d) == req.SyncthingID) {
			writeJSON(w, http.StatusOK, d) // already set up: continue with it
			return
		}
	}
	base := engine.Slug(req.Name)
	if base == "" {
		base = "device"
	}
	id := base
	for i := 2; taken[id]; i++ {
		id = fmt.Sprintf("%s_%d", base, i)
	}
	hp := migrate.HubPath{}
	if s.st != nil {
		hp = migrate.DetectHubPath(ctx, q, s.st, s.e.Config().DevicesDir)
	}
	if hp.RootBase == "" {
		if st, err := os.Stat(filepath.Join(s.e.Config().DevicesDir, "savehub")); err == nil && st.IsDir() {
			hp.RootBase = "savehub"
		}
	}
	d := db.Device{ID: id, DisplayName: req.Name, RootPath: hp.NewDeviceRoot(id), Kind: "device", OS: req.OS, Icon: req.Icon}
	if req.SyncthingID != "" {
		if s.st == nil {
			writeErr(w, http.StatusBadRequest, errors.New("syncthing not configured"))
			return
		}
		if err := s.st.AddDevice(ctx, req.SyncthingID, req.Name); err != nil {
			writeErr(w, http.StatusBadGateway, fmt.Errorf("add device to Syncthing: %w", err))
			return
		}
		d.Members = []string{req.SyncthingID}
	}
	_ = os.MkdirAll(filepath.Join(s.e.Config().DevicesDir, filepath.FromSlash(d.RootPath)), 0o775)
	if err := db.UpsertDevice(ctx, q, d); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if req.OS != "" {
		db.SetDeviceOS(ctx, q, id, req.OS)
	}
	s.reload(r)
	s.log.Info("device added", "device", id, "syncthing", req.SyncthingID)
	writeJSON(w, http.StatusOK, d)
}

// dismissPeer forgets a pending connection request (and optionally ignores the device).
func (s *Server) dismissPeer(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		writeErr(w, http.StatusBadRequest, errors.New("syncthing not configured"))
		return
	}
	id := r.PathValue("id")
	if err := s.st.DismissPendingDevice(ctxOf(r), id); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- a device's connection ----------

type connFolder struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	SubPath    string  `json:"sub_path"`
	Kind       string  `json:"kind,omitempty"` // saves | states | files
	App        string  `json:"app,omitempty"`
	State      string  `json:"state"` // accepted | waiting | offline | missing
	Completion float64 `json:"completion"`
}

// deviceConnection reports how a device is connected and which of its
// folders the device has accepted, for the device setup steps.
func (s *Server) deviceConnection(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(ctxOf(r), 8*time.Second)
	defer cancel()
	q := s.e.Store().DB
	d, err := db.GetDevice(ctx, q, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	peer := s.devicePeer(ctx, d)
	cs := companion.GetStatus(ctx, q, d.ID)
	out := map[string]any{"peer_id": peer, "companion": cs, "folders": []connFolder{}, "offers": []syncthing.PendingFolder{}}
	if s.st == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	my, _ := s.st.MyID(ctx)
	out["hub_id"], out["hub_name"] = my, s.st.DeviceName(ctx, my)
	conns, _ := s.st.Connections(ctx)
	c := conns[peer]
	out["connected"], out["address"], out["peer_name"] = c.Connected, hostOf(c.Address), s.st.DeviceName(ctx, peer)
	if h := hostOf(c.Address); h != "" && c.Connected {
		out["gui_url"] = "http://" + net.JoinHostPort(h, "8384")
	}
	// Label each folder with the app directory it serves.
	ps, _ := profiles.Load(ctx, q, d.ID)
	dirApp := map[string]migrate.ProfileDir{}
	dirName := map[string]string{}
	for _, p := range ps {
		name := p.Layout
		if l, ok := profiles.LayoutByID(p.Layout); ok {
			name = l.Name
		}
		for _, pd := range migrate.ProfileDirs(p) {
			dirApp[pd.Sub], dirName[pd.Sub] = pd, name
		}
	}
	folders := []connFolder{}
	for _, f := range d.Folders {
		cf := connFolder{ID: f.FolderID, SubPath: f.SubPath, State: "missing"}
		if pd, ok := dirApp[strings.Trim(f.SubPath, "/")]; ok {
			cf.Kind, cf.App = pd.Kind, dirName[pd.Sub]
		}
		if cfg, err := s.st.FolderConfig(ctx, f.FolderID); err == nil {
			cf.Label = cfg.Label
			cf.State = "waiting"
			if peer != "" {
				if comp, err := s.st.Completion(ctx, f.FolderID, peer); err == nil {
					cf.Completion = comp.Completion
					switch {
					case comp.RemoteState == "valid":
						cf.State = "accepted"
					case !c.Connected:
						cf.State = "offline"
					}
				}
			} else if d.IsShared() {
				cf.State = "accepted"
			}
		}
		folders = append(folders, cf)
	}
	out["folders"] = folders
	if peer != "" {
		if pend, err := s.st.PendingFolders(ctx); err == nil {
			offers := []syncthing.PendingFolder{}
			for _, p := range pend {
				if p.OfferedBy == peer {
					offers = append(offers, p)
				}
			}
			out["offers"] = offers
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// acceptFolder adds a folder the device offered to the hub, inside the device's root.
func (s *Server) acceptFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderID string `json:"folder_id"`
		Label    string `json:"label"`
		SubPath  string `json:"sub_path"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.st == nil || s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("syncthing not configured or DRY_RUN enabled"))
		return
	}
	ctx := ctxOf(r)
	q := s.e.Store().DB
	d, err := db.GetDevice(ctx, q, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	peer := s.devicePeer(ctx, d)
	if peer == "" || req.FolderID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("device has no Syncthing connection or folder missing"))
		return
	}
	sub, err := db.CleanSubPath(req.SubPath)
	if err != nil || sub == "" {
		sub = engine.Slug(req.Label)
		if sub == "" {
			sub = engine.Slug(req.FolderID)
		}
	}
	for _, f := range d.Folders {
		if f.FolderID == req.FolderID {
			writeJSON(w, http.StatusOK, d)
			return
		}
	}
	hp := migrate.DetectHubPath(ctx, q, s.st, s.e.Config().DevicesDir)
	if !hp.Found {
		writeErr(w, http.StatusBadRequest, errors.New("SaveHub can't tell where Syncthing keeps its folders yet; set SYNCTHING_DEVICES_PATH"))
		return
	}
	rel := path.Join(d.RootPath, sub)
	_ = os.MkdirAll(filepath.Join(s.e.Config().DevicesDir, filepath.FromSlash(rel)), 0o775)
	label := req.Label
	if label == "" {
		label = req.FolderID
	}
	if _, err := s.st.FolderConfig(ctx, req.FolderID); err != nil {
		if err := s.st.AddFolder(ctx, syncthing.NewFolder{ID: req.FolderID, Label: label, Path: hp.SyncthingPath(rel), DeviceIDs: []string{peer}}); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	d.Folders = append(d.Folders, db.DeviceFolder{FolderID: req.FolderID, SubPath: sub})
	if err := db.UpsertDevice(ctx, q, d); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.reload(r)
	s.e.RescanDevice(d.ID, true)
	writeJSON(w, http.StatusOK, d)
}

// ---------- what syncs where ----------

type compatApp struct {
	Device string `json:"device,omitempty"`
	App    string `json:"app"`
	Ext    string `json:"ext,omitempty"`
}

type compatState struct {
	App        string      `json:"app"`
	SharedWith []string    `json:"shared_with"`
	NotWith    []compatApp `json:"not_with"`
}

type compatSystem struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	SavesHere  []compatApp   `json:"saves_here"`
	SavesOther []compatApp   `json:"saves_elsewhere"`
	Notes      []string      `json:"notes"`
	States     []compatState `json:"states"`
	Syncing    bool          `json:"syncing"` // this device syncs (some of) the system
}

// syncingSystems reports which systems a device syncs at all: a system rule
// that includes something, or at least one picked game.
func syncingSystems(ctx context.Context, q db.DBTX, deviceID string, gameSys map[string]string) map[string]bool {
	out := map[string]bool{}
	subs, _ := db.ListSubscriptions(ctx, q, deviceID)
	for _, sb := range subs {
		if sb.Mode != "include" || !(sb.SyncBattery || sb.SyncStates) {
			continue
		}
		if sb.GameID == "" {
			out[sb.SystemID] = true
		} else if sys := gameSys[sb.GameID]; sys != "" {
			out[sys] = true
		}
	}
	return out
}

// deviceCompat explains, per system, what this device's apps exchange with
// every other device: battery saves (with any safe conversion) and states.
func (s *Server) deviceCompat(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	id := r.PathValue("id")
	mine, _, err := s.effectiveAdapters(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	devs, _ := db.ListDevices(ctx, q)
	gameSys := map[string]string{}
	if games, err := db.ListGames(ctx, q); err == nil {
		for _, g := range games {
			gameSys[g.ID] = g.SystemID
		}
	}
	syncing := syncingSystems(ctx, q, id, gameSys)
	type other struct {
		name string
		ads  []db.Adapter
	}
	var others []other
	for _, d := range devs {
		if d.ID == id {
			continue
		}
		// Only what the other device actually syncs can be exchanged with it.
		on := syncingSystems(ctx, q, d.ID, gameSys)
		all, _ := db.AdaptersForDevice(ctx, q, d.ID)
		var ads []db.Adapter
		for _, a := range all {
			if on[a.SystemID] {
				ads = append(ads, a)
			}
		}
		others = append(others, other{d.DisplayName, ads})
	}
	sysName := map[string]string{}
	if all, err := db.ListSystems(ctx, q); err == nil {
		for _, x := range all {
			sysName[x.ID] = x.DisplayName
		}
	}
	bySys := map[string]*compatSystem{}
	var order []string
	for _, a := range mine {
		cs := bySys[a.SystemID]
		if cs == nil {
			cs = &compatSystem{ID: a.SystemID, Name: sysName[a.SystemID], Syncing: syncing[a.SystemID], SavesHere: []compatApp{}, SavesOther: []compatApp{}, Notes: []string{}, States: []compatState{}}
			bySys[a.SystemID] = cs
			order = append(order, a.SystemID)
		}
		cs.SavesHere = appendApp(cs.SavesHere, compatApp{App: appName(a.CoreName), Ext: a.BatteryExt})
	}
	for _, sys := range order {
		cs := bySys[sys]
		exts := map[string]bool{}
		for _, a := range cs.SavesHere {
			exts[strings.ToLower(a.Ext)] = true
		}
		for _, o := range others {
			for _, a := range o.ads {
				if a.SystemID == sys {
					cs.SavesOther = appendApp(cs.SavesOther, compatApp{Device: o.name, App: appName(a.CoreName), Ext: a.BatteryExt})
					exts[strings.ToLower(a.BatteryExt)] = true
				}
			}
		}
		if len(exts) > 1 {
			var es []string
			for e := range exts {
				if e != "" {
					es = append(es, e)
				}
			}
			sort.Strings(es)
			cs.Notes = append(cs.Notes, fmt.Sprintf("%s files hold the same data; SaveHub just renames them for each app.", strings.Join(es, ", ")))
		}
		if exts[".dsv"] {
			cs.Notes = append(cs.Notes, "DeSmuME .dsv saves carry an extra footer: SaveHub removes it when storing and puts the device's own footer back when writing.")
		}
		// States: only the same emulator can load them.
		for _, a := range mine {
			if a.SystemID != sys || a.StateTemplate == "" {
				continue
			}
			st := compatState{App: appName(a.CoreName), SharedWith: []string{}, NotWith: []compatApp{}}
			if containsState(cs.States, st.App) {
				continue
			}
			for _, o := range others {
				same, diff := false, ""
				for _, b := range o.ads {
					if b.SystemID != sys || b.StateTemplate == "" {
						continue
					}
					if db.CoreBase(b.CoreName) == db.CoreBase(a.CoreName) {
						same = true
					} else if diff == "" {
						diff = appName(b.CoreName)
					}
				}
				switch {
				case same:
					st.SharedWith = append(st.SharedWith, o.name)
				case diff != "":
					st.NotWith = appendApp(st.NotWith, compatApp{Device: o.name, App: diff})
				}
			}
			cs.States = append(cs.States, st)
		}
	}
	out := []compatSystem{}
	sort.Strings(order)
	for _, sys := range order {
		out = append(out, *bySys[sys])
	}
	writeJSON(w, http.StatusOK, map[string]any{"systems": out})
}

func appendApp(xs []compatApp, v compatApp) []compatApp {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

func containsState(xs []compatState, app string) bool {
	for _, x := range xs {
		if x.App == app {
			return true
		}
	}
	return false
}

// defaultCores are used for a fresh RetroArch install when no other device
// shows which cores the user prefers.
var defaultCores = []string{"mGBA", "Gambatte", "FCEUmm", "Snes9x", "Mupen64Plus-Next", "SwanStation", "melonDS DS", "Genesis Plus GX", "PicoDrive", "Beetle PCE Fast", "Flycast", "Beetle Saturn"}

// recommendApps builds ready-to-use app profiles for the chosen apps: what
// SaveHub detects in the device's folders first, else the cores the user's
// other devices use (so states can move between them), else sensible defaults.
func (s *Server) recommendApps(w http.ResponseWriter, r *http.Request) {
	ctx := ctxOf(r)
	q := s.e.Store().DB
	d, err := db.GetDevice(ctx, q, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	var layouts []string
	for _, l := range strings.Split(r.URL.Query().Get("layouts"), ",") {
		if l = strings.TrimSpace(l); l != "" {
			layouts = append(layouts, l)
		}
	}
	detected := discover.DetectOne(s.e.Config().DevicesDir, d).Profiles
	// Cores other devices use, per layout family.
	used := map[string][]profiles.Core{}
	if devs, err := db.ListDevices(ctx, q); err == nil {
		for _, o := range devs {
			if o.ID == d.ID {
				continue
			}
			ps, _ := profiles.Load(ctx, q, o.ID)
			for _, p := range ps {
				fam := layoutFamily(p.Layout)
				for _, c := range p.Cores {
					dup := false
					for _, x := range used[fam] {
						if x.Core == c.Core {
							dup = true
						}
					}
					if !dup {
						used[fam] = append(used[fam], c)
					}
				}
			}
		}
	}
	out := []profiles.Profile{}
	takenRoot := false
	for _, lid := range layouts {
		l, ok := profiles.LayoutByID(lid)
		if !ok {
			continue
		}
		var p *profiles.Profile
		for i := range detected {
			if detected[i].Layout == lid {
				p = &detected[i]
			}
		}
		if p == nil {
			np := profiles.Profile{Layout: lid, Cores: []profiles.Core{}}
			switch {
			case lid == "pokedaisy":
				np.Cores = []profiles.Core{{Core: "pokedaisy", Systems: []string{"gba", "gb", "gbc"}, Ext: ".sav"}}
			case len(used[layoutFamily(lid)]) > 0:
				np.Cores = append(np.Cores, used[layoutFamily(lid)]...)
			default:
				for _, dir := range defaultCores {
					if c, ok := catalog.Cores[strings.ToLower(dir)]; ok {
						np.Cores = append(np.Cores, profiles.Core{Dir: c.Dir, Core: c.ID, Systems: c.Systems, Ext: ".srm", Companions: c.Companions})
					}
				}
			}
			if l.Flat && lid != "pokedaisy" {
				// Unsorted RetroArch: one folder for every system.
				var syss []string
				for _, c := range np.Cores {
					for _, x := range c.Systems {
						if !containsID(syss, x) {
							syss = append(syss, x)
						}
					}
				}
				np.Cores = []profiles.Core{{Core: "retroarch", Systems: syss, Ext: ".srm"}}
			}
			p = &np
		}
		// One app may sit at the device root; others get their own folder.
		if p.Base == "" {
			if takenRoot {
				p.Base = lid
			}
			takenRoot = true
		}
		out = append(out, *p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": out, "detected": len(detected) > 0})
}

func layoutFamily(id string) string {
	if strings.HasPrefix(id, "retroarch") || id == "onion" || id == "muos" {
		return "retroarch"
	}
	return id
}

// linkPeer connects an existing SaveHub device to a Syncthing device (adding
// it to the hub's Syncthing if needed), then provisions its app folders.
func (s *Server) linkPeer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SyncthingID string `json:"syncthing_id"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.st == nil || s.e.Config().DryRun {
		writeErr(w, http.StatusBadRequest, errors.New("syncthing not configured or DRY_RUN enabled"))
		return
	}
	ctx := ctxOf(r)
	q := s.e.Store().DB
	d, err := db.GetDevice(ctx, q, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if d.IsShared() {
		writeErr(w, http.StatusBadRequest, errors.New("a shared folder group can't be linked to one device"))
		return
	}
	sid := strings.ToUpper(strings.TrimSpace(req.SyncthingID))
	if len(sid) < 50 {
		writeErr(w, http.StatusBadRequest, errors.New("that doesn't look like a Syncthing device ID"))
		return
	}
	if err := s.st.AddDevice(ctx, sid, d.DisplayName); err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Errorf("add device to Syncthing: %w", err))
		return
	}
	d.Members = []string{sid}
	if err := db.UpsertDevice(ctx, q, d); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if ps, err := profiles.Load(ctx, q, d.ID); err == nil && len(ps) > 0 {
		if _, err := migrate.EnsureProfileFolders(ctx, s.e.Store(), s.st, s.e.Config().DevicesDir, d.ID, ps); err != nil {
			s.log.Warn("provision app folders", "device", d.ID, "err", err)
		}
	}
	s.reload(r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
