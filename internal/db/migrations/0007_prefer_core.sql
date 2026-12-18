-- When a device has several apps/cores for a system (e.g. RetroArch mGBA and
-- Pokedaisy on one Android handheld), which one receives saves for games that
-- are not on the device yet. Set per system or per game.
ALTER TABLE subscriptions ADD COLUMN prefer_core TEXT;
