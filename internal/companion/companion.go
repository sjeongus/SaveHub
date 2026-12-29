// Package companion serves the SaveHub Android companion app: pairing with a
// one-time code, a per-device "plan" (which Syncthing folders the device
// should have and where), and reports (installed apps, local folder state).
//
// The app does the on-device part that stock Syncthing cannot do by itself:
// accept SaveHub's folders at the right local paths and leave old shared
// folders, through the device's own Syncthing REST API.
package companion

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"path"
	"sort"
	"strings"
	"time"

	"savehub/internal/db"
	"savehub/internal/profiles"
	"savehub/internal/syncthing"
)

// KnownPackages maps Android package names to SaveHub apps (layout ids).
var KnownPackages = map[string]string{
	"com.retroarch":         "retroarch",
	"com.retroarch.aarch64": "retroarch",
	"com.retroarch.ra32":    "retroarch",
	"com.pokedaisy.app":     "pokedaisy",
}

// AndroidRoots are the usual locations of each app's data on Android shared storage.
var AndroidRoots = map[string]string{
	"retroarch":      "/storage/emulated/0/RetroArch",
	"retroarch-flat": "/storage/emulated/0/RetroArch",
	"pokedaisy":      "/storage/emulated/0/Pokedaisy",
}

// ErrInvalidCode is returned for unknown or expired pairing codes.
var ErrInvalidCode = errors.New("pairing code is invalid or expired")

const (
	SyncModeSyncthing = "syncthing"
	SyncModeDirect    = "direct"
)

// NormalizeSyncMode returns "direct" or "syncthing" (defaulting to "syncthing").
func NormalizeSyncMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), SyncModeDirect) {
		return SyncModeDirect
	}
	return SyncModeSyncthing
}

// NewCode creates a 6-digit pairing code for a device.
func NewCode(ctx context.Context, q db.DBTX, deviceID string) (string, int64, error) {
	if _, err := db.GetDevice(ctx, q, deviceID); err != nil {
		return "", 0, err
	}
	q.ExecContext(ctx, `DELETE FROM companion_codes WHERE expires_at < ? OR device_id=?`, time.Now().Unix(), deviceID)
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", 0, err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	exp := time.Now().Add(10 * time.Minute).Unix()
	_, err = q.ExecContext(ctx, `INSERT OR REPLACE INTO companion_codes(code, device_id, expires_at) VALUES(?,?,?)`, code, deviceID, exp)
	return code, exp, err
}

// PairRequest is sent by the app.
type PairRequest struct {
	Code          string   `json:"code"`
	SyncthingID   string   `json:"syncthing_device_id"`
	Model         string   `json:"model"`
	OS            string   `json:"os,omitempty"` // slot sends "linux"; the Android app sends nothing
	OSVersion     string   `json:"os_version"`
	InstalledApps []string `json:"installed_packages"`
	SyncMode      string   `json:"sync_mode,omitempty"`
}

// PairResult is returned to the app.
type PairResult struct {
	Token      string `json:"token"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
}

// Pair redeems a code. If Syncthing is reachable and the device already has
// folders, the app's Syncthing device must be one the hub shares them with
// (or the member being moved out of a shared group).
func Pair(ctx context.Context, store *db.Store, st *syncthing.Client, req PairRequest) (PairResult, error) {
	q := store.DB
	code := strings.TrimSpace(req.Code)
	var deviceID string
	var exp int64
	err := q.QueryRowContext(ctx, `SELECT device_id, expires_at FROM companion_codes WHERE code=?`, code).Scan(&deviceID, &exp)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && exp < time.Now().Unix()) {
		return PairResult{}, ErrInvalidCode
	}
	if err != nil {
		return PairResult{}, err
	}
	d, err := db.GetDevice(ctx, q, deviceID)
	if err != nil {
		return PairResult{}, err
	}
	if req.SyncthingID != "" && st != nil {
		if expected := expectedPeers(ctx, store, st, d); len(expected) > 0 && !expected[req.SyncthingID] {
			return PairResult{}, fmt.Errorf("this device's Syncthing (%s) is not the device SaveHub syncs %q with", short(req.SyncthingID), d.DisplayName)
		}
	}
	buf := make([]byte, 32)
	rand.Read(buf)
	token := hex.EncodeToString(buf)
	inst, _ := json.Marshal(req.InstalledApps)
	mode := NormalizeSyncMode(req.SyncMode)
	now := time.Now().Unix()
	err = store.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO companions(device_id, token_sha256, syncthing_id, model, os_version, installed_json, sync_mode, paired_at, last_seen)
			VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(device_id) DO UPDATE SET token_sha256=excluded.token_sha256, syncthing_id=excluded.syncthing_id,
			model=excluded.model, os_version=excluded.os_version, installed_json=excluded.installed_json, sync_mode=excluded.sync_mode, paired_at=excluded.paired_at, last_seen=excluded.last_seen`,
			d.ID, hash(token), req.SyncthingID, req.Model, req.OSVersion, string(inst), mode, now, now); err != nil {
			return err
		}
		// Only slot names its OS, so that settles what the device runs, even if it was marked as something else.
		if d.OS == "" || req.OS == "linux" {
			os := "android"
			if req.OS == "linux" {
				os = "slot"
			}
			if err := db.SetDeviceOS(ctx, tx, d.ID, os); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM companion_codes WHERE code=?`, code)
		return err
	})
	if err != nil {
		return PairResult{}, err
	}
	return PairResult{Token: token, DeviceID: d.ID, DeviceName: d.DisplayName}, nil
}

func expectedPeers(ctx context.Context, store *db.Store, st *syncthing.Client, d db.Device) map[string]bool {
	out := map[string]bool{}
	my, _ := st.MyID(ctx)
	for _, f := range d.Folders {
		if cfg, err := st.FolderConfig(ctx, f.FolderID); err == nil {
			for _, x := range cfg.Devices {
				if x.DeviceID != my {
					out[x.DeviceID] = true
				}
			}
		}
	}
	for _, m := range d.Members {
		out[m] = true
	}
	if jobs, err := db.ListSplitJobs(ctx, store.DB); err == nil {
		for _, j := range jobs {
			if j.NewDeviceID == d.ID {
				out[j.MemberSyncthing] = true
			}
		}
	}
	return out
}

// Authenticate resolves a bearer token to its device.
func Authenticate(ctx context.Context, q db.DBTX, token string) (string, error) {
	var dev string
	err := q.QueryRowContext(ctx, `SELECT device_id FROM companions WHERE token_sha256=?`, hash(token)).Scan(&dev)
	if err != nil {
		return "", errors.New("not paired")
	}
	q.ExecContext(ctx, `UPDATE companions SET last_seen=? WHERE device_id=?`, time.Now().Unix(), dev)
	return dev, nil
}

// PlanFolder is one Syncthing folder the device should have.
type PlanFolder struct {
	FolderID      string `json:"folder_id"`
	Label         string `json:"label"`
	SubPath       string `json:"sub_path,omitempty"`
	App           string `json:"app,omitempty"`  // layout id (retroarch, pokedaisy, …)
	Role          string `json:"role,omitempty"` // saves | states | data
	SuggestedPath string `json:"suggested_path,omitempty"`
	Replaces      string `json:"replaces_folder_id,omitempty"` // old shared folder this one takes over from
}

// PlanRemove is an old folder the device should leave (files stay).
type PlanRemove struct {
	FolderID string `json:"folder_id"`
	Label    string `json:"label"`
	Reason   string `json:"reason"`
}

// DirectRoot describes one local app/folder directory to link via SAF in Direct Sync mode.
type DirectRoot struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	App           string `json:"app,omitempty"`
	SubPath       string `json:"sub_path"`
	SuggestedPath string `json:"suggested_path,omitempty"`
	// Parts are the folders that can be linked instead of the root, for apps
	// set to keep saves and states in different places. Older apps ignore them.
	Parts []DirectRoot `json:"parts,omitempty"`
}

// rootParts splits an app root into its saves and states folders.
func rootParts(r DirectRoot) []DirectRoot {
	l, ok := profiles.LayoutByID(r.App)
	if !ok || l.Saves == "" || l.States == "" || l.Saves == l.States {
		return nil
	}
	part := func(kind, label, dir string) DirectRoot {
		p := DirectRoot{ID: r.ID + "/" + kind, Label: r.Label + " " + label, App: r.App, SubPath: path.Join(r.SubPath, dir)}
		if r.SuggestedPath != "" {
			p.SuggestedPath = path.Join(r.SuggestedPath, dir)
		}
		return p
	}
	return []DirectRoot{part("saves", "saves", l.Saves), part("states", "save states", l.States)}
}

// Plan is what the device should look like.
type Plan struct {
	DeviceID      string       `json:"device_id"`
	DeviceName    string       `json:"device_name"`
	HubID         string       `json:"hub_syncthing_id"`
	HubName       string       `json:"hub_name"`
	SyncMode      string       `json:"sync_mode,omitempty"`
	Folders       []PlanFolder `json:"folders"`
	Remove        []PlanRemove `json:"remove_folders"`
	DirectRoots   []DirectRoot `json:"direct_roots"`
	Apps          []string     `json:"apps"`
	Systems       []string     `json:"systems"`
	GamesCount    int          `json:"games_count"`
	OpenConflicts int          `json:"open_conflicts"`
	SplitPending  bool         `json:"split_pending"`
	SyncthingOK   bool         `json:"syncthing_ok"`
}

// BuildPlan computes the plan for a device.
func BuildPlan(ctx context.Context, store *db.Store, st *syncthing.Client, deviceID string) (Plan, error) {
	q := store.DB
	d, err := db.GetDevice(ctx, q, deviceID)
	if err != nil {
		return Plan{}, err
	}
	syncMode := SyncModeSyncthing
	var dbMode sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT sync_mode FROM companions WHERE device_id=?`, d.ID).Scan(&dbMode); err == nil && dbMode.String != "" {
		syncMode = NormalizeSyncMode(dbMode.String)
	}
	p := Plan{
		DeviceID:    d.ID,
		DeviceName:  d.DisplayName,
		HubName:     "SaveHub",
		SyncMode:    syncMode,
		Folders:     []PlanFolder{},
		Remove:      []PlanRemove{},
		DirectRoots: []DirectRoot{},
		Apps:        []string{},
		Systems:     []string{},
	}
	if st != nil {
		if id, err := st.MyID(ctx); err == nil {
			p.HubID, p.SyncthingOK = id, true
		}
	}
	profs, _ := profiles.Load(ctx, q, d.ID)
	for _, pr := range profs {
		p.Apps = append(p.Apps, pr.Layout)
	}
	if ads, err := db.AdaptersForDevice(ctx, q, d.ID); err == nil {
		sysSeen := map[string]bool{}
		for _, a := range ads {
			if a.SystemID != "" && !sysSeen[a.SystemID] {
				sysSeen[a.SystemID] = true
				p.Systems = append(p.Systems, a.SystemID)
			}
		}
		sort.Strings(p.Systems)
	}
	if syncs, err := db.SyncStates(ctx, q, d.ID, ""); err == nil {
		gamesSeen := map[string]bool{}
		for _, s := range syncs {
			if s.GameID != "" {
				gamesSeen[s.GameID] = true
			}
		}
		p.GamesCount = len(gamesSeen)
	}
	if open, err := db.ListConflicts(ctx, q, db.StatusOpen); err == nil {
		// Only conflicts this device is part of: its own diverged copies, plus
		// saves it syncs that are paused waiting for a decision.
		mine := map[string]bool{}
		if syncs, err := db.SyncStates(ctx, q, d.ID, ""); err == nil {
			for _, s := range syncs {
				mine[db.SaveKey{GameID: s.GameID, SaveType: s.SaveType, CoreName: s.CoreName, Slot: s.Slot}.String()] = true
			}
		}
		for _, c := range open {
			if c.DeviceID == d.ID || mine[c.SaveKey.String()] {
				p.OpenConflicts++
			}
		}
	}
	replaces := map[string]string{}
	if jobs, err := db.ListSplitJobs(ctx, q); err == nil {
		for _, j := range jobs {
			if j.NewDeviceID != d.ID || j.Status != "waiting_for_device" {
				continue
			}
			var sp struct {
				Folders []struct {
					OldFolderID string `json:"old_folder_id"`
					OldLabel    string `json:"old_label"`
					NewFolderID string `json:"new_folder_id"`
				} `json:"folders"`
			}
			json.Unmarshal([]byte(j.PlanJSON), &sp)
			for _, f := range sp.Folders {
				replaces[f.NewFolderID] = f.OldFolderID
				p.Remove = append(p.Remove, PlanRemove{FolderID: f.OldFolderID, Label: f.OldLabel,
					Reason: "replaced by this device's own SaveHub folder (your files stay)"})
			}
		}
	}
	p.SplitPending = len(p.Remove) > 0
	for _, f := range d.Folders {
		pf := PlanFolder{FolderID: f.FolderID, Label: f.FolderID, SubPath: f.SubPath, Replaces: replaces[f.FolderID], Role: "data"}
		if st != nil {
			if cfg, err := st.FolderConfig(ctx, f.FolderID); err == nil && cfg.Label != "" {
				pf.Label = cfg.Label
			}
		}
		pf.App, pf.Role, pf.SuggestedPath = suggest(profs, f.SubPath)
		p.Folders = append(p.Folders, pf)
	}
	p.DirectRoots = buildDirectRoots(d, profs, p.Folders)
	return p, nil
}

func buildDirectRoots(d db.Device, profs []profiles.Profile, folders []PlanFolder) []DirectRoot {
	var out []DirectRoot
	seenSub := map[string]bool{}
	seenID := map[string]bool{}
	uniqueID := func(base string) string {
		if base == "" {
			base = "root"
		}
		id := base
		for i := 2; seenID[id]; i++ {
			id = fmt.Sprintf("%s-%d", base, i)
		}
		seenID[id] = true
		return id
	}
	for _, pr := range profs {
		sub := strings.Trim(pr.Base, "/")
		if seenSub[sub] {
			continue
		}
		seenSub[sub] = true
		label := pr.Layout
		if l, ok := profiles.LayoutByID(pr.Layout); ok && l.Name != "" {
			label = l.Name
		}
		rawID := pr.Layout
		if pr.RootID != "" {
			rawID = pr.RootID
		}
		if sub != "" {
			rawID += "-" + strings.ReplaceAll(sub, "/", "-")
		}
		out = append(out, DirectRoot{
			ID:            uniqueID(rawID),
			Label:         label,
			App:           pr.Layout,
			SubPath:       sub,
			SuggestedPath: AndroidRoots[pr.Layout],
		})
		out[len(out)-1].Parts = rootParts(out[len(out)-1])
	}
	if len(out) == 0 {
		for _, f := range folders {
			sub := strings.Trim(f.SubPath, "/")
			if seenSub[sub] {
				continue
			}
			seenSub[sub] = true
			out = append(out, DirectRoot{
				ID:            uniqueID(f.FolderID),
				Label:         f.Label,
				App:           f.App,
				SubPath:       sub,
				SuggestedPath: f.SuggestedPath,
			})
		}
	}
	if len(out) == 0 {
		label := d.DisplayName
		if label == "" {
			label = d.ID
		}
		out = append(out, DirectRoot{
			ID:      "root",
			Label:   label,
			SubPath: "",
		})
	}
	return out
}

// suggest maps a device folder (by its sub-path) to an app and a likely
// Android location, using the device's app configuration. Longer matching
// base paths win so e.g. "pokedaisy" beats a root "" profile.
func suggest(profs []profiles.Profile, sub string) (app, role, local string) {
	role = "data"
	bestScore := -1
	subClean := strings.Trim(sub, "/")
	for _, pr := range profs {
		l, ok := profiles.LayoutByID(pr.Layout)
		if !ok {
			continue
		}
		base := strings.Trim(pr.Base, "/")
		rel := ""
		score := 0
		switch {
		case base == "" && subClean == "":
		case base == "":
			rel = subClean
		case subClean == base:
			score = len(base) + 1
		case strings.HasPrefix(subClean, base+"/"):
			rel = strings.TrimPrefix(subClean, base+"/")
			score = len(base) + 1
		default:
			continue
		}
		if score <= bestScore {
			continue
		}
		bestScore = score
		r := "data"
		switch rel {
		case l.Saves:
			r = "saves"
		case l.States:
			r = "states"
		}
		loc := ""
		if root := AndroidRoots[pr.Layout]; root != "" {
			if rel == "" {
				loc = root
			} else {
				loc = path.Join(root, rel)
			}
		}
		app, role, local = pr.Layout, r, loc
	}
	return app, role, local
}

// Report is what the app sends back.
type Report struct {
	InstalledApps []string          `json:"installed_packages"`
	LocalFolders  []json.RawMessage `json:"local_folders"`
	Log           []string          `json:"log"`
	Model         string            `json:"model"`
	OSVersion     string            `json:"os_version"`
	SyncMode      string            `json:"sync_mode,omitempty"`
}

// SaveReport stores a report.
func SaveReport(ctx context.Context, q db.DBTX, deviceID string, r Report) error {
	inst, _ := json.Marshal(r.InstalledApps)
	js, _ := json.Marshal(r)
	mode := ""
	if strings.TrimSpace(r.SyncMode) != "" {
		mode = NormalizeSyncMode(r.SyncMode)
	}
	_, err := q.ExecContext(ctx, `UPDATE companions SET installed_json=?, report_json=?, last_seen=?, model=COALESCE(NULLIF(?,''), model),
		os_version=COALESCE(NULLIF(?,''), os_version), sync_mode=COALESCE(NULLIF(?,''), sync_mode) WHERE device_id=?`,
		string(inst), string(js), time.Now().Unix(), r.Model, r.OSVersion, mode, deviceID)
	return err
}

// SetSyncMode updates a paired companion's sync_mode ('syncthing' or 'direct').
func SetSyncMode(ctx context.Context, q db.DBTX, deviceID, mode string) error {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != SyncModeSyncthing && m != SyncModeDirect {
		return fmt.Errorf("invalid sync_mode %q (want 'syncthing' or 'direct')", mode)
	}
	res, err := q.ExecContext(ctx, `UPDATE companions SET sync_mode=?, last_seen=? WHERE device_id=?`, m, time.Now().Unix(), deviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("companion not paired")
	}
	return nil
}

// Status is the companion state shown in the UI.
type Status struct {
	Paired            bool            `json:"paired"`
	Model             string          `json:"model,omitempty"`
	OSVersion         string          `json:"os_version,omitempty"`
	SyncthingID       string          `json:"syncthing_id,omitempty"`
	SyncMode          string          `json:"sync_mode,omitempty"`
	LastSeen          int64           `json:"last_seen,omitempty"`
	InstalledApps     []string        `json:"installed_apps"`     // SaveHub app ids
	InstalledPackages []string        `json:"installed_packages"` // raw Android package names
	Report            json.RawMessage `json:"report,omitempty"`
}

// GetStatus returns a device's companion status.
func GetStatus(ctx context.Context, q db.DBTX, deviceID string) Status {
	var s Status
	var model, osv, sid, mode, inst, rep sql.NullString
	err := q.QueryRowContext(ctx, `SELECT model, os_version, syncthing_id, sync_mode, installed_json, report_json, last_seen FROM companions WHERE device_id=?`, deviceID).
		Scan(&model, &osv, &sid, &mode, &inst, &rep, &s.LastSeen)
	s.InstalledApps = []string{}
	s.InstalledPackages = []string{}
	if err != nil {
		return s
	}
	s.Paired, s.Model, s.OSVersion, s.SyncthingID = true, model.String, osv.String, sid.String
	s.SyncMode = NormalizeSyncMode(mode.String)
	if rep.String != "" {
		s.Report = json.RawMessage(rep.String)
	}
	var pkgs []string
	json.Unmarshal([]byte(inst.String), &pkgs)
	if pkgs != nil {
		s.InstalledPackages = pkgs
	}
	seen := map[string]bool{}
	for _, p := range pkgs {
		if a := KnownPackages[p]; a != "" && !seen[a] {
			seen[a] = true
			s.InstalledApps = append(s.InstalledApps, a)
		}
	}
	return s
}

// PairedDeviceIDs returns the set of device IDs with a paired companion app.
func PairedDeviceIDs(ctx context.Context, q db.DBTX) map[string]bool {
	out := map[string]bool{}
	rows, err := q.QueryContext(ctx, `SELECT device_id FROM companions`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			out[id] = true
		}
	}
	return out
}

// Unpair removes a device's companion.
func Unpair(ctx context.Context, q db.DBTX, deviceID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM companions WHERE device_id=?`, deviceID)
	return err
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func short(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}
