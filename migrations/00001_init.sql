-- LeaveBy's app tables (docs/LeaveBy design.md, Data model). river creates
-- its own job tables in the same database.

-- +goose Up

-- users and places reference each other, so users is created first without
-- its home foreign key, which is added once places exists.
CREATE TABLE users (
    id                bigserial PRIMARY KEY,
    telegram_user_id  bigint  NOT NULL UNIQUE,  -- candidate key
    telegram_chat_id  bigint  NOT NULL,
    home_place_id     bigint,                   -- NULL until onboarding sets a home (UC08)
    bus_on            boolean NOT NULL DEFAULT true,
    mrt_on            boolean NOT NULL DEFAULT true,
    lrt_on            boolean NOT NULL DEFAULT true,
    fare_type         text    NOT NULL DEFAULT 'adult'
        CHECK (fare_type IN ('adult','student','senior','workfare','disability')),
    buffer_minutes    int     NOT NULL DEFAULT 10   CHECK (buffer_minutes BETWEEN 0 AND 60),
    lead_minutes      int     NOT NULL DEFAULT 15   CHECK (lead_minutes BETWEEN 5 AND 120),
    max_walk_m        int     NOT NULL DEFAULT 1000 CHECK (max_walk_m BETWEEN 100 AND 5000),
    created_at        timestamptz NOT NULL DEFAULT now(),
    CHECK (bus_on OR mrt_on OR lrt_on)          -- at least one mode on
);

CREATE TABLE places (
    id           bigserial PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label        text,
    lat          double precision NOT NULL,
    lng          double precision NOT NULL,
    address      text,
    postal_code  text,
    created_at   timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE users
    ADD CONSTRAINT users_home_place_fk
    FOREIGN KEY (home_place_id) REFERENCES places(id);

CREATE TABLE trips (
    id                 bigserial PRIMARY KEY,
    user_id            bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    origin_place_id    bigint NOT NULL REFERENCES places(id),
    dest_place_id      bigint NOT NULL REFERENCES places(id),
    arrive_by          timestamptz NOT NULL,
    route_key          text NOT NULL,        -- see Route key; the chosen route
    latest_departure   timestamptz NOT NULL,
    safe_departure     timestamptz,
    first_board_at     timestamptz NOT NULL, -- planned boarding of the first bus or train
    board_deadline     timestamptz,          -- first leg by bus only; see Rechecks
    rail_stations      text[] NOT NULL DEFAULT '{}', -- LTA codes ridden through, for the disruption check
    alert_at           timestamptz NOT NULL,
    alert_message_id   bigint,               -- Telegram message to edit
    alert_sent_at      timestamptz,
    leave_now_sent_at  timestamptz,
    fallback_sent_at   timestamptz,
    status             text NOT NULL DEFAULT 'scheduled'
        CHECK (status IN ('scheduled','on_the_way','cancelled','missed','expired')),
    created_at         timestamptz NOT NULL DEFAULT now()
);

-- One trip at a time
CREATE UNIQUE INDEX one_scheduled_trip_per_user
    ON trips (user_id) WHERE status = 'scheduled';

CREATE TABLE trip_checks (
    id                bigserial PRIMARY KEY,
    trip_id           bigint NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    checked_at        timestamptz NOT NULL,
    kind              text NOT NULL CHECK (kind IN ('cheap','full')),
    live              boolean NOT NULL,
    outcome           text NOT NULL,
    latest_departure  timestamptz
);

CREATE TABLE conversations (
    user_id     bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    flow        text NOT NULL,              -- e.g. 'plan_trip', 'set_home'
    step        text NOT NULL,
    data        jsonb NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_tokens (
    name        text PRIMARY KEY,           -- e.g. 'onemap'
    token       text NOT NULL,
    expires_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE api_tokens;
DROP TABLE conversations;
DROP TABLE trip_checks;
DROP TABLE trips;
ALTER TABLE users DROP CONSTRAINT users_home_place_fk;
DROP TABLE places;
DROP TABLE users;
