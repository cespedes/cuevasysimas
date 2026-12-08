-- +goose Up
-- Permissions by group, person and organization, and the club stops being special. Four things:
--
-- 1. The closed audience is called `private` (it was `club`): the people who are granted access to a place,
--    which for the places that exist are the club's, as the grants below say.
-- 2. A place has grants: a principal (a person, an organization, a group of one, or a role in it, each named
--    with its issuer) and what it may do, `see`, `edit` or `manage` (which is what changes how open the
--    place is, who is granted and deletes it).
-- 3. An issuer can be trusted: one of those that look after the catalogue with the project, whose people with a
--    group may use the whole of the clients' API and whose admins and board members moderate it.
-- 4. The snapshot of a revision has the grants, so that a change to them shows in the history.

-- (1) private
ALTER TABLE catalogue.places
    DROP CONSTRAINT places_audiences_known,
    DROP CONSTRAINT places_content_not_more_open_than_place,
    DROP CONSTRAINT places_location_not_more_open_than_place,
    DROP CONSTRAINT places_edit_not_more_open_than_place,
    DROP CONSTRAINT places_protected_is_closed;
-- Renaming a word is not a change anybody made: the history does not hear of it.
ALTER TABLE catalogue.places DISABLE TRIGGER place_revision_on_update;
UPDATE catalogue.places SET
    place_audience = CASE place_audience WHEN 'club' THEN 'private' ELSE place_audience END,
    location_audience = CASE location_audience WHEN 'club' THEN 'private' ELSE location_audience END,
    content_audience = CASE content_audience WHEN 'club' THEN 'private' ELSE content_audience END,
    edit_audience = CASE edit_audience WHEN 'club' THEN 'private' ELSE edit_audience END;
ALTER TABLE catalogue.places ENABLE TRIGGER place_revision_on_update;
ALTER TABLE catalogue.places
    ALTER COLUMN place_audience SET DEFAULT 'private',
    ALTER COLUMN location_audience SET DEFAULT 'private',
    ALTER COLUMN content_audience SET DEFAULT 'private',
    ALTER COLUMN edit_audience SET DEFAULT 'private';
CREATE OR REPLACE FUNCTION catalogue.audience_rank(audience text) RETURNS integer
    LANGUAGE sql IMMUTABLE STRICT
    AS $$ SELECT CASE audience WHEN 'private' THEN 0 WHEN 'registered' THEN 1 WHEN 'public' THEN 2 END $$;
ALTER TABLE catalogue.places
    ADD CONSTRAINT places_audiences_known CHECK (
        place_audience IN ('private', 'registered', 'public')
        AND location_audience IN ('private', 'registered', 'public')
        AND content_audience IN ('private', 'registered', 'public')
        AND edit_audience IN ('private', 'registered')),
    ADD CONSTRAINT places_content_not_more_open_than_place CHECK (
        catalogue.audience_rank(content_audience) <= catalogue.audience_rank(place_audience)),
    ADD CONSTRAINT places_location_not_more_open_than_place CHECK (
        catalogue.audience_rank(location_audience) <= catalogue.audience_rank(place_audience)),
    ADD CONSTRAINT places_edit_not_more_open_than_place CHECK (
        catalogue.audience_rank(edit_audience) <= catalogue.audience_rank(place_audience)),
    ADD CONSTRAINT places_protected_is_closed CHECK (
        NOT protected OR (place_audience = 'private' AND location_audience = 'private'
            AND content_audience = 'private' AND edit_audience = 'private'));

-- (2) grants. The principal says who: person:<issuer>:<subject>, org:<issuer>, group:<issuer>/<group> or
-- role:<issuer>/<role>.
CREATE TABLE catalogue.place_grants (
    place_id   bigint      NOT NULL REFERENCES catalogue.places (id) ON DELETE RESTRICT,
    principal  text        NOT NULL CHECK (char_length(principal) <= 300 AND principal ~ '^(person:[^:/]+:.+|org:[^:/]+|group:[^:/]+/.+|role:[^:/]+/.+)$'),
    level      text        NOT NULL CHECK (level IN ('see', 'edit', 'manage')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (place_id, principal)
);

-- The places that exist were the club's: its members see and edit them, and its admins and board manage them,
-- which is what the code used to say for everything. From now on that is data like any other.
INSERT INTO catalogue.place_grants (place_id, principal, level)
SELECT p.id, g.principal, g.level FROM catalogue.places p, (VALUES
    ('group:katiuskas-intranet/katiuskas', 'edit'),
    ('role:katiuskas-intranet/admin', 'manage'),
    ('role:katiuskas-intranet/board', 'manage')) AS g (principal, level);

-- (3) trusted issuers: the intranet of the club founded the project and runs it with it.
ALTER TABLE catalogue.issuers ADD COLUMN trusted boolean NOT NULL DEFAULT false;
UPDATE catalogue.issuers SET trusted = true WHERE issuer = 'katiuskas-intranet';

-- (4) The snapshot gains the grants, in order. A revision made before this migration has none: a diff does
-- not compare what one of them lacks.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION catalogue.place_snapshot(place bigint) RETURNS jsonb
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
        'grants', COALESCE((
            SELECT jsonb_agg(jsonb_build_object('principal', g.principal, 'level', g.level) ORDER BY g.principal)
            FROM catalogue.place_grants g WHERE g.place_id = p.id), '[]'::jsonb),
        'points', COALESCE((
            SELECT jsonb_agg(jsonb_build_object('kind', q.kind, 'name', q.name, 'lat', q.lat, 'lon', q.lon,
                'altitude_m', q.altitude_m, 'note', q.note) ORDER BY q.id)
            FROM catalogue.place_points q WHERE q.place_id = p.id), '[]'::jsonb))
    FROM catalogue.places p WHERE p.id = place
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION catalogue.place_snapshot(place bigint) RETURNS jsonb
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
ALTER TABLE catalogue.issuers DROP COLUMN trusted;
DROP TABLE catalogue.place_grants;

ALTER TABLE catalogue.places
    DROP CONSTRAINT places_audiences_known,
    DROP CONSTRAINT places_content_not_more_open_than_place,
    DROP CONSTRAINT places_location_not_more_open_than_place,
    DROP CONSTRAINT places_edit_not_more_open_than_place,
    DROP CONSTRAINT places_protected_is_closed;
ALTER TABLE catalogue.places DISABLE TRIGGER place_revision_on_update;
UPDATE catalogue.places SET
    place_audience = CASE place_audience WHEN 'private' THEN 'club' ELSE place_audience END,
    location_audience = CASE location_audience WHEN 'private' THEN 'club' ELSE location_audience END,
    content_audience = CASE content_audience WHEN 'private' THEN 'club' ELSE content_audience END,
    edit_audience = CASE edit_audience WHEN 'private' THEN 'club' ELSE edit_audience END;
ALTER TABLE catalogue.places ENABLE TRIGGER place_revision_on_update;
ALTER TABLE catalogue.places
    ALTER COLUMN place_audience SET DEFAULT 'club',
    ALTER COLUMN location_audience SET DEFAULT 'club',
    ALTER COLUMN content_audience SET DEFAULT 'club',
    ALTER COLUMN edit_audience SET DEFAULT 'club';
CREATE OR REPLACE FUNCTION catalogue.audience_rank(audience text) RETURNS integer
    LANGUAGE sql IMMUTABLE STRICT
    AS $$ SELECT CASE audience WHEN 'club' THEN 0 WHEN 'registered' THEN 1 WHEN 'public' THEN 2 END $$;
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
