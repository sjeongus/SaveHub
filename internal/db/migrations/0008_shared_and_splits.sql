-- 'device': one physical device on its own Syncthing folder(s).
-- 'shared': an adopted Syncthing folder group shared by several devices (an
--           existing mesh). SaveHub versions and curates it in place; its
--           members keep syncing with each other exactly as before.
ALTER TABLE devices ADD COLUMN kind TEXT NOT NULL DEFAULT 'device';
-- Syncthing device IDs of a shared group's members (comma separated).
ALTER TABLE devices ADD COLUMN members TEXT;

-- Moving one member of a shared group onto its own folder(s).
CREATE TABLE split_jobs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    group_device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    member_syncthing_id TEXT NOT NULL,
    new_device_id TEXT NOT NULL,
    plan_json TEXT NOT NULL,          -- folders created and old folders to leave
    status TEXT NOT NULL,             -- waiting_for_device | done | cancelled
    message TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(group_device_id, member_syncthing_id)
);
