-- +goose Up
-- People who come in through the site itself, with no client to vouch for them. The catalogue is its own
-- issuer for them (`cuevasysimas`): an account is made for each, linked to an identity of that issuer, so
-- that whatever a person does is kept the same way as what a person of a client does. The issuer has no
-- public key, so an assertion that claims to come from it is never accepted.
WITH service AS (
    INSERT INTO catalogue.accounts (kind, display_name) VALUES ('service', 'Cuevas y simas') RETURNING id
)
INSERT INTO catalogue.issuers (issuer, account_id) SELECT 'cuevasysimas', id FROM service;

-- What the site knows of a person who registered: how to reach them, and the proof of it. The email is
-- confirmed by a link that was sent to it and the phone by Telegram (the person shared their own contact
-- with the project's bot), so both are verified by the time the row exists. `subject` is what the issuer
-- `cuevasysimas` calls them: opaque, and never changed.
CREATE TABLE catalogue.people (
    account_id       bigint      PRIMARY KEY REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    subject          uuid        NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    email            text        NOT NULL UNIQUE CHECK (email = lower(btrim(email)) AND email <> ''),
    phone            text        NOT NULL UNIQUE CHECK (phone ~ '^[0-9]{7,15}$'),
    telegram_user_id bigint      NOT NULL UNIQUE,
    created_at       timestamptz NOT NULL DEFAULT now()
);

-- A registration that is not finished: the person has given a name, an email and a phone, and has still to
-- prove the phone (the bot) and then the email (a link). The tokens are random and only their hashes are
-- kept: `token_hash` is the address of the page that follows the registration and also what the link that
-- opens the bot carries, and `email_token_hash` the one in the email, which exists once the phone is proved.
CREATE TABLE catalogue.registrations (
    id                  bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_hash          bytea       NOT NULL UNIQUE,
    email_token_hash    bytea       UNIQUE,
    display_name        text        NOT NULL CHECK (btrim(display_name) <> ''),
    email               text        NOT NULL,
    phone               text        NOT NULL CHECK (phone ~ '^[0-9]{7,15}$'),
    chat_id             bigint,
    telegram_user_id    bigint,
    phone_verified_at   timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    expires_at          timestamptz NOT NULL
);
CREATE INDEX idx_registrations_expires_at ON catalogue.registrations (expires_at);
CREATE INDEX idx_registrations_chat_id ON catalogue.registrations (chat_id);

-- A session of a person in a browser: an opaque token whose hash is kept, that slides with use.
CREATE TABLE catalogue.sessions (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_hash   bytea       NOT NULL UNIQUE,
    account_id   bigint      NOT NULL REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    user_agent   text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX idx_sessions_account_id ON catalogue.sessions (account_id);
CREATE INDEX idx_sessions_expires_at ON catalogue.sessions (expires_at);

-- A link that signs a person in, sent to their email (and their Telegram): single use and short.
CREATE TABLE catalogue.login_links (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_hash bytea       NOT NULL UNIQUE,
    account_id bigint      NOT NULL REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX idx_login_links_account_id ON catalogue.login_links (account_id, created_at);
CREATE INDEX idx_login_links_expires_at ON catalogue.login_links (expires_at);

-- +goose Down
DROP TABLE catalogue.login_links;
DROP TABLE catalogue.sessions;
DROP TABLE catalogue.registrations;
DROP TABLE catalogue.people;
DELETE FROM catalogue.issuers WHERE issuer = 'cuevasysimas';
DELETE FROM catalogue.accounts WHERE kind = 'service' AND display_name = 'Cuevas y simas';
