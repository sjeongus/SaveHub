-- Companion sync transport mode: 'syncthing' (default) or 'direct' (HTTP fallback).
ALTER TABLE companions ADD COLUMN sync_mode TEXT NOT NULL DEFAULT 'syncthing';
