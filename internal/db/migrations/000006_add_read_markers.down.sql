ALTER TABLE connections
    DROP COLUMN IF EXISTS low_read_id,
    DROP COLUMN IF EXISTS high_read_id;