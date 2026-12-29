-- 1 while SaveHub keeps a device's app folders in line with the saves it
-- receives (added through setup, never edited by hand). Editing the device's
-- "Apps & folders" turns it off for good.
ALTER TABLE devices ADD COLUMN auto_setup INTEGER NOT NULL DEFAULT 0;
-- Devices added earlier that never got a single save syncing, and slot devices,
-- whose Game Boy folders older versions didn't know. Adapters made by hand
-- (no profile) mean someone set the device up themselves.
UPDATE devices SET auto_setup=1 WHERE kind != 'shared'
    AND NOT EXISTS (SELECT 1 FROM device_adapters a WHERE a.device_id=devices.id AND a.profile_id IS NULL)
    AND (os='slot' OR NOT EXISTS (SELECT 1 FROM device_path_state s WHERE s.device_id=devices.id));
