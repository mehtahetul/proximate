-- Chat messages. Each belongs to a connections row, which already means
-- "this pair of people", so there is no separate conversations table.
CREATE TABLE messages (
    -- A counter, not a UUID: it doubles as the display order and as the
    -- Day 11 pagination cursor.
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection_id  UUID NOT NULL REFERENCES connections(id) ON DELETE CASCADE,
    sender_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- Chosen by the sender's device. Re-sending after a dropped connection
    -- reuses it, so one message can never be stored twice.
    client_id      UUID NOT NULL,
    body           TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT messages_body_length CHECK (char_length(body) BETWEEN 1 AND 2000),
    CONSTRAINT messages_unique_client_id UNIQUE (sender_id, client_id)
);

-- Serves "latest messages in this conversation" and deleting them on block.
CREATE INDEX idx_messages_connection ON messages (connection_id, id DESC);