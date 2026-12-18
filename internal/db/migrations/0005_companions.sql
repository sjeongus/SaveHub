-- Companion files that travel with a battery save, as "name=template" pairs
-- separated by ';' (e.g. "rtc=saves/Gambatte/{stem}.rtc"). Each companion is
-- synced, versioned and conflict-checked as its own part of the save, keyed by
-- save_type 'battery' and core_name 'part:<name>'.
ALTER TABLE device_adapters ADD COLUMN companions TEXT;
