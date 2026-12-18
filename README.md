# SaveHub

A self-hosted hub that routes, snapshots, and curates emulator saves across handhelds, PCs, and the Steam Deck. It runs as one Docker container. Every decision is deterministic code, with no LLMs at runtime.

```
 Miyoo (OnionOS) ─┐                     ┌─ /devices/miyoo_mini_plus ─┐
 RG35XX (muOS)  ──┼── stock Syncthing ──┼─ /devices/rg35xxh_muos    ─┼── SaveHub ── /data/history (immutable, SHA-256)
 Steam Deck     ──┘   (1 folder/device) └─ /devices/steam_deck      ─┘      │        /config/savehub.db (SQLite WAL)
                                                                            └── fans out to every other subscribed device
```

* **Vanilla clients.** Each device runs stock Syncthing and shares one folder with the hub. Devices never sync with each other.
* **Zero data loss.** Every revision SaveHub sees is copied into `/data/history/` by SHA-256 before anything else happens. SaveHub never overwrites a device file whose bytes it hasn't already snapshotted. Deletions on a device are never propagated.
* **Conflict aware.** SaveHub detects Syncthing `*.sync-conflict-*` copies, saves that were edited offline from an older base, and files that fail validation. While a save has an open conflict, outbound pushes for that save are paused until you resolve it in the UI.

## Quick start (sidecar mode)

```sh
cp .env.example .env          # set SYNCTHING_API_KEY to a long random string
docker compose up -d          # savehub on :8080, syncthing on :8384
```

1. In Syncthing (`http://nas:8384`), pair each device. For each one, create a single folder with the path `/devices/<device_id>`. On the device, point that folder at the frontend's base directory (see the presets below).
2. In SaveHub (`http://nas:8080`), go to **Setup**. Add the device (ID plus its Syncthing folder ID), then add one adapter per system/core. The UI and the CLI both accept presets.
3. In the **Matrix** view, tick **B** (battery) or **S** (states) for each device × system or game.

You can also do the setup from the CLI:

```sh
docker exec savehub savehub add-device --id miyoo_mini_plus --name "Miyoo Mini+" --folder abcd-1234 --subscribe gba,snes
docker exec savehub savehub add-adapter --device miyoo_mini_plus --system gba --core gpsp --preset onion --core-dir gpSP
docker exec savehub savehub add-device --id steam_deck --folder efgh-5678 --subscribe gba --states
docker exec savehub savehub add-adapter --device steam_deck --system gba --core mgba --preset retroarch --core-dir mGBA
docker exec savehub savehub scan-dry-run --format table
```

The daemon reloads devices and adapters when you change them through the API or UI. If you change them through the CLI while the daemon is running, restart the container.

**Existing Syncthing install:** use `docker compose -f docker-compose.external.yml up -d`. Set `SYNCTHING_URL`, `SYNCTHING_API_KEY` and `DEVICES_HOST_DIR` (the host directory that holds Syncthing's per-device folders).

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
| `AUTO_CREATE_GAMES` | `false` | Register unknown stems as new games. When off, they appear under **Setup → Unmatched** |
| `RESCAN_INTERVAL_MINUTES` | `10` | Safety-net full rescan (`0` disables it) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `PUID` / `PGID` / `TZ` | `1000` / `1000` / `UTC` | linuxserver-style user mapping. Match these to Syncthing |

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
savehub serve | migrate | scan-dry-run [--format json|table] | add-device | add-adapter | add-game | add-alias | healthcheck | version
```

## REST API

| Endpoint | Purpose |
|---|---|
| `GET /api/health` | 200 only if SQLite is OK and Syncthing `/rest/system/ping` succeeds. Otherwise 503 |
| `GET /api/status` | Queue length, open conflicts, unmatched count, DRY_RUN flag |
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

## Development

```sh
go test ./...                      # unit and engine tests (pure Go; no CGO needed for SQLite)
go build -o savehub ./cmd/savehub
docker build -t savehub .          # runs the tests in the build stage
```

On Docker Desktop for Windows and macOS, a bind-mounted host folder may not forward inotify events between containers. Ingestion then falls back to Syncthing events and the periodic rescan. On a Linux or Synology host, or with a named volume, fsnotify is immediate.
