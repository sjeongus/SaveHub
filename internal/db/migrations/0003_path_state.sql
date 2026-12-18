-- What SaveHub knows about each individual save file on each device: the bytes
-- it last wrote there or ingested from there. Divergence, loop prevention and
-- overwrite safety are decided per path, so a device with several cores for
-- one system (e.g. "Beetle PSX" and "Beetle PSX HW" folders) is handled
-- correctly when those files differ.
CREATE TABLE device_path_state (
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    rel_path TEXT NOT NULL,
    game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    save_type TEXT NOT NULL,
    core_name TEXT NOT NULL DEFAULT '',
    slot INTEGER NOT NULL DEFAULT -1,
    file_sha256 TEXT NOT NULL,
    canonical_sha256 TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (device_id, rel_path)
);
CREATE INDEX idx_path_state_key ON device_path_state(device_id, game_id, save_type, core_name, slot);
