-- +goose Up
-- Registered people can see and change places, and every change is kept. Three things:
--
-- 1. A level of a place can be open to the registered (anybody with an account) and not to everybody, and
--    a place says who may edit it (`edit_audience`: the club's members alone, or any registered person).
-- 2. Every change to a place is a revision with who made it, when, a note and the whole state after it.
-- 3. A registered person can report a place to whoever looks after the catalogue.
--
-- (1) The audiences are ordered, from the most closed: club, registered, public. A level cannot be more
-- open than the place (whoever may not see the place may not see what it holds), nor can who edits it
-- (whoever may not see a place may not change it), and a protected place is closed to everybody but the
-- club, for editing too.
-- +goose StatementBegin
CREATE FUNCTION catalogue.audience_rank(audience text) RETURNS integer
    LANGUAGE sql IMMUTABLE STRICT
    AS $$ SELECT CASE audience WHEN 'club' THEN 0 WHEN 'registered' THEN 1 WHEN 'public' THEN 2 END $$;
-- +goose StatementEnd

ALTER TABLE catalogue.places
    DROP CONSTRAINT places_audiences_known,
    DROP CONSTRAINT places_content_not_more_open_than_place,
    DROP CONSTRAINT places_location_not_more_open_than_place,
    DROP CONSTRAINT places_protected_is_closed;

ALTER TABLE catalogue.places ADD COLUMN edit_audience text NOT NULL DEFAULT 'club';

ALTER TABLE catalogue.places
    ADD CONSTRAINT places_audiences_known CHECK (
        place_audience IN ('club', 'registered', 'public')
        AND location_audience IN ('club', 'registered', 'public')
        AND content_audience IN ('club', 'registered', 'public')
        AND edit_audience IN ('club', 'registered')),
    ADD CONSTRAINT places_content_not_more_open_than_place CHECK (
        catalogue.audience_rank(content_audience) <= catalogue.audience_rank(place_audience)),
    ADD CONSTRAINT places_location_not_more_open_than_place CHECK (
        catalogue.audience_rank(location_audience) <= catalogue.audience_rank(place_audience)),
    ADD CONSTRAINT places_edit_not_more_open_than_place CHECK (
        catalogue.audience_rank(edit_audience) <= catalogue.audience_rank(place_audience)),
    ADD CONSTRAINT places_protected_is_closed CHECK (
        NOT protected OR (place_audience = 'club' AND location_audience = 'club' AND content_audience = 'club'
            AND edit_audience = 'club'));

-- (2) The state of a place as a revision keeps it: what a person edits, its points, and the settings that
-- are not theirs to change (the visibility, the OpenStreetMap element, the system), which a revision
-- records so that a change to them can be seen but which restoring a revision leaves as they are. It is a
-- function so that the backfill below and the trigger make it the same way.
-- +goose StatementBegin
CREATE FUNCTION catalogue.place_snapshot(place bigint) RETURNS jsonb
    LANGUAGE sql STABLE
    AS $$
    SELECT jsonb_build_object(
        'type_id', p.type_id, 'subtype_id', p.subtype_id, 'name', p.name, 'alt_names', to_jsonb(p.alt_names),
        'state', p.state, 'area_id', p.area_id, 'lat', p.lat, 'lon', p.lon, 'altitude_m', p.altitude_m,
        'depth_m', p.depth_m, 'horizontal_length_m', p.horizontal_length_m, 'geology_id', p.geology_id,
        'access', p.access, 'description', p.description, 'technical_sheet', p.technical_sheet,
        'system_id', p.system_id, 'osm_type', p.osm_type, 'osm_id', p.osm_id,
        'visibility', jsonb_build_object('place', p.place_audience, 'location', p.location_audience,
            'content', p.content_audience, 'edit', p.edit_audience, 'protected', p.protected),
        'points', COALESCE((
            SELECT jsonb_agg(jsonb_build_object('kind', q.kind, 'name', q.name, 'lat', q.lat, 'lon', q.lon,
                'altitude_m', q.altitude_m, 'note', q.note) ORDER BY q.id)
            FROM catalogue.place_points q WHERE q.place_id = p.id), '[]'::jsonb))
    FROM catalogue.places p WHERE p.id = place
$$;
-- +goose StatementEnd

CREATE TABLE catalogue.place_revisions (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    place_id   bigint      NOT NULL REFERENCES catalogue.places (id) ON DELETE RESTRICT,
    number     integer     NOT NULL CHECK (number >= 1),
    account_id bigint      NOT NULL REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- baseline is what a place was when it first had a history, create a place made, edit any change and
    -- revert the restoring of an earlier revision (`reverts`, its number).
    kind       text        NOT NULL CHECK (kind IN ('baseline', 'create', 'edit', 'revert')),
    summary    text        CHECK (summary IS NULL OR (btrim(summary) <> '' AND char_length(summary) <= 300)),
    reverts    integer,
    snapshot   jsonb       NOT NULL,
    UNIQUE (place_id, number),
    CHECK ((kind = 'revert') = (reverts IS NOT NULL))
);
CREATE INDEX idx_place_revisions_account_id ON catalogue.place_revisions (account_id, created_at);

-- What a place was when this was written is its first revision.
INSERT INTO catalogue.place_revisions (place_id, number, account_id, created_at, kind, snapshot)
SELECT id, 1, updated_by, updated_at, 'baseline', catalogue.place_snapshot(id) FROM catalogue.places;

-- Every change to a place records itself, whoever makes it (the clients' API, the site, a script): each of
-- them sets who changed it on the row of the place. The note and the kind of a revision come from settings
-- of the transaction that the editing code sets (`catalogue.revision_summary`, `_kind` and `_reverts`), and
-- default to no note and `edit`. A change that is only the OpenStreetMap element having been looked at
-- makes none.
-- +goose StatementBegin
CREATE FUNCTION catalogue.record_place_revision() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    revision_kind text;
    revision_reverts integer;
    next_number integer;
BEGIN
    IF TG_OP = 'INSERT' THEN
        revision_kind := 'create';
    ELSE
        revision_kind := COALESCE(NULLIF(current_setting('catalogue.revision_kind', true), ''), 'edit');
    END IF;
    IF revision_kind = 'revert' THEN
        revision_reverts := NULLIF(current_setting('catalogue.revision_reverts', true), '')::integer;
    END IF;
    SELECT COALESCE(max(number), 0) + 1 INTO next_number FROM catalogue.place_revisions WHERE place_id = NEW.id;
    INSERT INTO catalogue.place_revisions (place_id, number, account_id, created_at, kind, summary, reverts, snapshot)
    VALUES (NEW.id, next_number, NEW.updated_by, clock_timestamp(), revision_kind,
        NULLIF(btrim(COALESCE(current_setting('catalogue.revision_summary', true), '')), ''), revision_reverts,
        catalogue.place_snapshot(NEW.id));
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER place_revision_on_insert AFTER INSERT ON catalogue.places
    FOR EACH ROW EXECUTE FUNCTION catalogue.record_place_revision();
CREATE TRIGGER place_revision_on_update AFTER UPDATE ON catalogue.places
    FOR EACH ROW WHEN ((to_jsonb(OLD) - 'osm_seen') IS DISTINCT FROM (to_jsonb(NEW) - 'osm_seen'))
    EXECUTE FUNCTION catalogue.record_place_revision();

-- (3) A report: a registered person says that something about a place is wrong (a vandalised text, a
-- wrong place, something that must not be public). Whoever looks after the catalogue is told when it is
-- made, and reads them here.
CREATE TABLE catalogue.place_reports (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    place_id   bigint      NOT NULL REFERENCES catalogue.places (id) ON DELETE RESTRICT,
    account_id bigint      NOT NULL REFERENCES catalogue.accounts (id) ON DELETE RESTRICT,
    reason     text        NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 1000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_place_reports_place_id ON catalogue.place_reports (place_id);
CREATE INDEX idx_place_reports_account_id ON catalogue.place_reports (account_id, created_at);

-- +goose Down
DROP TABLE catalogue.place_reports;
DROP TRIGGER place_revision_on_update ON catalogue.places;
DROP TRIGGER place_revision_on_insert ON catalogue.places;
DROP FUNCTION catalogue.record_place_revision();
DROP TABLE catalogue.place_revisions;
DROP FUNCTION catalogue.place_snapshot(bigint);

ALTER TABLE catalogue.places
    DROP CONSTRAINT places_audiences_known,
    DROP CONSTRAINT places_content_not_more_open_than_place,
    DROP CONSTRAINT places_location_not_more_open_than_place,
    DROP CONSTRAINT places_edit_not_more_open_than_place,
    DROP CONSTRAINT places_protected_is_closed;
-- What was open to the registered only goes back to the club.
UPDATE catalogue.places SET
    place_audience = CASE place_audience WHEN 'registered' THEN 'club' ELSE place_audience END,
    location_audience = CASE location_audience WHEN 'registered' THEN 'club' ELSE location_audience END,
    content_audience = CASE content_audience WHEN 'registered' THEN 'club' ELSE content_audience END;
ALTER TABLE catalogue.places DROP COLUMN edit_audience;
ALTER TABLE catalogue.places
    ADD CONSTRAINT places_audiences_known CHECK (
        place_audience IN ('club', 'public') AND location_audience IN ('club', 'public')
        AND content_audience IN ('club', 'public')),
    ADD CONSTRAINT places_content_not_more_open_than_place CHECK (
        content_audience = 'club' OR place_audience = 'public'),
    ADD CONSTRAINT places_location_not_more_open_than_place CHECK (
        location_audience = 'club' OR place_audience = 'public'),
    ADD CONSTRAINT places_protected_is_closed CHECK (
        NOT protected OR (place_audience = 'club' AND location_audience = 'club' AND content_audience = 'club'));
DROP FUNCTION catalogue.audience_rank(text);
