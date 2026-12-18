package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"savehub/internal/db"
	"savehub/internal/engine"
	"savehub/internal/syncthing"
)

// PlannedFolder is one per-device folder a split creates.
type PlannedFolder struct {
	OldFolderID string `json:"old_folder_id"`
	OldLabel    string `json:"old_label"`
	NewFolderID string `json:"new_folder_id"`
	NewLabel    string `json:"new_label"`
	SubPath     string `json:"sub_path"`
	HubPath     string `json:"hub_syncthing_path"` // path the hub's Syncthing will use
}

// SplitPlan describes moving one member of a shared group onto its own folders.
type SplitPlan struct {
	Group         string          `json:"group"`
	MemberID      string          `json:"member_id"`
	MemberName    string          `json:"member_name"`
	NewDeviceID   string          `json:"new_device_id"`
	NewRoot       string          `json:"new_root"`
	Folders       []PlannedFolder `json:"folders"`
	HubChanges    []string        `json:"hub_changes"`
	DeviceSteps   []string        `json:"device_steps"`
	Warnings      []string        `json:"warnings"`
	Adapters      int             `json:"adapters_copied"`
	Subscriptions int             `json:"subscriptions_copied"`
}

// PlanSplit previews a split. It only reads.
func PlanSplit(ctx context.Context, store *db.Store, st *syncthing.Client, devicesDir, groupID, member string) (*SplitPlan, error) {
	g, err := db.GetDevice(ctx, store.DB, groupID)
	if err != nil {
		return nil, fmt.Errorf("group %q: %w", groupID, err)
	}
	if !g.IsShared() {
		return nil, fmt.Errorf("%s is not a shared folder group", groupID)
	}
	devs, err := st.Devices(ctx)
	if err != nil {
		return nil, err
	}
	p := &SplitPlan{Group: groupID, HubChanges: []string{}, DeviceSteps: []string{}, Warnings: []string{}}
	for _, mid := range g.Members {
		name := mid[:7]
		for _, d := range devs {
			if d.DeviceID == mid && d.Name != "" {
				name = d.Name
			}
		}
		if strings.EqualFold(mid, member) || strings.EqualFold(name, member) || strings.HasPrefix(mid, strings.ToUpper(member)) {
			p.MemberID, p.MemberName = mid, name
		}
	}
	if p.MemberID == "" {
		return nil, fmt.Errorf("%q is not a member of %s", member, groupID)
	}
	if len(g.Members) == 1 {
		p.Warnings = append(p.Warnings, "this is the last member of the group; afterwards the old shared folder is kept but no longer shared with any device")
	}
	existing, err := db.ListDevices(ctx, store.DB)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, d := range existing {
		taken[d.ID] = true
	}
	base := engine.Slug(p.MemberName)
	p.NewDeviceID = base
	for i := 2; taken[p.NewDeviceID]; i++ {
		p.NewDeviceID = fmt.Sprintf("%s_%d", base, i)
	}
	p.NewRoot = path.Join("savehub", p.NewDeviceID)

	for _, f := range g.Folders {
		cfg, err := st.FolderConfig(ctx, f.FolderID)
		if err != nil {
			return nil, fmt.Errorf("folder %s: %w", f.FolderID, err)
		}
		_, prefix, ok := MapFolderPath(devicesDir, cfg.Path)
		if !ok {
			return nil, fmt.Errorf("folder %s (%s) is not visible under DEVICES_DIR", f.FolderID, cfg.Path)
		}
		sub := f.SubPath
		rel := p.NewRoot
		if sub != "" {
			rel = path.Join(p.NewRoot, sub)
		}
		hubPath := rel
		if prefix != "" {
			hubPath = prefix + "/" + rel
		}
		if ents, err := os.ReadDir(filepath.Join(devicesDir, filepath.FromSlash(rel))); err == nil && len(ents) > 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s already exists and is not empty on the hub; files there would merge with the device's", rel))
		}
		label := cfg.Label
		if label == "" {
			label = cfg.ID
		}
		nf := PlannedFolder{OldFolderID: f.FolderID, OldLabel: label, SubPath: sub, HubPath: hubPath,
			NewFolderID: folderID(p.NewDeviceID, sub, f.FolderID), NewLabel: fmt.Sprintf("SaveHub %s %s", p.MemberName, label)}
		p.Folders = append(p.Folders, nf)
		p.HubChanges = append(p.HubChanges, fmt.Sprintf("create folder %q (id %s) at %s, shared only with %s", nf.NewLabel, nf.NewFolderID, nf.HubPath, p.MemberName))
	}
	for _, nf := range p.Folders {
		p.HubChanges = append(p.HubChanges, fmt.Sprintf("after %s is in sync on the new folders: stop sharing %q with %s (the folder and its files stay; other members are unaffected)",
			p.MemberName, nf.OldLabel, p.MemberName))
	}
	for _, nf := range p.Folders {
		p.DeviceSteps = append(p.DeviceSteps, fmt.Sprintf("On %s, in Syncthing: remove the folder %q (choose 'Remove'; your files stay on the device). Then accept the new folder %q offered by the hub and set its folder path to the same directory %q used.",
			p.MemberName, nf.OldLabel, nf.NewLabel, nf.OldLabel))
	}
	ads, _ := db.AdaptersForDevice(ctx, store.DB, groupID)
	subs, _ := db.ListSubscriptions(ctx, store.DB, groupID)
	p.Adapters, p.Subscriptions = len(ads), len(subs)
	return p, nil
}

func folderID(dev, sub, old string) string {
	s := sub
	if s == "" {
		s = old
	}
	return "savehub-" + strings.ReplaceAll(dev, "_", "-") + "-" + strings.ReplaceAll(engine.Slug(s), "_", "-")
}

// ApplySplit carries out the hub side of a confirmed plan and records a job
// that finishes automatically once the device has moved (see AdvanceSplits).
func ApplySplit(ctx context.Context, store *db.Store, st *syncthing.Client, p *SplitPlan) (int64, error) {
	for _, f := range p.Folders {
		if _, err := st.FolderConfig(ctx, f.NewFolderID); err == nil {
			continue // already created by an earlier attempt
		}
		if err := st.AddFolder(ctx, syncthing.NewFolder{ID: f.NewFolderID, Label: f.NewLabel, Path: f.HubPath, DeviceIDs: []string{p.MemberID}}); err != nil {
			return 0, fmt.Errorf("create folder %s: %w", f.NewFolderID, err)
		}
	}
	var folders []db.DeviceFolder
	for _, f := range p.Folders {
		folders = append(folders, db.DeviceFolder{FolderID: f.NewFolderID, SubPath: f.SubPath})
	}
	if err := db.UpsertDevice(ctx, store.DB, db.Device{ID: p.NewDeviceID, DisplayName: p.MemberName, RootPath: p.NewRoot, Folders: folders}); err != nil {
		return 0, err
	}
	ads, err := db.AdaptersForDevice(ctx, store.DB, p.Group)
	if err != nil {
		return 0, err
	}
	for _, a := range ads {
		a.ID, a.DeviceID = 0, p.NewDeviceID
		if _, err := db.UpsertAdapter(ctx, store.DB, a); err != nil {
			return 0, err
		}
	}
	subs, err := db.ListSubscriptions(ctx, store.DB, p.Group)
	if err != nil {
		return 0, err
	}
	for _, s := range subs {
		s.ID, s.DeviceID = 0, p.NewDeviceID
		if err := db.SetSubscription(ctx, store.DB, s); err != nil {
			return 0, err
		}
	}
	plan, _ := json.Marshal(p)
	return db.InsertSplitJob(ctx, store.DB, db.SplitJob{GroupDeviceID: p.Group, MemberSyncthing: p.MemberID, NewDeviceID: p.NewDeviceID,
		PlanJSON: string(plan), Status: "waiting_for_device", Message: "waiting for the device to accept the new folders"})
}

// AdvanceSplits finishes splits whose device has moved: once every new folder
// is fully in sync with the device, the device is removed from the old shared
// folders on the hub. Safe to call repeatedly.
func AdvanceSplits(ctx context.Context, store *db.Store, st *syncthing.Client, log *slog.Logger) {
	jobs, err := db.ListSplitJobs(ctx, store.DB)
	if err != nil {
		return
	}
jobs:
	for _, j := range jobs {
		if j.Status != "waiting_for_device" {
			continue
		}
		var p SplitPlan
		if err := json.Unmarshal([]byte(j.PlanJSON), &p); err != nil {
			continue
		}
		waiting := ""
		for _, f := range p.Folders {
			if ok, why := st.Readiness(ctx, f.NewFolderID); !ok {
				waiting = fmt.Sprintf("%s: %s", f.NewLabel, why)
				break
			}
		}
		if waiting != "" {
			if waiting != j.Message {
				db.UpdateSplitJob(ctx, store.DB, j.ID, j.Status, waiting)
			}
			continue
		}
		for _, f := range p.Folders {
			cfg, err := st.FolderConfig(ctx, f.OldFolderID)
			if err != nil {
				continue // old folder gone; nothing to do
			}
			var keep []string
			for _, d := range cfg.Devices {
				if d.DeviceID != p.MemberID {
					keep = append(keep, d.DeviceID)
				}
			}
			if len(keep) == len(cfg.Devices) {
				continue
			}
			if err := st.SetFolderDevices(ctx, f.OldFolderID, keep); err != nil {
				db.UpdateSplitJob(ctx, store.DB, j.ID, j.Status, "could not update old folder: "+err.Error())
				log.Error("split: unshare old folder", "folder", f.OldFolderID, "err", err)
				continue jobs
			}
		}
		if g, err := db.GetDevice(ctx, store.DB, p.Group); err == nil {
			var members []string
			for _, m := range g.Members {
				if m != p.MemberID {
					members = append(members, m)
				}
			}
			g.Members = members
			g.Folders = nil // keep folder mappings as they are
			db.UpsertDevice(ctx, store.DB, g)
		}
		db.UpdateSplitJob(ctx, store.DB, j.ID, "done", fmt.Sprintf("%s now syncs on its own folders", p.MemberName))
		log.Info("split complete", "device", p.NewDeviceID, "member", p.MemberName)
	}
}

// WritePlan prints a split plan.
func WritePlan(w io.Writer, p *SplitPlan, applied bool) {
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	if applied {
		fmt.Fprintf(tw, "SaveHub split: APPLIED for %s -> new SaveHub device %q\n", p.MemberName, p.NewDeviceID)
	} else {
		fmt.Fprintf(tw, "SaveHub split: preview for %s (run with --apply to make these changes)\n", p.MemberName)
	}
	fmt.Fprintln(tw, "\nON THE HUB (SaveHub does this):")
	for _, c := range p.HubChanges {
		fmt.Fprintf(tw, "  - %s\n", c)
	}
	fmt.Fprintf(tw, "  - register device %q with %d adapter(s) and %d subscription(s) copied from %s\n", p.NewDeviceID, p.Adapters, p.Subscriptions, p.Group)
	fmt.Fprintln(tw, "\nON THE DEVICE (you do this, once):")
	for _, s := range p.DeviceSteps {
		fmt.Fprintf(tw, "  - %s\n", s)
	}
	for _, wn := range p.Warnings {
		fmt.Fprintf(tw, "\nWARNING %s\n", wn)
	}
	fmt.Fprintln(tw, "\nUntil the device has moved, nothing changes for it: it keeps syncing through the old shared folder.")
	tw.Flush()
}
