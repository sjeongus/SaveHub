package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"savehub/internal/catalog"
	"strings"
	"time"
)

const (
	SaveBattery = "battery"
	SaveState   = "state"

	SlotBattery = -1 // slot value used for battery saves
	SlotAuto    = -2 // RetroArch ".auto" save-state slot

	ReasonSyncthingConflict = "syncthing_conflict_file"
	ReasonDiverged          = "diverged_offline"
	ReasonFailedValidation  = "failed_validation"

	StatusOpen         = "open"
	StatusKeepActive   = "resolved_keep_active"
	StatusKeepIncoming = "resolved_keep_incoming"
	StatusBranched     = "resolved_branched"
)

// ErrNotFound is returned when a single-row lookup finds nothing.
var ErrNotFound = errors.New("not found")

// SaveKey identifies one logical save slot shared across devices.
type SaveKey struct {
	GameID   string `json:"game_id"`
	SaveType string `json:"save_type"`
	CoreName string `json:"core_name"`
	Slot     int    `json:"slot"`
}

func (k SaveKey) String() string {
	return fmt.Sprintf("%s/%s/%s/%d", k.GameID, k.SaveType, k.CoreName, k.Slot)
}

type System struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

type Game struct {
	ID            string `json:"id"`
	SystemID      string `json:"system_id"`
	CanonicalStem string `json:"canonical_stem"`
	RomCRC32      string `json:"rom_crc32,omitempty"`
	RomSHA1       string `json:"rom_sha1,omitempty"`
	CoverPath     string `json:"cover_path,omitempty"`
}

type Device struct {
	ID                string         `json:"id"`
	DisplayName       string         `json:"display_name"`
	SyncthingFolderID string         `json:"syncthing_folder_id,omitempty"` // legacy single folder (= sub_path "")
	RootPath          string         `json:"root_path"`
	Folders           []DeviceFolder `json:"folders,omitempty"`
	Kind              string         `json:"kind"`              // "device" | "shared"
	Members           []string       `json:"members,omitempty"` // shared group: Syncthing device IDs
	Icon              string         `json:"icon,omitempty"`    // UI form factor; "" = guessed
	OS                string         `json:"os,omitempty"`      // operating system; "" = guessed
}

// IsShared reports an adopted multi-device folder group.
func (d Device) IsShared() bool { return d.Kind == "shared" }

// DeviceFolder maps one Syncthing folder to a sub-path of the device root.
type DeviceFolder struct {
	FolderID string `json:"syncthing_folder_id"`
	SubPath  string `json:"sub_path"`
}

// CleanSubPath normalizes a folder sub-path ("" = device root).
func CleanSubPath(s string) (string, error) {
	s = strings.Trim(strings.ReplaceAll(strings.TrimSpace(s), "\\", "/"), "/")
	if s == "" || s == "." {
		return "", nil
	}
	c := path.Clean(s)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("sub_path %q escapes the device folder", s)
	}
	return c, nil
}

type Adapter struct {
	ID                 int64  `json:"id"`
	DeviceID           string `json:"device_id"`
	SystemID           string `json:"system_id"`
	CoreName           string `json:"core_name"`
	CoreVersion        string `json:"core_version,omitempty"`
	BatteryTemplate    string `json:"battery_template"`
	StateTemplate      string `json:"state_template,omitempty"`
	StateThumbTemplate string `json:"state_thumb_template,omitempty"`
	BatteryExt         string `json:"battery_ext"`
	ConverterID        string `json:"converter_id,omitempty"`
	Companions         string `json:"companions,omitempty"` // "name=template; name=template"
	Priority           int    `json:"priority"`             // preferred folder for the system on this device (higher wins)
}

// PartPrefix marks a companion part in a battery SaveKey's CoreName.
const PartPrefix = "part:"

// PartOf returns the companion part name of a key ("" for the main save).
func (k SaveKey) PartOf() string {
	if k.SaveType == SaveBattery && strings.HasPrefix(k.CoreName, PartPrefix) {
		return strings.TrimPrefix(k.CoreName, PartPrefix)
	}
	return ""
}

type Subscription struct {
	ID          int64  `json:"id"`
	DeviceID    string `json:"device_id"`
	SystemID    string `json:"system_id,omitempty"`
	GameID      string `json:"game_id,omitempty"`
	SyncBattery bool   `json:"sync_battery"`
	SyncStates  bool   `json:"sync_states"`
	Mode        string `json:"mode"`
	PreferCore  string `json:"prefer_core,omitempty"` // app/core that receives new games on this device
}

type Revision struct {
	SHA256         string `json:"sha256"`
	GameID         string `json:"game_id"`
	SaveType       string `json:"save_type"`
	CoreName       string `json:"core_name"`
	CoreVersion    string `json:"core_version,omitempty"`
	Slot           int    `json:"slot"`
	ByteSize       int64  `json:"byte_size"`
	SourceDeviceID string `json:"source_device_id,omitempty"`
	SourceMtime    int64  `json:"source_mtime"`
	IngestedAt     int64  `json:"ingested_at"`
	StoragePath    string `json:"storage_path"`
	ThumbnailPath  string `json:"thumbnail_path,omitempty"`
	MetadataJSON   string `json:"metadata_json,omitempty"`
}

func (r Revision) Key() SaveKey {
	return SaveKey{GameID: r.GameID, SaveType: r.SaveType, CoreName: r.CoreName, Slot: r.Slot}
}

type ActiveSave struct {
	SaveKey
	ActiveSHA256 string `json:"active_sha256"`
	UpdatedAt    int64  `json:"updated_at"`
}

type SyncState struct {
	DeviceID             string
	SaveKey              SaveKey
	LastSyncedSHA256     string
	LastSyncedAt         int64
	LastPushedFileSHA256 string
}

type Conflict struct {
	ID             int64  `json:"id"`
	SaveKey               // embedded key fields
	DeviceID       string `json:"device_id"`
	IncomingSHA256 string `json:"incoming_sha256"`
	ExpectedSHA256 string `json:"expected_sha256"`
	Reason         string `json:"reason"`
	Status         string `json:"status"`
	CreatedAt      int64  `json:"created_at"`
	ResolvedAt     int64  `json:"resolved_at,omitempty"`
	IncomingPath   string `json:"incoming_path,omitempty"`
}

type Unmatched struct {
	DeviceID  string `json:"device_id"`
	RelPath   string `json:"rel_path"`
	SystemID  string `json:"system_id,omitempty"`
	Stem      string `json:"stem,omitempty"`
	Reason    string `json:"reason"`
	FirstSeen int64  `json:"first_seen"`
	LastSeen  int64  `json:"last_seen"`
}

// ---------- helpers ----------

func ns(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Now is overridable in tests.
var Now = func() int64 { return time.Now().Unix() }

// ---------- systems ----------

func ListSystems(ctx context.Context, q DBTX) ([]System, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, display_name FROM systems ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []System
	for rows.Next() {
		var s System
		if err := rows.Scan(&s.ID, &s.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func UpsertSystem(ctx context.Context, q DBTX, s System) error {
	_, err := q.ExecContext(ctx, `INSERT INTO systems(id, display_name) VALUES(?, ?)
		ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name`, s.ID, s.DisplayName)
	return err
}

// ---------- games ----------

const gameCols = `id, system_id, canonical_stem, rom_crc32, rom_sha1, cover_path`

func scanGame(sc interface{ Scan(...any) error }) (Game, error) {
	var g Game
	var crc, sha, cover sql.NullString
	err := sc.Scan(&g.ID, &g.SystemID, &g.CanonicalStem, &crc, &sha, &cover)
	g.RomCRC32, g.RomSHA1, g.CoverPath = crc.String, sha.String, cover.String
	return g, err
}

func GetGame(ctx context.Context, q DBTX, id string) (Game, error) {
	g, err := scanGame(q.QueryRowContext(ctx, `SELECT `+gameCols+` FROM games WHERE id=?`, id))
	return g, notFound(err)
}

func ListGames(ctx context.Context, q DBTX) ([]Game, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+gameCols+` FROM games ORDER BY system_id, canonical_stem`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Game
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func InsertGame(ctx context.Context, q DBTX, g Game) error {
	_, err := q.ExecContext(ctx, `INSERT INTO games(`+gameCols+`) VALUES(?,?,?,?,?,?)`,
		g.ID, g.SystemID, g.CanonicalStem, ns(g.RomCRC32), ns(g.RomSHA1), ns(g.CoverPath))
	return err
}

func GameIDExists(ctx context.Context, q DBTX, id string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM games WHERE id=?`, id).Scan(&n)
	return n > 0, err
}

// ResolveStem maps a filename stem to a game via canonical_stem, then game_aliases.
func ResolveStem(ctx context.Context, q DBTX, systemID, stem string) (Game, error) {
	g, err := resolveStemExact(ctx, q, systemID, stem)
	if errors.Is(err, ErrNotFound) {
		// Some frontends keep the ROM extension in save names ("X.gba.sav").
		if s := catalog.StripROMExt(stem); s != stem {
			return resolveStemExact(ctx, q, systemID, s)
		}
	}
	return g, err
}

func resolveStemExact(ctx context.Context, q DBTX, systemID, stem string) (Game, error) {
	g, err := scanGame(q.QueryRowContext(ctx, `SELECT `+gameCols+` FROM games WHERE system_id=? AND canonical_stem=?`, systemID, stem))
	if err == nil {
		return g, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return g, err
	}
	g, err = scanGame(q.QueryRowContext(ctx, `SELECT g.id, g.system_id, g.canonical_stem, g.rom_crc32, g.rom_sha1, g.cover_path
		FROM game_aliases a JOIN games g ON g.id=a.game_id WHERE a.system_id=? AND a.alias_stem=?`, systemID, stem))
	return g, notFound(err)
}

func AddAlias(ctx context.Context, q DBTX, systemID, alias, gameID string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO game_aliases(alias_stem, system_id, game_id) VALUES(?,?,?)
		ON CONFLICT(system_id, alias_stem) DO UPDATE SET game_id=excluded.game_id`, alias, systemID, gameID)
	return err
}

// StemsForGame returns the canonical stem plus all aliases (canonical first).
func StemsForGame(ctx context.Context, q DBTX, g Game) ([]string, error) {
	out := []string{g.CanonicalStem}
	rows, err := q.QueryContext(ctx, `SELECT alias_stem FROM game_aliases WHERE game_id=? ORDER BY alias_stem`, g.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---------- devices & adapters ----------

func scanDevice(sc interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var fid, members, icon, osName sql.NullString
	err := sc.Scan(&d.ID, &d.DisplayName, &fid, &d.RootPath, &d.Kind, &members, &icon, &osName)
	d.SyncthingFolderID, d.Icon, d.OS = fid.String, icon.String, osName.String
	if members.String != "" {
		d.Members = strings.Split(members.String, ",")
	}
	return d, err
}

const deviceCols = `id, display_name, syncthing_folder_id, root_path, kind, members, icon, os`

func ListDevices(ctx context.Context, q DBTX) ([]Device, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	folders, err := listDeviceFolders(ctx, q)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Folders = folders[out[i].ID]
	}
	return out, nil
}

func GetDevice(ctx context.Context, q DBTX, id string) (Device, error) {
	d, err := scanDevice(q.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id=?`, id))
	if err != nil {
		return d, notFound(err)
	}
	folders, err := listDeviceFolders(ctx, q)
	d.Folders = folders[d.ID]
	return d, err
}

func listDeviceFolders(ctx context.Context, q DBTX) (map[string][]DeviceFolder, error) {
	rows, err := q.QueryContext(ctx, `SELECT device_id, syncthing_folder_id, sub_path FROM device_folders ORDER BY device_id, sub_path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]DeviceFolder{}
	for rows.Next() {
		var dev string
		var f DeviceFolder
		if err := rows.Scan(&dev, &f.FolderID, &f.SubPath); err != nil {
			return nil, err
		}
		out[dev] = append(out[dev], f)
	}
	return out, rows.Err()
}

// MergeExistingDevice fills fields left empty in d from the stored device
// with the same id, so re-registering a device (CLI add-device, the API)
// never silently resets its folder location, folders, kind or members.
func MergeExistingDevice(ctx context.Context, q DBTX, d Device) Device {
	old, err := GetDevice(ctx, q, d.ID)
	if err != nil {
		return d
	}
	if d.DisplayName == "" {
		d.DisplayName = old.DisplayName
	}
	if d.RootPath == "" {
		d.RootPath = old.RootPath
	}
	if d.Kind == "" {
		d.Kind = old.Kind
	}
	if len(d.Members) == 0 {
		d.Members = old.Members
	}
	if d.Folders == nil && d.SyncthingFolderID == "" {
		d.Folders = old.Folders
	}
	return d
}

// UpsertDevice stores a device. If d.Folders is non-nil it replaces the
// device's folder mappings; otherwise a non-empty legacy SyncthingFolderID is
// recorded as the folder for the whole device root (other mappings are kept).
func UpsertDevice(ctx context.Context, q DBTX, d Device) error {
	rootFolder := d.SyncthingFolderID
	if d.Folders != nil {
		rootFolder = ""
		for _, f := range d.Folders {
			if sub, _ := CleanSubPath(f.SubPath); sub == "" {
				rootFolder = f.FolderID
			}
		}
	}
	if d.Kind == "" {
		d.Kind = "device"
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO devices(id, display_name, syncthing_folder_id, root_path, kind, members) VALUES(?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name,
		syncthing_folder_id=excluded.syncthing_folder_id, root_path=excluded.root_path, kind=excluded.kind, members=excluded.members`,
		d.ID, d.DisplayName, ns(rootFolder), d.RootPath, d.Kind, ns(strings.Join(d.Members, ","))); err != nil {
		return err
	}
	if d.Folders == nil {
		if d.SyncthingFolderID == "" {
			return nil
		}
		_, err := q.ExecContext(ctx, `INSERT INTO device_folders(device_id, syncthing_folder_id, sub_path) VALUES(?,?,'')
			ON CONFLICT(device_id, sub_path) DO UPDATE SET syncthing_folder_id=excluded.syncthing_folder_id`, d.ID, d.SyncthingFolderID)
		return err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM device_folders WHERE device_id=?`, d.ID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, f := range d.Folders {
		sub, err := CleanSubPath(f.SubPath)
		if err != nil {
			return err
		}
		if f.FolderID == "" {
			return fmt.Errorf("folder for sub_path %q has no syncthing_folder_id", sub)
		}
		if seen[sub] {
			return fmt.Errorf("two folders map to sub_path %q", sub)
		}
		seen[sub] = true
		if _, err := q.ExecContext(ctx, `INSERT INTO device_folders(device_id, syncthing_folder_id, sub_path) VALUES(?,?,?)`, d.ID, f.FolderID, sub); err != nil {
			return fmt.Errorf("folder %s: %w", f.FolderID, err)
		}
	}
	return nil
}

const adapterCols = `id, device_id, system_id, core_name, core_version, battery_template, state_template, state_thumb_template, battery_ext, converter_id, companions, priority`

func scanAdapter(sc interface{ Scan(...any) error }) (Adapter, error) {
	var a Adapter
	var cv, st, stt, conv, comp sql.NullString
	err := sc.Scan(&a.ID, &a.DeviceID, &a.SystemID, &a.CoreName, &cv, &a.BatteryTemplate, &st, &stt, &a.BatteryExt, &conv, &comp, &a.Priority)
	a.CoreVersion, a.StateTemplate, a.StateThumbTemplate, a.ConverterID, a.Companions = cv.String, st.String, stt.String, conv.String, comp.String
	return a, err
}

func queryAdapters(ctx context.Context, q DBTX, where string, args ...any) ([]Adapter, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+adapterCols+` FROM device_adapters `+where+` ORDER BY device_id, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Adapter
	for rows.Next() {
		a, err := scanAdapter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func ListAdapters(ctx context.Context, q DBTX) ([]Adapter, error) { return queryAdapters(ctx, q, "") }

func AdaptersForDevice(ctx context.Context, q DBTX, deviceID string) ([]Adapter, error) {
	return queryAdapters(ctx, q, "WHERE device_id=?", deviceID)
}

func AdaptersForSystem(ctx context.Context, q DBTX, systemID string) ([]Adapter, error) {
	return queryAdapters(ctx, q, "WHERE system_id=?", systemID)
}

func UpsertAdapter(ctx context.Context, q DBTX, a Adapter) (int64, error) {
	if a.BatteryExt == "" {
		a.BatteryExt = ".srm"
	}
	var id int64
	err := q.QueryRowContext(ctx, `INSERT INTO device_adapters(device_id, system_id, core_name, core_version, battery_template,
		state_template, state_thumb_template, battery_ext, converter_id, companions, priority) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(device_id, system_id, core_name) DO UPDATE SET core_version=excluded.core_version,
		battery_template=excluded.battery_template, state_template=excluded.state_template,
		state_thumb_template=excluded.state_thumb_template, battery_ext=excluded.battery_ext,
		converter_id=excluded.converter_id, companions=excluded.companions, priority=excluded.priority
		RETURNING id`,
		a.DeviceID, a.SystemID, a.CoreName, ns(a.CoreVersion), a.BatteryTemplate,
		ns(a.StateTemplate), ns(a.StateThumbTemplate), a.BatteryExt, ns(a.ConverterID), ns(a.Companions), a.Priority).Scan(&id)
	return id, err
}

func DeleteAdapter(ctx context.Context, q DBTX, id int64) error {
	_, err := q.ExecContext(ctx, `DELETE FROM device_adapters WHERE id=?`, id)
	return err
}

// ---------- subscriptions ----------

func ListSubscriptions(ctx context.Context, q DBTX, deviceID string) ([]Subscription, error) {
	query := `SELECT id, device_id, system_id, game_id, sync_battery, sync_states, mode, prefer_core FROM subscriptions`
	var args []any
	if deviceID != "" {
		query += ` WHERE device_id=?`
		args = append(args, deviceID)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscription
	for rows.Next() {
		var s Subscription
		var sys, game, pref sql.NullString
		if err := rows.Scan(&s.ID, &s.DeviceID, &sys, &game, &s.SyncBattery, &s.SyncStates, &s.Mode, &pref); err != nil {
			return nil, err
		}
		s.SystemID, s.GameID, s.PreferCore = sys.String, game.String, pref.String
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetSubscription replaces the rule for (device, system) or (device, game).
// A nil rule (mode == "") deletes it.
func SetSubscription(ctx context.Context, q DBTX, s Subscription) error {
	var err error
	if s.GameID != "" {
		_, err = q.ExecContext(ctx, `DELETE FROM subscriptions WHERE device_id=? AND game_id=?`, s.DeviceID, s.GameID)
	} else {
		_, err = q.ExecContext(ctx, `DELETE FROM subscriptions WHERE device_id=? AND system_id=? AND game_id IS NULL`, s.DeviceID, s.SystemID)
	}
	if err != nil || s.Mode == "" {
		return err
	}
	sys := s.SystemID
	if s.GameID != "" {
		sys = "" // game rules carry only game_id
	}
	_, err = q.ExecContext(ctx, `INSERT INTO subscriptions(device_id, system_id, game_id, sync_battery, sync_states, mode, prefer_core)
		VALUES(?,?,?,?,?,?,?)`, s.DeviceID, ns(sys), ns(s.GameID), s.SyncBattery, s.SyncStates, s.Mode, ns(s.PreferCore))
	return err
}

// Policy is the effective subscription of a device for a game.
type Policy struct {
	Battery    bool   `json:"battery"`
	States     bool   `json:"states"`
	Source     string `json:"source"`                // "game", "system" or "none"
	PreferCore string `json:"prefer_core,omitempty"` // app/core that receives new games
}

// EffectivePolicy evaluates rules: a game-level rule beats a system-level rule;
// exclude means nothing syncs; no rule means not subscribed.
func EffectivePolicy(subs []Subscription, deviceID string, g Game) Policy {
	var sysRule, gameRule *Subscription
	for i := range subs {
		s := &subs[i]
		if s.DeviceID != deviceID {
			continue
		}
		if s.GameID == g.ID {
			gameRule = s
		} else if s.GameID == "" && s.SystemID == g.SystemID {
			sysRule = s
		}
	}
	pick := func(s *Subscription, src string) Policy {
		if s.Mode == "exclude" {
			return Policy{Source: src}
		}
		return Policy{Battery: s.SyncBattery, States: s.SyncStates, Source: src, PreferCore: s.PreferCore}
	}
	if gameRule != nil {
		p := pick(gameRule, "game")
		if p.PreferCore == "" && sysRule != nil {
			p.PreferCore = sysRule.PreferCore // a game rule without a preference inherits the system's
		}
		return p
	}
	if sysRule != nil {
		return pick(sysRule, "system")
	}
	return Policy{Source: "none"}
}

// ---------- revisions ----------

const revCols = `sha256, game_id, save_type, core_name, core_version, slot, byte_size, source_device_id, source_mtime, ingested_at, storage_path, thumbnail_path, metadata_json`

func scanRevision(sc interface{ Scan(...any) error }) (Revision, error) {
	var r Revision
	var cv, src, thumb, meta sql.NullString
	err := sc.Scan(&r.SHA256, &r.GameID, &r.SaveType, &r.CoreName, &cv, &r.Slot, &r.ByteSize, &src,
		&r.SourceMtime, &r.IngestedAt, &r.StoragePath, &thumb, &meta)
	r.CoreVersion, r.SourceDeviceID, r.ThumbnailPath, r.MetadataJSON = cv.String, src.String, thumb.String, meta.String
	return r, err
}

// InsertRevision inserts a revision; an identical (sha, key) row is left untouched.
// Returns true if a new row was written.
func InsertRevision(ctx context.Context, q DBTX, r Revision) (bool, error) {
	res, err := q.ExecContext(ctx, `INSERT OR IGNORE INTO save_revisions(`+revCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.SHA256, r.GameID, r.SaveType, r.CoreName, ns(r.CoreVersion), r.Slot, r.ByteSize, ns(r.SourceDeviceID),
		r.SourceMtime, r.IngestedAt, r.StoragePath, ns(r.ThumbnailPath), ns(r.MetadataJSON))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func SetRevisionThumbnail(ctx context.Context, q DBTX, k SaveKey, sha, thumb string) error {
	_, err := q.ExecContext(ctx, `UPDATE save_revisions SET thumbnail_path=? WHERE sha256=? AND game_id=? AND save_type=? AND core_name=? AND slot=?`,
		thumb, sha, k.GameID, k.SaveType, k.CoreName, k.Slot)
	return err
}

func GetRevision(ctx context.Context, q DBTX, k SaveKey, sha string) (Revision, error) {
	r, err := scanRevision(q.QueryRowContext(ctx, `SELECT `+revCols+` FROM save_revisions
		WHERE sha256=? AND game_id=? AND save_type=? AND core_name=? AND slot=?`, sha, k.GameID, k.SaveType, k.CoreName, k.Slot))
	return r, notFound(err)
}

func RevisionsForGame(ctx context.Context, q DBTX, gameID string) ([]Revision, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+revCols+` FROM save_revisions WHERE game_id=? ORDER BY ingested_at DESC, source_mtime DESC`, gameID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Revision
	for rows.Next() {
		r, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- active saves ----------

func GetActive(ctx context.Context, q DBTX, k SaveKey) (ActiveSave, error) {
	var a ActiveSave
	a.SaveKey = k
	err := q.QueryRowContext(ctx, `SELECT active_sha256, updated_at FROM active_saves WHERE game_id=? AND save_type=? AND core_name=? AND slot=?`,
		k.GameID, k.SaveType, k.CoreName, k.Slot).Scan(&a.ActiveSHA256, &a.UpdatedAt)
	return a, notFound(err)
}

func SetActive(ctx context.Context, q DBTX, k SaveKey, sha string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO active_saves(game_id, save_type, core_name, slot, active_sha256, updated_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(game_id, save_type, core_name, slot) DO UPDATE SET active_sha256=excluded.active_sha256, updated_at=excluded.updated_at`,
		k.GameID, k.SaveType, k.CoreName, k.Slot, sha, Now())
	return err
}

func ActiveForGame(ctx context.Context, q DBTX, gameID string) ([]ActiveSave, error) {
	query := `SELECT game_id, save_type, core_name, slot, active_sha256, updated_at FROM active_saves`
	var args []any
	if gameID != "" {
		query += ` WHERE game_id=?`
		args = append(args, gameID)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY game_id, save_type, core_name, slot`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActiveSave
	for rows.Next() {
		var a ActiveSave
		if err := rows.Scan(&a.GameID, &a.SaveType, &a.CoreName, &a.Slot, &a.ActiveSHA256, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- device sync state ----------

func GetSyncState(ctx context.Context, q DBTX, deviceID string, k SaveKey) (SyncState, error) {
	s := SyncState{DeviceID: deviceID, SaveKey: k}
	var synced, pushed sql.NullString
	var at sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT last_synced_sha256, last_synced_at, last_pushed_file_sha256 FROM device_sync_state
		WHERE device_id=? AND game_id=? AND save_type=? AND core_name=? AND slot=?`,
		deviceID, k.GameID, k.SaveType, k.CoreName, k.Slot).Scan(&synced, &at, &pushed)
	s.LastSyncedSHA256, s.LastSyncedAt, s.LastPushedFileSHA256 = synced.String, at.Int64, pushed.String
	return s, notFound(err)
}

// SetSyncState records that deviceID now holds canonical revision sha
// (fileSHA is the hash of the bytes on disk, which differs when converted).
func SetSyncState(ctx context.Context, q DBTX, deviceID string, k SaveKey, sha, fileSHA string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO device_sync_state(device_id, game_id, save_type, core_name, slot, last_synced_sha256, last_synced_at, last_pushed_file_sha256)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(device_id, game_id, save_type, core_name, slot) DO UPDATE SET last_synced_sha256=excluded.last_synced_sha256,
		last_synced_at=excluded.last_synced_at, last_pushed_file_sha256=excluded.last_pushed_file_sha256`,
		deviceID, k.GameID, k.SaveType, k.CoreName, k.Slot, sha, Now(), ns(fileSHA))
	return err
}

// ---------- conflicts ----------

const conflictCols = `id, game_id, save_type, core_name, slot, device_id, incoming_sha256, expected_sha256, reason, status, created_at, resolved_at, incoming_path`

func scanConflict(sc interface{ Scan(...any) error }) (Conflict, error) {
	var c Conflict
	var res sql.NullInt64
	var path sql.NullString
	err := sc.Scan(&c.ID, &c.GameID, &c.SaveType, &c.CoreName, &c.Slot, &c.DeviceID, &c.IncomingSHA256,
		&c.ExpectedSHA256, &c.Reason, &c.Status, &c.CreatedAt, &res, &path)
	c.ResolvedAt, c.IncomingPath = res.Int64, path.String
	return c, err
}

func queryConflicts(ctx context.Context, q DBTX, where string, args ...any) ([]Conflict, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+conflictCols+` FROM conflicts `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conflict
	for rows.Next() {
		c, err := scanConflict(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func ListConflicts(ctx context.Context, q DBTX, status string) ([]Conflict, error) {
	if status == "" || status == "all" {
		return queryConflicts(ctx, q, `ORDER BY created_at DESC, id DESC`)
	}
	return queryConflicts(ctx, q, `WHERE status=? ORDER BY created_at DESC, id DESC`, status)
}

func GetConflict(ctx context.Context, q DBTX, id int64) (Conflict, error) {
	c, err := scanConflict(q.QueryRowContext(ctx, `SELECT `+conflictCols+` FROM conflicts WHERE id=?`, id))
	return c, notFound(err)
}

func OpenConflictsForKey(ctx context.Context, q DBTX, k SaveKey) ([]Conflict, error) {
	return queryConflicts(ctx, q, `WHERE game_id=? AND save_type=? AND core_name=? AND slot=? AND status='open' ORDER BY id`,
		k.GameID, k.SaveType, k.CoreName, k.Slot)
}

// FindConflict looks for an existing conflict (any status) with the same key,
// device, incoming sha and reason, used to keep detection idempotent.
func FindConflict(ctx context.Context, q DBTX, k SaveKey, deviceID, incoming, reason string) (Conflict, error) {
	c, err := scanConflict(q.QueryRowContext(ctx, `SELECT `+conflictCols+` FROM conflicts WHERE game_id=? AND save_type=? AND core_name=? AND slot=?
		AND device_id=? AND incoming_sha256=? AND reason=? ORDER BY id DESC LIMIT 1`,
		k.GameID, k.SaveType, k.CoreName, k.Slot, deviceID, incoming, reason))
	return c, notFound(err)
}

func InsertConflict(ctx context.Context, q DBTX, c Conflict) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO conflicts(game_id, save_type, core_name, slot, device_id, incoming_sha256, expected_sha256, reason, status, created_at, incoming_path)
		VALUES(?,?,?,?,?,?,?,?,'open',?,?)`, c.GameID, c.SaveType, c.CoreName, c.Slot, c.DeviceID, c.IncomingSHA256,
		c.ExpectedSHA256, c.Reason, Now(), ns(c.IncomingPath))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SupersedeConflict replaces the incoming revision of an open conflict (a newer
// divergent edit from the same device). The older revision stays in history.
func SupersedeConflict(ctx context.Context, q DBTX, id int64, incoming, path string) error {
	_, err := q.ExecContext(ctx, `UPDATE conflicts SET incoming_sha256=?, incoming_path=?, created_at=? WHERE id=? AND status='open'`,
		incoming, ns(path), Now(), id)
	return err
}

func ResolveConflict(ctx context.Context, q DBTX, id int64, status string) error {
	res, err := q.ExecContext(ctx, `UPDATE conflicts SET status=?, resolved_at=? WHERE id=? AND status='open'`, status, Now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("conflict %d is not open", id)
	}
	return nil
}

// ---------- unmatched ----------

func RecordUnmatched(ctx context.Context, q DBTX, u Unmatched) error {
	now := Now()
	_, err := q.ExecContext(ctx, `INSERT INTO unmatched_paths(device_id, rel_path, system_id, stem, reason, first_seen, last_seen)
		VALUES(?,?,?,?,?,?,?) ON CONFLICT(device_id, rel_path) DO UPDATE SET system_id=excluded.system_id, stem=excluded.stem,
		reason=excluded.reason, last_seen=excluded.last_seen`, u.DeviceID, u.RelPath, ns(u.SystemID), ns(u.Stem), u.Reason, now, now)
	return err
}

func ClearUnmatched(ctx context.Context, q DBTX, deviceID, relPath string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM unmatched_paths WHERE device_id=? AND rel_path=?`, deviceID, relPath)
	return err
}

func ListUnmatched(ctx context.Context, q DBTX) ([]Unmatched, error) {
	rows, err := q.QueryContext(ctx, `SELECT device_id, rel_path, system_id, stem, reason, first_seen, last_seen FROM unmatched_paths ORDER BY device_id, rel_path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Unmatched
	for rows.Next() {
		var u Unmatched
		var sys, stem sql.NullString
		if err := rows.Scan(&u.DeviceID, &u.RelPath, &sys, &stem, &u.Reason, &u.FirstSeen, &u.LastSeen); err != nil {
			return nil, err
		}
		u.SystemID, u.Stem = sys.String, stem.String
		out = append(out, u)
	}
	return out, rows.Err()
}

// ---------- device stems ----------

func SetDeviceStem(ctx context.Context, q DBTX, deviceID, gameID, stem string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO device_game_stems(device_id, game_id, stem, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(device_id, game_id) DO UPDATE SET stem=excluded.stem, updated_at=excluded.updated_at`, deviceID, gameID, stem, Now())
	return err
}

// DeviceStem returns the stem a device uses for a game, or "" if unknown.
func DeviceStem(ctx context.Context, q DBTX, deviceID, gameID string) (string, error) {
	var s string
	err := q.QueryRowContext(ctx, `SELECT stem FROM device_game_stems WHERE device_id=? AND game_id=?`, deviceID, gameID).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return s, err
}

func DeleteSyncStatesForGame(ctx context.Context, q DBTX, deviceID, gameID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM device_sync_state WHERE device_id=? AND game_id=?`, deviceID, gameID)
	return err
}

// ---------- per-path state ----------

// PathState is what SaveHub last knew to be at one device path.
type PathState struct {
	FileSHA256      string
	CanonicalSHA256 string
}

// GetPathState returns the known state of a device path (found=false if none).
func GetPathState(ctx context.Context, q DBTX, deviceID, rel string) (PathState, bool, error) {
	var p PathState
	err := q.QueryRowContext(ctx, `SELECT file_sha256, canonical_sha256 FROM device_path_state WHERE device_id=? AND rel_path=?`,
		deviceID, rel).Scan(&p.FileSHA256, &p.CanonicalSHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

// SetPathState records that rel on deviceID holds fileSHA (canonical sha canon) for key.
func SetPathState(ctx context.Context, q DBTX, deviceID, rel string, k SaveKey, fileSHA, canon string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO device_path_state(device_id, rel_path, game_id, save_type, core_name, slot, file_sha256, canonical_sha256, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(device_id, rel_path) DO UPDATE SET game_id=excluded.game_id, save_type=excluded.save_type,
		core_name=excluded.core_name, slot=excluded.slot, file_sha256=excluded.file_sha256, canonical_sha256=excluded.canonical_sha256,
		updated_at=excluded.updated_at`, deviceID, rel, k.GameID, k.SaveType, k.CoreName, k.Slot, fileSHA, canon, Now())
	return err
}

// DeletePathState forgets a device path.
func DeletePathState(ctx context.Context, q DBTX, deviceID, rel string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM device_path_state WHERE device_id=? AND rel_path=?`, deviceID, rel)
	return err
}

// PathsForKey lists device paths known to hold key.
func PathsForKey(ctx context.Context, q DBTX, deviceID string, k SaveKey) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT rel_path FROM device_path_state WHERE device_id=? AND game_id=? AND save_type=? AND core_name=? AND slot=? ORDER BY rel_path`,
		deviceID, k.GameID, k.SaveType, k.CoreName, k.Slot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ResolveCRC finds a game of systemID by ROM CRC32 (case-insensitive).
func ResolveCRC(ctx context.Context, q DBTX, systemID, crc string) (Game, error) {
	g, err := scanGame(q.QueryRowContext(ctx, `SELECT `+gameCols+` FROM games WHERE system_id=? AND upper(rom_crc32)=upper(?)`, systemID, crc))
	return g, notFound(err)
}

// SetGameCRC records a game's ROM CRC32 (upper-case hex).
func SetGameCRC(ctx context.Context, q DBTX, gameID, crc string) error {
	_, err := q.ExecContext(ctx, `UPDATE games SET rom_crc32=upper(?) WHERE id=?`, crc, gameID)
	return err
}

// ---------- split jobs ----------

// SplitJob moves one member of a shared group onto its own folders.
type SplitJob struct {
	ID              int64  `json:"id"`
	GroupDeviceID   string `json:"group_device_id"`
	MemberSyncthing string `json:"member_syncthing_id"`
	NewDeviceID     string `json:"new_device_id"`
	PlanJSON        string `json:"plan_json"`
	Status          string `json:"status"`
	Message         string `json:"message,omitempty"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

func InsertSplitJob(ctx context.Context, q DBTX, j SplitJob) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO split_jobs(group_device_id, member_syncthing_id, new_device_id, plan_json, status, message, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?)`, j.GroupDeviceID, j.MemberSyncthing, j.NewDeviceID, j.PlanJSON, j.Status, ns(j.Message), Now(), Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func ListSplitJobs(ctx context.Context, q DBTX) ([]SplitJob, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, group_device_id, member_syncthing_id, new_device_id, plan_json, status, message, created_at, updated_at FROM split_jobs ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SplitJob
	for rows.Next() {
		var j SplitJob
		var msg sql.NullString
		if err := rows.Scan(&j.ID, &j.GroupDeviceID, &j.MemberSyncthing, &j.NewDeviceID, &j.PlanJSON, &j.Status, &msg, &j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		j.Message = msg.String
		out = append(out, j)
	}
	return out, rows.Err()
}

func UpdateSplitJob(ctx context.Context, q DBTX, id int64, status, message string) error {
	_, err := q.ExecContext(ctx, `UPDATE split_jobs SET status=?, message=?, updated_at=? WHERE id=?`, status, ns(message), Now(), id)
	return err
}

// SetDeviceLook updates a device's display name and/or icon.
// SetDeviceOS records a device's operating system.
func SetDeviceOS(ctx context.Context, q DBTX, id, osName string) error {
	_, err := q.ExecContext(ctx, `UPDATE devices SET os=? WHERE id=?`, osName, id)
	return err
}

// SetAutoSetup records whether SaveHub may adjust a device's app folders to
// match the saves it receives.
func SetAutoSetup(ctx context.Context, q DBTX, id string, on bool) error {
	v := 0
	if on {
		v = 1
	}
	_, err := q.ExecContext(ctx, `UPDATE devices SET auto_setup=? WHERE id=?`, v, id)
	return err
}

// IsAutoSetup reports whether SaveHub may adjust a device's app folders.
func IsAutoSetup(ctx context.Context, q DBTX, id string) bool {
	var v int
	err := q.QueryRowContext(ctx, `SELECT auto_setup FROM devices WHERE id=?`, id).Scan(&v)
	return err == nil && v == 1
}

// IsCompanionDirectSync reports whether device id has a paired companion set
// to direct HTTP sync (where SaveHub routes saves directly without Syncthing).
func IsCompanionDirectSync(ctx context.Context, q DBTX, deviceID string) bool {
	var mode string
	err := q.QueryRowContext(ctx, `SELECT sync_mode FROM companions WHERE device_id=?`, deviceID).Scan(&mode)
	return err == nil && mode == "direct"
}

func SetDeviceLook(ctx context.Context, q DBTX, id, name, icon string) error {
	if name != "" {
		if _, err := q.ExecContext(ctx, `UPDATE devices SET display_name=? WHERE id=?`, name, id); err != nil {
			return err
		}
	}
	if icon != "" {
		_, err := q.ExecContext(ctx, `UPDATE devices SET icon=? WHERE id=?`, icon, id)
		return err
	}
	return nil
}

// RecentRevisions returns the newest revisions across all games.
func RecentRevisions(ctx context.Context, q DBTX, limit int) ([]Revision, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+revCols+` FROM save_revisions ORDER BY ingested_at DESC, source_mtime DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Revision
	for rows.Next() {
		r, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeviceGameState summarizes what one device holds for one game.
type DeviceGameState struct {
	GameID   string `json:"game_id"`
	SaveType string `json:"save_type"`
	CoreName string `json:"core_name"`
	Slot     int    `json:"slot"`
	SHA256   string `json:"sha256"`
	SyncedAt int64  `json:"synced_at"`
	DeviceID string `json:"device_id"`
}

// SyncStates lists device_sync_state rows (optionally for one device or one game).
func SyncStates(ctx context.Context, q DBTX, deviceID, gameID string) ([]DeviceGameState, error) {
	query := `SELECT device_id, game_id, save_type, core_name, slot, COALESCE(last_synced_sha256,''), COALESCE(last_synced_at,0) FROM device_sync_state WHERE 1=1`
	var args []any
	if deviceID != "" {
		query += ` AND device_id=?`
		args = append(args, deviceID)
	}
	if gameID != "" {
		query += ` AND game_id=?`
		args = append(args, gameID)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeviceGameState
	for rows.Next() {
		var s DeviceGameState
		if err := rows.Scan(&s.DeviceID, &s.GameID, &s.SaveType, &s.CoreName, &s.Slot, &s.SHA256, &s.SyncedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// State lineages: a state key's core is "<core>@<format>" when the state's
// format was recognised (e.g. "mgba@mgba-gba-v11"), so incompatible state
// formats of one core never share a vault slot.

// CoreBase returns the emulator core of a key core ("mgba@mgba-gba-v11" -> "mgba").
func CoreBase(core string) string {
	if i := strings.IndexByte(core, '@'); i >= 0 {
		return core[:i]
	}
	return core
}

// CoreFormat returns the format part of a key core ("" when none).
func CoreFormat(core string) string {
	if i := strings.IndexByte(core, '@'); i >= 0 {
		return core[i+1:]
	}
	return ""
}

// WithFormat builds a lineage core from a core and a detected format.
func WithFormat(core, format string) string {
	if format == "" {
		return CoreBase(core)
	}
	return CoreBase(core) + "@" + format
}
