-- How far each person has read in this pair's chat: the ID of the last
-- message they have seen, 0 for none. One number per person is enough
-- because message IDs only ever increase.
ALTER TABLE connections
    ADD COLUMN low_read_id  BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN high_read_id BIGINT NOT NULL DEFAULT 0;