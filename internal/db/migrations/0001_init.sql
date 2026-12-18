CREATE TABLE systems (
    id TEXT PRIMARY KEY,
    display_name TEXT NOT NULL
);

CREATE TABLE games (
    id TEXT PRIMARY KEY,
    system_id TEXT NOT NULL REFERENCES systems(id),
    canonical_stem TEXT NOT NULL,
    rom_crc32 TEXT,
    rom_sha1 TEXT,
    cover_path TEXT,
    UNIQUE(system_id, canonical_stem)
);

CREATE TABLE game_aliases (
    alias_stem TEXT NOT NULL,
    system_id TEXT NOT NULL REFERENCES systems(id),
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    PRIMARY KEY (system_id, alias_stem)
);

CREATE TABLE devices (
    id TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    syncthing_folder_id TEXT UNIQUE,
    root_path TEXT NOT NULL
);

CREATE TABLE device_adapters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    system_id TEXT NOT NULL REFERENCES systems(id),
    core_name TEXT NOT NULL,
    core_version TEXT,
    battery_template TEXT NOT NULL,
    state_template TEXT,
    state_thumb_template TEXT,
    battery_ext TEXT NOT NULL DEFAULT '.srm',
    converter_id TEXT,
    UNIQUE(device_id, system_id, core_name)
);

CREATE TABLE subscriptions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    system_id TEXT REFERENCES systems(id) ON DELETE CASCADE,
    game_id TEXT REFERENCES games(id) ON DELETE CASCADE,
    sync_battery INTEGER NOT NULL DEFAULT 1,
    sync_states INTEGER NOT NULL DEFAULT 0,
    mode TEXT NOT NULL CHECK(mode IN ('include', 'exclude')),
    CHECK (system_id IS NOT NULL OR game_id IS NOT NULL)
);

CREATE TABLE save_revisions (
    sha256 TEXT NOT NULL,
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    save_type TEXT NOT NULL CHECK(save_type IN ('battery', 'state')),
    core_name TEXT NOT NULL DEFAULT '',
    core_version TEXT,
    slot INTEGER NOT NULL DEFAULT -1,
    byte_size INTEGER NOT NULL,
    source_device_id TEXT REFERENCES devices(id),
    source_mtime INTEGER NOT NULL,
    ingested_at INTEGER NOT NULL,
    storage_path TEXT NOT NULL,
    thumbnail_path TEXT,
    metadata_json TEXT,
    PRIMARY KEY (sha256, game_id, save_type, core_name, slot)
);

CREATE TABLE active_saves (
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    save_type TEXT NOT NULL CHECK(save_type IN ('battery', 'state')),
    core_name TEXT NOT NULL DEFAULT '',
    slot INTEGER NOT NULL DEFAULT -1,
    active_sha256 TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (game_id, save_type, core_name, slot)
);

CREATE TABLE device_sync_state (
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    save_type TEXT NOT NULL CHECK(save_type IN ('battery', 'state')),
    core_name TEXT NOT NULL DEFAULT '',
    slot INTEGER NOT NULL DEFAULT -1,
    last_synced_sha256 TEXT,
    last_synced_at INTEGER,
    PRIMARY KEY (device_id, game_id, save_type, core_name, slot)
);

CREATE TABLE conflicts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    save_type TEXT NOT NULL CHECK(save_type IN ('battery', 'state')),
    core_name TEXT NOT NULL DEFAULT '',
    slot INTEGER NOT NULL DEFAULT -1,
    device_id TEXT NOT NULL REFERENCES devices(id),
    incoming_sha256 TEXT NOT NULL,
    expected_sha256 TEXT NOT NULL,
    reason TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open'
      CHECK(status IN ('open', 'resolved_keep_active', 'resolved_keep_incoming', 'resolved_branched')),
    created_at INTEGER NOT NULL,
    resolved_at INTEGER
);
