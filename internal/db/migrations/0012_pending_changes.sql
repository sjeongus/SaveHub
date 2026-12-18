-- Configuration edits staged in the UI; nothing reaches devices until the
-- user presses "Apply changes". One row per target (a later edit of the same
-- system/game/apps replaces the earlier one).
CREATE TABLE pending_changes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL,            -- subscription | apps
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    target TEXT NOT NULL,          -- system:<id> | game:<id> | apps
    payload_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE(kind, device_id, target)
);
