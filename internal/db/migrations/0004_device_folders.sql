-- A device may use several Syncthing folders (e.g. RetroArch "saves" and
-- "states" shared separately). Each maps to a sub-path of the device root on
-- the hub; sub_path '' means the whole device root.
CREATE TABLE device_folders (
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    syncthing_folder_id TEXT NOT NULL UNIQUE,
    sub_path TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (device_id, sub_path)
);
INSERT INTO device_folders(device_id, syncthing_folder_id, sub_path)
    SELECT id, syncthing_folder_id, '' FROM devices WHERE syncthing_folder_id IS NOT NULL AND syncthing_folder_id != '';
