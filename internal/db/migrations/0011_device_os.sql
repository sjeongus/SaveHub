-- Operating system of the device (android | steamos | linux | windows | macos |
-- ios | onion | muos); decides which apps/layouts are offered for it.
ALTER TABLE devices ADD COLUMN os TEXT;
