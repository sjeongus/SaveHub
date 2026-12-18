-- One-time pairing codes shown in the UI for a device (10 minutes).
CREATE TABLE companion_codes (
    code TEXT PRIMARY KEY,
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);
-- Paired companion apps (one per device). The token is stored hashed.
CREATE TABLE companions (
    device_id TEXT PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
    token_sha256 TEXT NOT NULL UNIQUE,
    syncthing_id TEXT,
    model TEXT,
    os_version TEXT,
    installed_json TEXT,
    report_json TEXT,
    paired_at INTEGER NOT NULL,
    last_seen INTEGER NOT NULL
);
