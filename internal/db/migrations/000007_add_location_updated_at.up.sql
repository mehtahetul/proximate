-- When the user last sent their location. Locations older than 24 hours
-- are hidden from /nearby and erased by the cleanup worker.
ALTER TABLE users ADD COLUMN location_updated_at TIMESTAMPTZ;

-- Until now only PUT /location changed updated_at, so it is the right
-- starting value for locations we already have.
UPDATE users SET location_updated_at = updated_at WHERE location IS NOT NULL;

-- Both set or both empty. A location without a time would never expire.
ALTER TABLE users ADD CONSTRAINT location_has_time
    CHECK ((location IS NULL) = (location_updated_at IS NULL));