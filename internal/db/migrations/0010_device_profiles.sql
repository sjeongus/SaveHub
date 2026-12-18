-- The apps installed on a device and where they keep saves ("profiles"),
-- chosen by the user on the device page. Adapters are generated from these.
CREATE TABLE device_profiles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    config_json TEXT NOT NULL
);
-- Adapters generated from a profile; NULL for adapters added by hand (CLI).
ALTER TABLE device_adapters ADD COLUMN profile_id INTEGER REFERENCES device_profiles(id) ON DELETE CASCADE;
