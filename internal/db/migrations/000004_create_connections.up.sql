-- One row per PAIR of users, no matter who sent the request.
-- user_low_id is always the smaller UUID, so A→B and B→A land on the
-- same row and the UNIQUE constraint makes a duplicate pair impossible.
CREATE TABLE connections (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_low_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    user_high_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status        VARCHAR(20) NOT NULL,
    -- Who made the most recent transition (sender of a PENDING request,
    -- the decliner of a DECLINED one, the blocker of a BLOCKED one...).
    actor_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- Remembered across cancel/remove so the 3-day re-request cooldown
    -- can't be dodged by cancelling and sending again.
    declined_by   UUID REFERENCES users(id) ON DELETE CASCADE,
    declined_at   TIMESTAMPTZ,
    -- Optimistic locking: every UPDATE requires the version it read and
    -- bumps it, so two concurrent transitions can't both win.
    version       INTEGER NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT connections_ordered_pair CHECK (user_low_id < user_high_id),
    CONSTRAINT connections_unique_pair  UNIQUE (user_low_id, user_high_id),
    CONSTRAINT connections_actor_in_pair CHECK (actor_id IN (user_low_id, user_high_id)),
    CONSTRAINT connections_valid_status CHECK (
        status IN ('PENDING', 'ACCEPTED', 'DECLINED', 'CANCELLED', 'REMOVED', 'BLOCKED')
    )
);

-- The UNIQUE constraint's index already serves lookups that start with
-- user_low_id. Lookups by user_high_id ("all my connections" when I'm the
-- higher UUID) need their own index.
CREATE INDEX idx_connections_user_high ON connections (user_high_id);