-- +goose Up
-- A registration, and a sign-in, can also be completed with a code of six digits that goes in the email with the
-- link, for the person who reads their mail on a device other than the browser where they began. The code is kept
-- as a hash, and the tries are counted, since six digits can be guessed: after a few the code is no good and only
-- the link works.
ALTER TABLE catalogue.registrations
    ADD COLUMN code_hash     bytea,
    ADD COLUMN code_attempts integer NOT NULL DEFAULT 0;
ALTER TABLE catalogue.login_links
    ADD COLUMN code_hash     bytea,
    ADD COLUMN code_attempts integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE catalogue.login_links
    DROP COLUMN code_attempts, DROP COLUMN code_hash;
ALTER TABLE catalogue.registrations
    DROP COLUMN code_attempts, DROP COLUMN code_hash;
