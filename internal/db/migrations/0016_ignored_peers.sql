-- Syncthing devices the user never wants SaveHub to manage (hidden from
-- "not managed yet"). Removing a row brings the device back.
CREATE TABLE IF NOT EXISTS ignored_peers (
    device_id  TEXT PRIMARY KEY,
    name       TEXT NOT NULL DEFAULT '',
    ignored_at INTEGER NOT NULL
);
