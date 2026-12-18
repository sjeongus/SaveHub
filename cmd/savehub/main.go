// Command savehub is the SaveHub daemon and CLI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"savehub/internal/adapter"
	"savehub/internal/api"
	"savehub/internal/config"
	"savehub/internal/db"
	"savehub/internal/desktop"
	"savehub/internal/discover"
	"savehub/internal/engine"
	"savehub/internal/migrate"
	"savehub/internal/scan"
	"savehub/internal/simulate"
	"savehub/internal/syncthing"
	"savehub/web"
)

var version = "dev"

const usage = `SaveHub %s — centralized emulator save router

Usage: savehub <command> [flags]

Commands:
  serve          Run the daemon (web UI, API, watcher). Default when no command is given.
  migrate        Create or migrate the SQLite schema.
  scan-dry-run   Walk DEVICES_DIR read-only and report matches, unknown stems,
                 sync-conflict files and zero-byte files.  [--format json|table]
  adopt          Register your existing Syncthing save folders in place (shared folders become
                 'shared' groups). Read-only towards Syncthing and devices. [--apply] [--assume core=system]
  split          Move one member of a shared group onto its own folders:
                 --from <group> --member <syncthing device name>. Preview by default; --apply
                 creates the hub folders and finishes automatically once the device has moved.
  discover       Detect each device's layout (core folders -> systems) and the games on it.
                 Preview by default; --apply registers adapters, games and aliases;
                 --subscribe (with --apply) subscribes devices to their detected systems.
                 Never touches device files.  [--format table|json]
  simulate       Preview everything SaveHub would do (promotions, pushes, conflicts) in a
                 throwaway sandbox clone of the DB and device saves; nothing real is
                 touched. Reports a data-loss check.  [--format table|json] [--keep] [--verbose]
  add-device     Register a device:  --id --name --folder <id> | --folder saves=<id> --folder states=<id>
                 [--root] [--subscribe gba,snes] [--states]
  add-adapter    Add a path adapter: --device --system --core [--preset retroarch|retroarch-flat|onion|muos --core-dir]
                 or custom --battery --state --thumb templates; [--ext .srm --core-version --converter]
                 [--companion rtc=saves/{coredir}/{stem}.rtc ...]  (files that travel with the battery save)
  add-game       Register a game:    --system --stem [--id --cover]
  add-alias      Map a filename stem to a game: --game --alias [--system]
  set-crc        Record a game's ROM CRC32: --game <id> --crc32 <8 hex digits>
  healthcheck    Exit 0 if GET /api/health on PORT succeeds (for Docker HEALTHCHECK).
  find-syncthing   Print the GUI address and API key of a Syncthing set up on this PC (installer).
  check-syncthing  Test a Syncthing for use by SaveHub: --url --api-key --devices [--server-path] (installer).
  version        Print the version.

Configuration is read from environment variables (PORT, DB_PATH, DATA_DIR, DEVICES_DIR,
COVERS_DIR, SYNCTHING_URL, SYNCTHING_API_KEY, DEBOUNCE_SECONDS, DRY_RUN, AUTO_CREATE_GAMES,
RESCAN_INTERVAL_MINUTES).
`

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel()}))
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(log)
	case "migrate":
		err = migrateCmd(log)
	case "scan-dry-run":
		err = scanDryRun(args)
	case "adopt":
		err = adoptCmd(args)
	case "split":
		err = splitCmd(args)
	case "discover":
		err = discoverCmd(args)
	case "simulate":
		err = simulateCmd(args, log)
	case "add-device":
		err = addDevice(args)
	case "add-adapter":
		err = addAdapter(args)
	case "add-game":
		err = addGame(args)
	case "set-crc":
		err = setCRC(args)
	case "add-alias":
		err = addAlias(args)
	case "healthcheck":
		err = healthcheck()
	case "find-syncthing":
		err = findSyncthing()
	case "check-syncthing":
		err = checkSyncthing(args)
	case "version":
		fmt.Println(version)
	case "help", "-h", "--help":
		fmt.Printf(usage, version)
	default:
		fmt.Fprintf(os.Stderr, usage, version)
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func logLevel() slog.Level {
	switch strings.ToLower(os.Getenv("LOG_LEVEL")) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

func openStore(cfg config.Config) (*db.Store, error) {
	s, err := db.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	if _, err := s.Migrate(context.Background()); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func migrateCmd(log *slog.Logger) error {
	cfg, _ := config.Load(false)
	s, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer s.Close()
	applied, err := s.Migrate(context.Background())
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		log.Info("schema up to date", "db", cfg.DBPath)
	} else {
		log.Info("applied migrations", "versions", applied, "db", cfg.DBPath)
	}
	return nil
}

func serve(log *slog.Logger) error {
	cfg, err := config.Load(true)
	if err != nil {
		return err
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()

	st := syncthing.New(cfg.SyncthingURL, cfg.SyncthingAPIKey)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	{
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err := st.Ping(pctx); err != nil {
			log.Warn("syncthing not reachable yet; continuing (fsnotify + periodic rescans still work)", "url", cfg.SyncthingURL, "err", err)
		} else {
			log.Info("syncthing reachable", "url", cfg.SyncthingURL)
			if folders, err := st.Folders(pctx); err == nil {
				for _, f := range folders {
					log.Info("syncthing folder", "id", f.ID, "label", f.Label, "path", f.Path)
				}
			}
		}
		cancel()
	}

	eng := engine.New(cfg, store, st, log)
	if err := eng.Reload(ctx); err != nil {
		return err
	}
	if cfg.DryRun {
		log.Warn("DRY_RUN enabled: no files or database rows will be written. Each file is judged against the current state in isolation; for an exact end-to-end preview (promotions, pushes, resulting conflicts) run `savehub simulate`")
	}
	migrate.SetHubPathOverride(cfg.SyncthingDevicesPath)
	go eng.Run(ctx)
	if err := eng.Watch(ctx); err != nil {
		return fmt.Errorf("watcher: %w", err)
	}
	go func() {
		if _, err := eng.BackfillStateLineages(ctx); err != nil {
			log.Error("state lineage backfill", "err", err)
		}
		if err := eng.ReconcileAll(ctx); err != nil {
			log.Error("startup reconcile", "err", err)
		}
		eng.RescanAll(false)
	}()
	// Housekeeping: pick up devices/adapters changed by CLI commands, and finish
	// device moves (splits) whose device has accepted its new folders.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := eng.Reload(ctx); err == nil {
					eng.RefreshWatches()
				}
				if !cfg.DryRun {
					migrate.AdvanceSplits(ctx, store, st, log)
					if len(eng.Deferred()) > 0 {
						eng.InvalidateReady("")
						if err := eng.ReconcileAll(ctx); err != nil {
							log.Warn("deferred reconcile", "err", err)
						}
					}
				}
			}
		}
	}()

	srv := &http.Server{Addr: fmt.Sprintf(":%d", cfg.Port), Handler: api.New(eng, st, log, web.Handler()), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Info("SaveHub listening", "port", cfg.Port, "version", version, "devices_dir", cfg.DevicesDir, "data_dir", cfg.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("shut down")
	return nil
}

func scanDryRun(args []string) error {
	fs := flag.NewFlagSet("scan-dry-run", flag.ExitOnError)
	format := fs.String("format", "json", "json or table")
	fs.Parse(args)
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	var st *syncthing.Client
	if cfg.SyncthingURL != "" && cfg.SyncthingAPIKey != "" {
		st = syncthing.New(cfg.SyncthingURL, cfg.SyncthingAPIKey)
	}
	rep, err := scan.Run(context.Background(), store, cfg.DevicesDir, st)
	if err != nil {
		return err
	}
	if *format == "table" {
		scan.WriteTable(os.Stdout, rep)
		return nil
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func syncthingFromEnv(cfg config.Config) (*syncthing.Client, error) {
	if cfg.SyncthingURL == "" || cfg.SyncthingAPIKey == "" {
		return nil, errors.New("SYNCTHING_URL and SYNCTHING_API_KEY are required")
	}
	return syncthing.New(cfg.SyncthingURL, cfg.SyncthingAPIKey), nil
}

func adoptCmd(args []string) error {
	fs := flag.NewFlagSet("adopt", flag.ExitOnError)
	apply := fs.Bool("apply", false, "register the folders in SaveHub")
	format := fs.String("format", "table", "table or json")
	assume := map[string]string{}
	fs.Func("assume", "CORE=SYSTEM for unregistered games in shared core folders", func(v string) error {
		c, s, ok := strings.Cut(v, "=")
		if !ok {
			return fmt.Errorf("want CORE=SYSTEM")
		}
		assume[c] = s
		return nil
	})
	fs.Parse(args)
	cfg, _ := config.Load(false)
	st, err := syncthingFromEnv(cfg)
	if err != nil {
		return err
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	rep, err := migrate.Adopt(context.Background(), store, st, cfg.DevicesDir, *apply, assume)
	if err != nil {
		return err
	}
	if *format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	migrate.WriteAdoptTable(os.Stdout, rep)
	return nil
}

func splitCmd(args []string) error {
	fs := flag.NewFlagSet("split", flag.ExitOnError)
	from := fs.String("from", "", "shared group device id")
	member := fs.String("member", "", "Syncthing device name or ID of the member to move")
	apply := fs.Bool("apply", false, "make the hub-side changes")
	fs.Parse(args)
	cfg, _ := config.Load(false)
	st, err := syncthingFromEnv(cfg)
	if err != nil {
		return err
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx := context.Background()
	if *from == "" && *member == "" {
		jobs, err := db.ListSplitJobs(ctx, store.DB)
		if err != nil {
			return err
		}
		for _, j := range jobs {
			fmt.Printf("#%d %s -> %s: %s (%s)\n", j.ID, j.GroupDeviceID, j.NewDeviceID, j.Status, j.Message)
		}
		return nil
	}
	p, err := migrate.PlanSplit(ctx, store, st, cfg.DevicesDir, *from, *member)
	if err != nil {
		return err
	}
	if *apply {
		if _, err := migrate.ApplySplit(ctx, store, st, p); err != nil {
			return err
		}
	}
	migrate.WritePlan(os.Stdout, p, *apply)
	return nil
}

func discoverCmd(args []string) error {
	fs := flag.NewFlagSet("discover", flag.ExitOnError)
	apply := fs.Bool("apply", false, "register detected adapters, games and aliases")
	subscribe := fs.Bool("subscribe", false, "with --apply: subscribe each device to its detected systems")
	format := fs.String("format", "table", "table or json")
	assume := map[string]string{}
	fs.Func("assume", "CORE=SYSTEM: system for unregistered games in a shared core folder, e.g. gambatte=gbc; repeatable", func(v string) error {
		c, s, ok := strings.Cut(v, "=")
		if !ok {
			return fmt.Errorf("want CORE=SYSTEM")
		}
		assume[strings.TrimSpace(c)] = strings.TrimSpace(s)
		return nil
	})
	fs.Parse(args)
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	rep, err := discover.Run(context.Background(), store, cfg.DevicesDir, discover.Options{Apply: *apply, Subscribe: *subscribe, Assume: assume})
	if err != nil {
		return err
	}
	if *format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	discover.WriteTable(os.Stdout, rep)
	return nil
}

func simulateCmd(args []string, log *slog.Logger) error {
	fs := flag.NewFlagSet("simulate", flag.ExitOnError)
	format := fs.String("format", "table", "table or json")
	keep := fs.Bool("keep", false, "keep the sandbox directory")
	verbose := fs.Bool("verbose", false, "print the engine log")
	fs.Parse(args)
	cfg, _ := config.Load(false)
	opt := simulate.Options{Keep: *keep}
	if *verbose {
		opt.Log = log
	}
	rep, err := simulate.Run(context.Background(), cfg, opt)
	if err != nil {
		return err
	}
	if *format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return err
		}
	} else {
		simulate.WriteTable(os.Stdout, rep)
	}
	if len(rep.LostFiles) > 0 {
		return fmt.Errorf("simulation found %d file(s) whose bytes would be lost", len(rep.LostFiles))
	}
	return nil
}

func addDevice(args []string) error {
	fs := flag.NewFlagSet("add-device", flag.ExitOnError)
	id := fs.String("id", "", "device id (a-z, 0-9, _ and -)")
	name := fs.String("name", "", "display name")
	var folders folderFlags
	fs.Var(&folders, "folder", "Syncthing folder: ID (whole device) or SUBPATH=ID, e.g. --folder saves=abcd-1234 --folder states=efgh-5678; repeatable")
	root := fs.String("root", "", "device folder (absolute, or relative to DEVICES_DIR); default <id>")
	subscribe := fs.String("subscribe", "", "comma-separated systems to subscribe (battery saves)")
	states := fs.Bool("states", false, "with --subscribe: also sync save states")
	fs.Parse(args)
	if err := api.ValidateDeviceID(*id); err != nil {
		return err
	}
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx := context.Background()
	d := db.Device{ID: *id, DisplayName: *name, RootPath: *root, Folders: folders.list}
	if d.DisplayName == "" {
		d.DisplayName = d.ID
	}
	d = db.MergeExistingDevice(ctx, store.DB, d)
	if d.RootPath == "" {
		d.RootPath = d.ID
	}
	if err := api.CheckDeviceRoot(ctx, store.DB, cfg.DevicesDir, d); err != nil {
		return err
	}
	if err := db.UpsertDevice(ctx, store.DB, d); err != nil {
		return err
	}
	for _, sys := range splitList(*subscribe) {
		if err := db.SetSubscription(ctx, store.DB, db.Subscription{DeviceID: d.ID, SystemID: sys, SyncBattery: true, SyncStates: *states, Mode: "include"}); err != nil {
			return fmt.Errorf("subscribe %s: %w", sys, err)
		}
	}
	fmt.Printf("device %s registered (root %s)\n", d.ID, engine.ResolveRoot(cfg.DevicesDir, d))
	for _, f := range d.Folders {
		sub := f.SubPath
		if sub == "" {
			sub = "(whole device)"
		}
		fmt.Printf("  syncthing folder %s -> %s\n", f.FolderID, sub)
	}
	return nil
}

func addAdapter(args []string) error {
	fs := flag.NewFlagSet("add-adapter", flag.ExitOnError)
	dev := fs.String("device", "", "device id")
	sys := fs.String("system", "", "system id (gba, snes, ps1, ...); a core folder shared by several systems takes a list, e.g. gb,gbc")
	core := fs.String("core", "", "core name (mgba, gpsp, ...)")
	preset := fs.String("preset", "", "layout preset: "+strings.Join(adapter.PresetNames(), ", "))
	coreDir := fs.String("core-dir", "", "on-disk core directory used by the preset (e.g. gpSP); default --core")
	ext := fs.String("ext", ".srm", "battery save extension")
	battery := fs.String("battery", "", "battery template (custom)")
	state := fs.String("state", "", "state template (custom)")
	thumb := fs.String("thumb", "", "state thumbnail template (custom)")
	coreVersion := fs.String("core-version", "", "pin save states to this core version")
	converter := fs.String("converter", "", "FormatConverter id")
	var companions []string
	fs.Func("companion", "companion file NAME=TEMPLATE, e.g. rtc=saves/{coredir}/{stem}.rtc; repeatable", func(v string) error {
		companions = append(companions, v)
		return nil
	})
	fs.Parse(args)
	systems := splitList(*sys)
	if len(systems) == 0 {
		return errors.New("--system is required")
	}
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	for _, system := range systems {
		a := db.Adapter{DeviceID: *dev, SystemID: system, CoreName: *core, BatteryExt: *ext, BatteryTemplate: *battery,
			StateTemplate: *state, StateThumbTemplate: *thumb}
		if *preset != "" {
			p, err := adapter.FromPreset(*preset, *dev, system, *core, *coreDir, *ext)
			if err != nil {
				return err
			}
			a = p
		}
		a.CoreVersion, a.ConverterID = *coreVersion, *converter
		cd := *coreDir
		if cd == "" {
			cd = *core
		}
		a.Companions = strings.ReplaceAll(strings.Join(companions, "; "), "{coredir}", cd)
		if err := api.ValidateAdapter(a); err != nil {
			return err
		}
		id, err := db.UpsertAdapter(context.Background(), store.DB, a)
		if err != nil {
			return err
		}
		fmt.Printf("adapter %d: %s %s/%s\n  battery: %s\n  state:   %s\n  thumb:   %s\n", id, a.DeviceID, a.SystemID, a.CoreName,
			a.BatteryTemplate, a.StateTemplate, a.StateThumbTemplate)
		if a.Companions != "" {
			fmt.Printf("  companions: %s\n", a.Companions)
		}
	}
	if len(systems) > 1 {
		fmt.Printf("note: %s share one folder; each file's system is decided by which system has a registered game with that name\n", strings.Join(systems, ", "))
	}
	return nil
}

func addGame(args []string) error {
	fs := flag.NewFlagSet("add-game", flag.ExitOnError)
	sys := fs.String("system", "", "system id")
	stem := fs.String("stem", "", "canonical filename stem")
	id := fs.String("id", "", "game id (default <system>/<slug>)")
	cover := fs.String("cover", "", "cover path relative to COVERS_DIR")
	crc := fs.String("crc32", "", "ROM CRC32 (8 hex digits), needed by frontends that name folders by checksum (Pokedaisy states)")
	fs.Parse(args)
	if *sys == "" || *stem == "" {
		return errors.New("--system and --stem are required")
	}
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx := context.Background()
	g := db.Game{ID: *id, SystemID: *sys, CanonicalStem: *stem, CoverPath: *cover, RomCRC32: strings.ToUpper(*crc)}
	if g.ID == "" {
		if g.ID, err = engine.NewGameID(ctx, store.DB, g.SystemID, g.CanonicalStem); err != nil {
			return err
		}
	}
	if err := db.InsertGame(ctx, store.DB, g); err != nil {
		return err
	}
	fmt.Println("game", g.ID)
	return nil
}

func addAlias(args []string) error {
	fs := flag.NewFlagSet("add-alias", flag.ExitOnError)
	game := fs.String("game", "", "game id")
	alias := fs.String("alias", "", "filename stem used on some device")
	sys := fs.String("system", "", "system id (default: the game's)")
	fs.Parse(args)
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx := context.Background()
	g, err := db.GetGame(ctx, store.DB, *game)
	if err != nil {
		return fmt.Errorf("game %q: %w", *game, err)
	}
	if *sys == "" {
		*sys = g.SystemID
	}
	if *alias == "" {
		return errors.New("--alias is required")
	}
	if err := db.AddAlias(ctx, store.DB, *sys, *alias, g.ID); err != nil {
		return err
	}
	fmt.Printf("alias %q -> %s\n", *alias, g.ID)
	return nil
}

func setCRC(args []string) error {
	fs := flag.NewFlagSet("set-crc", flag.ExitOnError)
	game := fs.String("game", "", "game id")
	crc := fs.String("crc32", "", "ROM CRC32")
	fs.Parse(args)
	c := strings.ToUpper(strings.TrimSpace(*crc))
	if len(c) != 8 || strings.Trim(c, "0123456789ABCDEF") != "" {
		return errors.New("--crc32 must be 8 hex digits")
	}
	cfg, _ := config.Load(false)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	if _, err := db.GetGame(context.Background(), store.DB, *game); err != nil {
		return fmt.Errorf("game %q: %w", *game, err)
	}
	if err := db.SetGameCRC(context.Background(), store.DB, *game, c); err != nil {
		return err
	}
	fmt.Printf("%s rom_crc32=%s\n", *game, c)
	return nil
}

func healthcheck() error {
	cfg, _ := config.Load(false)
	c := http.Client{Timeout: 8 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", cfg.Port))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health: %s", resp.Status)
	}
	return nil
}

// folderFlags collects repeated --folder values ("ID" or "SUBPATH=ID").
type folderFlags struct{ list []db.DeviceFolder }

func (f *folderFlags) String() string { return fmt.Sprint(f.list) }

func (f *folderFlags) Set(v string) error {
	sub, id, ok := strings.Cut(v, "=")
	if !ok {
		sub, id = "", v
	}
	clean, err := db.CleanSubPath(sub)
	if err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("empty folder id in %q", v)
	}
	f.list = append(f.list, db.DeviceFolder{FolderID: strings.TrimSpace(id), SubPath: clean})
	return nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// findSyncthing prints key=value lines for the Windows installer.
func findSyncthing() error {
	url, key, path := desktop.LocalSyncthing()
	fmt.Printf("found=%v\nurl=%s\napi_key=%s\nconfig=%s\n", key != "", url, key, path)
	return nil
}

// checkSyncthing tests a Syncthing for the Windows installer and prints key=value lines.
func checkSyncthing(args []string) error {
	fs := flag.NewFlagSet("check-syncthing", flag.ExitOnError)
	url := fs.String("url", "", "Syncthing GUI address")
	key := fs.String("api-key", "", "Syncthing API key")
	devices := fs.String("devices", "", "folder for synced device files, as this PC sees it")
	server := fs.String("server-path", "", "that folder as Syncthing sees it (optional)")
	fs.Parse(args)
	r := desktop.Check(context.Background(), strings.TrimSpace(*url), strings.TrimSpace(*key), strings.TrimSpace(*devices), strings.TrimSpace(*server))
	fmt.Printf("ok=%v\nmessage=%s\ndevice_id=%s\nsyncthing_path=%s\n", r.OK, r.Message, r.DeviceID, r.SyncthingPath)
	if !r.OK {
		os.Exit(2)
	}
	return nil
}
