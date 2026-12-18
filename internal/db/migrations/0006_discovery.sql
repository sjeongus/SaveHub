-- How strongly a device uses an adapter's core folder for its system (number
-- of saves found there at discovery). When a device has several core folders
-- for one system and none holds a given game yet, the highest-priority folder
-- receives it.
ALTER TABLE device_adapters ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;

INSERT OR IGNORE INTO systems (id, display_name) VALUES
    ('fds', 'Famicom Disk System'),
    ('32x', 'Sega 32X'),
    ('pcecd', 'PC Engine CD'),
    ('ngpc', 'Neo Geo Pocket Color'),
    ('wsc', 'WonderSwan Color'),
    ('lynx', 'Atari Lynx'),
    ('vb', 'Virtual Boy'),
    ('psp', 'PlayStation Portable');
