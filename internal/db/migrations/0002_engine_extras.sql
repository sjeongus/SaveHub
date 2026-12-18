-- Hash of the bytes actually written to a device (differs from the canonical
-- sha when a FormatConverter transformed the file). Used for loop prevention.
ALTER TABLE device_sync_state ADD COLUMN last_pushed_file_sha256 TEXT;

-- Device-relative path of the file that triggered a conflict (used to clean up
-- *.sync-conflict-* files once resolved).
ALTER TABLE conflicts ADD COLUMN incoming_path TEXT;

-- Paths seen on devices that could not be mapped to a known game/adapter.
CREATE TABLE unmatched_paths (
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    rel_path TEXT NOT NULL,
    system_id TEXT,
    stem TEXT,
    reason TEXT NOT NULL,
    first_seen INTEGER NOT NULL,
    last_seen INTEGER NOT NULL,
    PRIMARY KEY (device_id, rel_path)
);

CREATE INDEX idx_conflicts_key ON conflicts(game_id, save_type, core_name, slot, status);
CREATE INDEX idx_revisions_game ON save_revisions(game_id, ingested_at);
CREATE INDEX idx_adapters_device ON device_adapters(device_id);
CREATE INDEX idx_subs_device ON subscriptions(device_id);

INSERT INTO systems (id, display_name) VALUES
    ('gb', 'Game Boy'),
    ('gbc', 'Game Boy Color'),
    ('gba', 'Game Boy Advance'),
    ('nds', 'Nintendo DS'),
    ('nes', 'NES / Famicom'),
    ('snes', 'SNES / Super Famicom'),
    ('n64', 'Nintendo 64'),
    ('gc', 'GameCube'),
    ('ps1', 'PlayStation'),
    ('ps2', 'PlayStation 2'),
    ('psp', 'PlayStation Portable'),
    ('genesis', 'Sega Genesis / Mega Drive'),
    ('sms', 'Sega Master System'),
    ('gg', 'Sega Game Gear'),
    ('segacd', 'Sega CD'),
    ('saturn', 'Sega Saturn'),
    ('dc', 'Sega Dreamcast'),
    ('pce', 'PC Engine / TurboGrafx-16'),
    ('ngp', 'Neo Geo Pocket'),
    ('ws', 'WonderSwan'),
    ('arcade', 'Arcade');

-- The filename stem each device uses for a game (ROM names differ per device).
-- Recorded on ingest; used to render outbound paths. Falls back to canonical_stem.
CREATE TABLE device_game_stems (
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    stem TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (device_id, game_id)
);
