# SaveHub

Keep your emulator saves in sync across handhelds, PCs and the Steam Deck. Every version of every save is kept, so nothing is ever lost.

### Get the Android app, with automatic updates

[<img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Add to Obtainium" height="80">](https://apps.obtainium.imranr.dev/redirect?r=obtainium://app/%7B%22id%22%3A%22dev.savehub.companion%22%2C%22url%22%3A%22https%3A%2F%2Fgithub.com%2Fsjeongus%2FSaveHub%22%2C%22author%22%3A%22sjeongus%22%2C%22name%22%3A%22SaveHub%20Companion%22%2C%22additionalSettings%22%3A%22%7B%5C%22includePrereleases%5C%22%3Afalse%2C%5C%22fallbackToOlderReleases%5C%22%3Atrue%2C%5C%22filterReleaseTitlesByRegEx%5C%22%3A%5C%22%5ESaveHub%20for%20Android%20%5C%22%2C%5C%22verifyLatestTag%5C%22%3Afalse%2C%5C%22sortMethodChoice%5C%22%3A%5C%22date%5C%22%2C%5C%22versionExtractionRegEx%5C%22%3A%5C%22%5Eandroid%2Fv%28.%2A%29%24%5C%22%2C%5C%22matchGroupToUse%5C%22%3A%5C%221%5C%22%2C%5C%22versionDetection%5C%22%3Atrue%2C%5C%22apkFilterRegEx%5C%22%3A%5C%22%5ESaveHub-Android-.%2A%5B.%5Dapk%24%5C%22%7D%22%7D)

**For Android handhelds and phones.** On the device, install [Obtainium](https://github.com/ImranR98/Obtainium), then tap the badge. Obtainium installs the **SaveHub companion app** and tells you when a new version is out. It follows only the Android app, never the server or Windows releases. The app needs a SaveHub server to connect to: see [Install](#install).

If the badge doesn't open Obtainium, download [`android/obtainium.json`](android/obtainium.json) and import it there under **Import/Export**.

---

SaveHub is a small server that runs on one always-on machine: a Windows PC, or a NAS or home server through Docker. Your devices sync with it through [Syncthing](https://syncthing.net). SaveHub keeps the history, works out which copy is newest, renames saves between emulators that use different file names, and sends each device the games you picked for it.

```
 Miyoo (OnionOS) ─┐                        ┌─────────── SaveHub ───────────┐
 RG35XX (muOS)  ──┤                        │ save history (every version)  │
 Steam Deck     ──┼── Syncthing ───────────┤ picks the newest copy         │
 Windows PC     ──┤                        │ sends it to the other devices │
 Android        ──┘  (or the SaveHub app)  └───────────────────────────────┘
```

* **Vanilla clients.** Devices run stock Syncthing and sync only with SaveHub, never with each other. Android devices can use the SaveHub app instead.
* **Zero data loss.** Every revision SaveHub sees is copied into its history by SHA-256 before anything else happens. SaveHub never overwrites a device file whose bytes it hasn't already snapshotted. Deletions on a device are never propagated.
* **Conflict aware.** SaveHub detects Syncthing `*.sync-conflict-*` copies, saves that were edited offline from an older base, and files that fail validation. While a save has an open conflict, outbound pushes for that save are paused until you resolve it in the web UI.
* **Guided setup.** The web UI walks you through connecting Syncthing, bringing in existing saves, adding each device, and choosing what it syncs.

## Install

You need SaveHub running in **one** place. Pick whichever fits:

| Where | How |
| --- | --- |
| **Windows** | Download `SaveHub-Windows-Setup-<version>.exe` from [Releases](https://github.com/sjeongus/SaveHub/releases) and run it. It installs SaveHub and, unless you already have Syncthing, a copy of Syncthing that SaveHub runs for you. SaveHub then sits in the system tray and opens its setup guide in your browser. No admin rights needed. To update, press **Update now** when SaveHub's web page says a new version is available, or look under **Advanced setup > Updates**. It downloads the release from GitHub and installs it without any questions. Running a newer installer yourself works too. Either way your settings and saves are kept. |
| **NAS or server (Docker)** | Use `ghcr.io/sjeongus/savehub:stable` (latest release) or `:latest` (ongoing development) with the included `docker-compose.yml`. See [Docker](#docker) below. |

Then open SaveHub in a browser (`http://localhost:8080` on Windows, `http://<nas>:8080` for Docker) and follow **Setup**.

### Android: the SaveHub app is a companion, not a server

`SaveHub-Android-<version>.apk` (also on [Releases](https://github.com/sjeongus/SaveHub/releases)) is a **companion app** for Android handhelds and phones. It does **not** run SaveHub and can't replace the Windows or Docker install: it connects an Android device *to* your SaveHub. It pairs with a 6-digit code from SaveHub's web UI and then either:

* syncs saves directly with SaveHub over your network (no Syncthing needed), or
* sets up the device's own Syncthing-Fork folders for you.

To keep it up to date automatically, [add it to Obtainium](#get-the-android-app-with-automatic-updates).

See [Android companion app](#android-companion-app) for details.

### slot on Anbernic handhelds

[slot's network fork](https://github.com/sjeongus/slot) has a small companion built in. Add the handheld in SaveHub with **slot** as its system (for one already added, set **Operating system** to **slot** under **Apps & folders**). Then choose **Pair slot** on its page and type the code on the handheld under **General → Wi-Fi → SaveHub**. slot only speaks plain HTTP, so give it SaveHub's `http://` address.

## Docker

```sh
cp .env.example .env          # set SYNCTHING_API_KEY to a long random string
docker compose up -d          # savehub on :8080, syncthing on :8384
```

Open `http://<nas>:8080` and follow **Setup**. It pairs each device, creates its Syncthing folders, and walks you through each step on the device.

**Existing Syncthing install:** use `docker compose -f docker-compose.external.yml up -d`. Set `SYNCTHING_URL`, `SYNCTHING_API_KEY` and `DEVICES_HOST_DIR` (the host directory that holds Syncthing's per-device folders).

Everything the UI does is also available from the CLI:

```sh
docker exec savehub savehub add-device --id miyoo_mini_plus --name "Miyoo Mini+" --folder abcd-1234 --subscribe gba,snes
docker exec savehub savehub add-adapter --device miyoo_mini_plus --system gba --core gpsp --preset onion --core-dir gpSP
docker exec savehub savehub scan-dry-run --format table
```

The daemon reloads devices and adapters when you change them through the API or UI. If you change them through the CLI while the daemon is running, restart the container.

## Migrating from an existing Syncthing setup

You can move to SaveHub without risk to the setup you have today.

**What SaveHub never does**

* It only changes Syncthing's configuration when you ask it to in the UI: adding a device you picked, creating that device's own folders, or moving a device off a shared folder. Bringing in an existing setup only reads Syncthing.
* It never touches anything outside `DEVICES_DIR` (`/devices`).
* It never propagates a deletion from one device to another.
* It never overwrites a device file whose exact bytes it hasn't already snapshotted. The exceptions are empty placeholder files, and files you explicitly told it to replace by resolving a conflict.
* It never pushes into a device folder until Syncthing reports that folder is fully in sync with its device. That means the folder exists and isn't paused, it is Send & Receive, the device has sent its file index, and the hub isn't waiting on any uploads. Until then, pushes to that device wait. **Setup → Devices** and `GET /api/status` show the reason. Without this check, a push could land before the device's own save has uploaded, and Syncthing would turn the device's real save into a conflict copy.
* It never routes two devices whose folders are the same or nested, such as an old shared saves folder registered twice. Those devices are excluded and flagged.

**Recommended path**

1. **Leave the old setup running.** Removing or pausing a folder in Syncthing never deletes files, so you can always go back.
2. **Add one new folder per device**, shared only between that device and the hub. On the device, point it at the frontend's existing base directory. On the hub, start with an empty `/devices/<device_id>`. Make the old shared folder Receive Only on each device, or pause it, so the two don't fight.
3. **Register the devices and adapters with no subscriptions.** In this observe-only mode, SaveHub snapshots every save into history and writes nothing to any device.
4. **Preview the move.** `savehub scan-dry-run --format table` lists unknown game names (with alias suggestions), leftover conflict copies, empty files, and misconfigured folders. `savehub simulate` runs the real engine against a throwaway copy of your database and saves. It reports every file it would create or modify, every conflict it would open, and a data-loss check. Add aliases until the report looks right.
5. **Subscribe** systems or games under **Systems & games** on the device page. The first time a save is adopted, the newest copy across all devices becomes active. Devices without that save get it. Older differing copies are never overwritten: each becomes a conflict for you to review side by side.
6. **When you're happy**, remove the old shared folder from Syncthing on each device. Its files stay on disk.

To roll back, stop SaveHub and remove the per-device folders. Your old folder and every file are untouched. `/data/history` keeps a copy of every revision SaveHub ever saw.

**Try it on fake installs**

`go run ./cmd/fakesetup -out ./fake` builds three realistic scenarios:

* **`migration`**: four devices coming off an old shared folder, with aliases, diverged saves, a leftover conflict copy, a corrupt state, an empty file, unknown games and ROM noise.
* **`observe-first`**: the same files with no subscriptions.
* **`shared-folder`**: a misconfiguration.

Then point SaveHub at one of them:

```sh
DB_PATH=fake/migration/config/savehub.db DATA_DIR=fake/migration/data DEVICES_DIR=fake/migration/devices savehub simulate
```

The `internal/simulate` tests run all three scenarios. Each test asserts that no real file was touched, that no data was lost, which conflicts are expected, and that the newest copy won.

`DRY_RUN=true` is a decision log for the live daemon: each file is judged against the current state on its own. Use `simulate` when you want the full chain of promotions, pushes and resulting conflicts.

## Configuration

| Variable | Default | Description |
|---|---|---|
| `PORT` | `8080` | Web UI and REST API |
| `DB_PATH` | `/config/savehub.db` | SQLite database (WAL mode) |
| `DATA_DIR` | `/data` | `history/` (immutable snapshots) and `vault/` (mirror of active saves) |
| `DEVICES_DIR` | `/devices` | Per-device Syncthing folders |
| `COVERS_DIR` | `/config/covers` | Box art: `<system>/<canonical_stem>.png`, or a per-game `cover_path` |
| `SYNCTHING_URL` | **required** | `http://syncthing:8384` or a LAN or host URL |
| `SYNCTHING_API_KEY` | **required** | Syncthing API key |
| `DEBOUNCE_SECONDS` | `15` | Quiet period with unchanged size and mtime before ingesting |
| `DRY_RUN` | `false` | Log decisions only. Writes no files or DB rows, and blocks resolve and rollback |
| `AUTO_CREATE_GAMES` | `false` | Register every unknown save as a new game right away, even for systems a device doesn't sync. When off, SaveHub still adds the games of the systems you switched on for a device; the rest appear under **Setup → Unmatched** |
| `RESCAN_INTERVAL_MINUTES` | `10` | Safety-net full rescan (`0` disables it) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `PUID` / `PGID` / `TZ` | `1000` / `1000` / `UTC` | linuxserver-style user mapping. Match these to Syncthing. `/devices` must be writable by this user. SaveHub never changes its ownership |

## Adapters and path templates

Paths are relative to the device folder root. The available placeholders are:

| Placeholder | Meaning |
|---|---|
| `{stem}` | Game filename stem |
| `{ext}` | The adapter's `battery_ext` (e.g. `.srm`, `.sav`, `.mcd`) |
| `{slot}` | RetroArch slot suffix: `""` → 0, `1`…`N`, `.auto` → auto slot |
| `{slotn}` | Plain numeric slot |
| `{core}` | The adapter's `core_name` |

Built-in presets (`{coredir}` is the on-disk core directory, e.g. `gpSP` or `mGBA`):

| Preset | Device folder = | Battery | State |
|---|---|---|---|
| `retroarch` | RetroArch base dir, with sorting saves/states by core enabled | `saves/{coredir}/{stem}{ext}` | `states/{coredir}/{stem}.state{slot}` |
| `retroarch-flat` | RetroArch base dir, without sorting | `saves/{stem}{ext}` | `states/{stem}.state{slot}` |
| `onion` | Miyoo SD root | `Saves/CurrentProfile/saves/{coredir}/{stem}{ext}` | `Saves/CurrentProfile/states/{coredir}/{stem}.state{slot}` |
| `muos` | `/mnt/mmc` | `MUOS/save/file/{coredir}/{stem}{ext}` | `MUOS/save/state/{coredir}/{stem}.state{slot}` |

Each preset's thumbnail template is its state template with `.png` appended.

**Systems first, apps second.** SaveHub's view is organised by system and game: GB and GBC are separate systems, even though RetroArch keeps both in its `Gambatte/` folder. Each device page shows its systems, and which of that device's apps serve the system. When SaveHub pushes a save, it writes the file where that device's app expects it.

When one folder serves several systems (`Gambatte/` for gb + gbc, `mGBA/` for gba/gb/gbc, Pokedaisy's flat folder for gb/gbc/gba/nds), SaveHub works out each file's system from the game registry and never guesses:

* A name that is registered in exactly one candidate system belongs to that system.
* An unregistered name is listed under **Setup → Unmatched** with its candidate systems.
* A name registered in several candidate systems is flagged.

**Automatic discovery.** `savehub discover` (or **Setup → Detect layouts**) scans every device folder:

* It recognises RetroArch, OnionOS, muOS and Pokedaisy layouts, including several apps on one device ("app profiles", one Syncthing folder pair per app).
* It maps each core folder to its systems, using a built-in catalog of common RetroArch cores.
* It detects the battery extension, states kept next to saves, and companions such as Gambatte `.rtc` and Beetle `*.1.mcr`.
* It groups the games it finds across devices. Names that differ only by region or dump tags, or by a ROM extension, become one game with aliases.

Discovery only previews by default and never touches device files. Flags:

* `--apply` registers the adapters, games and aliases.
* `--subscribe` also subscribes each device to its detected systems.
* `--assume gambatte=gbc` classifies unregistered names found in a shared folder.
* mGBA defaults to `gba` for unregistered names.

**Preferred app per device.** Some devices have several apps for one system, such as RetroArch mGBA and Pokedaisy on an Android handheld. You can choose which app receives a game that isn't on the device yet, for a whole system or per game (the app picker on the device page, or `prefer_core` on a subscription). Games already on the device keep syncing to the app folders that hold them.

**Pokedaisy.** Use the `pokedaisy` preset, or let `discover` detect it:

* Battery saves use `saves/{stem}.sav`. They are mGBA-compatible, so a game played in Pokedaisy continues in RetroArch mGBA on another device, and back.
* `pokedaisy-backups/` is ignored.
* States use `states/{crc32}/ss{N}`. They are Pokedaisy's own format, so they only sync between Pokedaisy installs.
* The ROM CRC32 is learned from the `game.txt` that Pokedaisy keeps in each state folder. You can also set it with `savehub set-crc`, or by picking the game under Unmatched.
* On Android, set Pokedaisy's saves and states folders to shared storage, so that Syncthing can reach them.

**Devices with several Syncthing folders.** A device can share its saves and states as separate Syncthing folders. It keeps one root on the hub (`/devices/<id>`), and each folder maps to a sub-path of that root. On the hub, point the device's `saves` folder at `/devices/<id>/saves` and its `states` folder at `/devices/<id>/states`. The `retroarch` preset's templates then work unchanged:

```sh
savehub add-device --id rp_nova --folder saves=abcd-1234 --folder states=efgh-5678
```

SaveHub checks readiness, sends scan hints and routes events per folder. It never writes a path that isn't inside one of the device's registered folders. `--folder <id>` with no sub-path maps one folder to the whole device.

**Companion files.** Some saves come with extra files: Gambatte's real-time clock `.rtc`, Beetle PSX's extra memory cards `*.1.mcr`, or the `PARAM.SFO` and `ICON0.PNG` that sit next to a PSP save's `DATA.BIN`. List them on the adapter as `name=template`:

```sh
savehub add-adapter --device deck --system gbc --core gambatte --preset retroarch --core-dir Gambatte \
    --companion 'rtc=saves/{coredir}/{stem}.rtc'
savehub add-adapter --device deck --system ps1 --core mednafen_psx_hw --preset retroarch --core-dir "Beetle PSX HW" \
    --companion 'mcr1=saves/{coredir}/{stem}.1.mcr' --companion 'mcr2=saves/{coredir}/{stem}.2.mcr'
savehub add-adapter --device deck --system psp --core ppsspp --ext .BIN \
    --battery 'saves/PPSSPP-Ext/{stem}/DATA{ext}' \
    --companion 'sfo=saves/PPSSPP-Ext/{stem}/PARAM.SFO' --companion 'icon=saves/PPSSPP-Ext/{stem}/ICON0.PNG'
```

Each companion is its own part of the battery save, keyed as `core_name = part:<name>`:

* It is snapshotted under `history/<system>/<game>/parts/<name>/`.
* It is promoted and conflict-checked independently, so a ticking RTC never conflicts with the save itself.
* It is pushed only to adapters that define a companion with the same name.

**Game matching.** A stem resolves to a game through `games.canonical_stem`, then `game_aliases`. Each device's own stem is remembered, so pushes back to that device use its ROM filename. Devices that have never had a save for the game get the canonical stem. `scan-dry-run` lists unknown stems and suggests aliases deterministically, using a normalized-name match that strips region tags in brackets.

## How a change flows

1. **Event.** fsnotify on `/devices`, Syncthing `/rest/events` (`ItemFinished`, folder idle), and a periodic rescan all feed in. Syncthing temp files (`.syncthing.*.tmp`), `.stfolder` and `.stversions` are ignored.
2. **Debounce.** SaveHub waits `DEBOUNCE_SECONDS`, requires an unchanged size and mtime, and checks that no Syncthing temp sibling exists. Events for a thumbnail fold onto its paired state.
3. **Match.** The path is matched against the device's adapters to find (system, stem, type, core, slot), then the stem is resolved to a game.
4. **Hash and loop check.** If the file equals what SaveHub last pushed to, or received from, this device, it is ignored.
5. **Validate.** Zero-byte files are rejected. Thumbnails must be PNG or JPEG. Gzip states must fully decompress, and zstd states need a sane frame header. A file that fails is snapshotted and opens a `failed_validation` conflict.
6. **Snapshot.** The file goes to `history/<system>/<game>/battery/<sha>.ext` or `history/<system>/<game>/state/<core>/<slot>/<sha>.state`. The thumbnail goes to `thumbs/<sha>.png`.
7. **Decide.**
   * A `*.sync-conflict-*` copy opens a `syncthing_conflict_file` conflict.
   * If the device's last synced revision isn't the active one (it edited an older base, or it's a new device with its own save), SaveHub opens a `diverged_offline` conflict and pauses the save.
   * If the device isn't subscribed for that save type, the file is snapshotted only and never promoted.
   * Otherwise the file is **promoted**: `active_saves` is updated, then fan-out runs.
8. **Fan-out.** The file is written to each subscribed device through a temp file and an atomic rename, rendered with that device's adapter and run through its converter if one is set. States go only to adapters with the same `core_name` (and the same `core_version` when one is pinned). The paired `.png` goes too. Then SaveHub asks Syncthing to rescan the path.

**Resolving conflicts** (Conflicts view):

* **Keep Active:** the device is returned to the active revision. Its file is in history already.
* **Promote Incoming:** the incoming revision becomes active and fans out.
* **Keep Both (Branch):** the incoming revision becomes the active save of a new sibling game, `"<stem> [branch <device> <date>]"`. It isn't pushed anywhere until you subscribe a device to it.

Resolved Syncthing conflict copies are deleted from the device after SaveHub verifies their bytes are in history.

**Timeline:** **Rollback & Re-push** makes any valid older revision active again and pushes it to all subscribed devices.

**Unsubscribing:** when you untick a box, the UI asks whether to delete the device's files as well. SaveHub deletes a file only after the file itself and the active revision are verified in history.

**Subscription rules:** a game-level rule beats a system-level rule, and `exclude` means nothing syncs. With no rule, the device isn't subscribed.

## CLI

```
savehub serve | migrate | scan-dry-run [--format json|table] | simulate [--format table|json] [--keep] [--verbose]
        | add-device | add-adapter | add-game | add-alias | healthcheck | version
```

## REST API

| Endpoint | Purpose |
|---|---|
| `GET /api/health` | 200 only if SQLite is OK and Syncthing `/rest/system/ping` succeeds. Otherwise 503 |
| `GET /api/status` | Queue length, open conflicts, unmatched count, DRY_RUN flag, devices whose pushes are waiting (with the reason), and disabled devices |
| `GET/POST /api/devices` | List or upsert devices |
| `GET/POST /api/adapters` | List or upsert adapters. POST accepts `preset` and `core_dir` |
| `DELETE /api/adapters/{id}` | Delete an adapter |
| `GET /api/presets` | Built-in layout presets |
| `GET/POST /api/games` | List or create games |
| `POST /api/aliases` | Map a filename stem to a game |
| `GET /api/unmatched` | Device files SaveHub couldn't map |
| `GET /api/matrix` | Devices, systems, games, rules and effective policies |
| `PUT /api/subscriptions` | `{device_id, system_id or game_id, sync_battery, sync_states, mode: include, exclude or "", delete_files}` |
| `GET /api/conflicts?status=open\|all` | Conflict cards with the incoming, active and expected revisions |
| `POST /api/conflicts/{id}/resolve` | `{action: keep_active, keep_incoming or branch}` |
| `GET /api/timeline?game=<id>` | Revisions and active pointers for one game |
| `POST /api/rollback` | `{game_id, save_type, core_name, slot, sha256}` |
| `POST /api/rescan` | `{device_id?, force?}` |
| `GET /files/history/...`, `GET /files/covers/...` | Thumbnails, cover art and revision downloads |

## Extending

The extension points live in `internal/plugins`:

```go
type FormatConverter interface {
    ID() string
    ToCanonical(data []byte, req ConvertRequest) ([]byte, error)   // on ingest from this adapter
    FromCanonical(data []byte, req ConvertRequest) ([]byte, error) // on push to this adapter
}
type MetadataParser interface {
    ID() string
    Supports(systemID, saveType string) bool
    Parse(data []byte, systemID, saveType string) (map[string]any, error) // stored in metadata_json
}
```

Register an implementation from `init()` and reference converters from `device_adapters.converter_id`. If a converter changes the device bytes on ingest, SaveHub also keeps the raw bytes under `history/.../raw/`. Implementations must be pure: no clock, no network, no randomness.

## Schema notes

`0001_init.sql` is the handoff schema verbatim. `0002_engine_extras.sql` adds:

* `device_sync_state.last_pushed_file_sha256`: loop prevention when a converter changes the bytes.
* `conflicts.incoming_path`: used to clean up conflict copies and force-return the device.
* `unmatched_paths` and `device_game_stems`.
* Indexes, and the system seed list.

## Android companion app

> The Android app is a companion to a SaveHub running on Windows or Docker. It doesn't host saves or replace SaveHub.


The Android companion (`android/`) runs on Android handhelds (Android 8+ through Android 15 and 16) and supports **two sync modes** — switchable anytime under **Settings → Sync method**:

- **Syncthing-Fork (default when installed):** Automates the on-device Syncthing setup that stock Syncthing cannot do on its own while Syncthing-Fork keeps saves synced continuously in the background.
- **Direct Sync (automatic fallback when Syncthing-Fork is absent):** Transfers saves straight between Android's Storage Access Framework (`OpenDocumentTree`) folders and SaveHub over HTTP (`/api/companion/files`, `/api/companion/file`) with zero-overwrite `.sync-conflict-...-ANDROID` protection — no Syncthing app required.

1. **Pair:** In the SaveHub Web UI, open your device page and click **Pair Android app** to generate a 6-digit pairing code. Enter your SaveHub URL and code in the companion app.
2. **Choose your sync mode:**
   - **Syncthing-Fork:** Grant **Allow management of all files** in Android App Settings (required on Android 15/16 for `/storage/emulated/0/...`), copy the API Key from **Settings → Web GUI** into the companion app's **Settings** tab (Auto protocol handles Syncthing-Fork's local self-signed HTTPS automatically), review folder paths in **Folders**, and tap **Apply changes**. When migrating off a shared folder, the companion leaves the old Syncthing folder config first and attaches the new folder at the exact same storage directory without deleting any files.
   - **Direct Sync:** Switch to **Direct Sync** (or let the companion select it automatically when Syncthing-Fork isn't installed), tap **Grant access** on each suggested save folder in **Folders** using Android's folder picker, and tap **Sync now**. If your app keeps saves and save states in different places, tap **Use separate folders for saves and states** (companion 0.3.0 and newer).

**Starting from nothing.** No Syncthing and no existing library are needed. SaveHub reads the saves a device sends, adjusts the device's app folders to what is really there, and adds the games of every system you switched on. The library is created in `DATA_DIR/vault`. When a folder holds several systems and the names don't tell which (Gambatte's Game Boy and Game Boy Color saves, for example), the device page asks. Editing a device's **Apps & folders** by hand stops SaveHub from adjusting them. A paired [slot](https://github.com/sjeongus/slot) device works the same way.

**Direct Sync in the background.** Once folders are granted, Direct Sync also runs on its own (**Settings → Background sync**):

- **Schedule:** every 15 minutes to 3 hours, plus about 30 seconds after a save changes on storage.
- **Constraints:** it runs only with a network connection (optionally Wi-Fi only), and not on low battery or low storage. It runs through Android's job scheduler, so it respects Doze and app standby. With no network it doesn't start at all.
- **Cost when idle:** close to nothing.
  - Files are re-hashed only when their size or modified time changes.
  - The plan and file list are fetched with ETags (an unchanged check is a bodiless `304`).
  - Transfers are gzipped.
  - A save-changed check reads only the local disk unless a save actually changed.
- **Safety:** files modified in the last 20 seconds wait for the next run, in case an emulator is still writing them. Downloads are written to a staging file and renamed into place.
- **Delays:** if you rarely open the app, Android may delay background work. **Keep syncs on time** asks Android to exempt SaveHub from battery optimization.

```sh
cd android
./gradlew :core:test :app:assembleDebug
```

## Versions and releases

SaveHub's parts are versioned and released separately, with [semver](https://semver.org):

| Part | Version file | Release |
| --- | --- | --- |
| Server | `VERSION` | Docker `:<version>`, `:<major>.<minor>`, `:stable`; tag `server/v<version>` |
| Android app | `android/VERSION` | `SaveHub-Android-<version>.apk`; tag `android/v<version>` |
| Windows installer | `packaging/windows/VERSION` | `SaveHub-Windows-Setup-<version>.exe`, which bundles the server; tag `windows/v<version>` |

To release a part, bump its version file and push to `main`. The [release workflow](.github/workflows/release.yml) builds and publishes only parts whose version isn't released yet. If a part changed without a version bump, the run summary warns about it. Server changes also count as Windows changes, because the installer bundles the server. Every push to `main` that touches the server also publishes the development image `:latest`.

## Development

```sh
go test ./...                      # unit and engine tests (pure Go; no CGO needed for SQLite)
go build -o savehub ./cmd/savehub
docker build -t savehub .          # runs the tests in the build stage
```

On Docker Desktop for Windows and macOS, a bind-mounted host folder may not forward inotify events between containers. Ingestion then falls back to Syncthing events and the periodic rescan. On a Linux or Synology host, or with a named volume, fsnotify is immediate.
