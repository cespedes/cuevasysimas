-- +goose Up
-- Moderation of the site: who looks after it, what is done with the people who abuse it, and what becomes
-- of a report once somebody has read it.
--
-- (1) A moderator of the site is a person with an account who holds `moderator`: they see, change and manage
-- every place and read the reports, like the admins and board members of a trusted issuer. It is given and
-- taken away by the command `moderator` (not from the site: nobody makes themselves one).
--
-- (2) A person may be suspended: they cannot sign in, their sessions are closed, and what they made stays
-- with their name. The reason is kept and is the moderators' to read. A moderator is never suspended.
ALTER TABLE catalogue.people
    ADD COLUMN moderator          boolean     NOT NULL DEFAULT false,
    ADD COLUMN suspended_at       timestamptz,
    ADD COLUMN suspended_by       bigint      REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    ADD COLUMN suspension_reason  text,
    ADD CONSTRAINT people_suspension_check CHECK (
        (suspended_at IS NULL AND suspended_by IS NULL AND suspension_reason IS NULL)
        OR (suspended_at IS NOT NULL AND suspended_by IS NOT NULL
            AND char_length(btrim(suspension_reason)) BETWEEN 3 AND 500)),
    ADD CONSTRAINT people_moderator_not_suspended CHECK (NOT (moderator AND suspended_at IS NOT NULL));

-- (3) A report is open until a moderator closes it, with an optional note on what was done.
ALTER TABLE catalogue.place_reports
    ADD COLUMN resolved_at timestamptz,
    ADD COLUMN resolved_by bigint REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    ADD COLUMN resolution  text CHECK (resolution IS NULL OR char_length(resolution) <= 500),
    ADD CONSTRAINT place_reports_resolved_check CHECK (
        (resolved_at IS NULL AND resolved_by IS NULL AND resolution IS NULL)
        OR (resolved_at IS NOT NULL AND resolved_by IS NOT NULL));
CREATE INDEX idx_place_reports_open ON catalogue.place_reports (created_at) WHERE resolved_at IS NULL;

-- +goose Down
DROP INDEX catalogue.idx_place_reports_open;
ALTER TABLE catalogue.place_reports
    DROP CONSTRAINT place_reports_resolved_check,
    DROP COLUMN resolution, DROP COLUMN resolved_by, DROP COLUMN resolved_at;
ALTER TABLE catalogue.people
    DROP CONSTRAINT people_moderator_not_suspended, DROP CONSTRAINT people_suspension_check,
    DROP COLUMN suspension_reason, DROP COLUMN suspended_by, DROP COLUMN suspended_at, DROP COLUMN moderator;
