ALTER TABLE users
    DROP CONSTRAINT IF EXISTS location_has_time,
    DROP COLUMN IF EXISTS location_updated_at;