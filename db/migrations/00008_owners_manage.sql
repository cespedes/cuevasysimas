-- +goose Up
-- Whoever made a place manages it: from now on a place starts with a grant of `manage` to the person who made it
-- (see places.OwnerGrant). The places that exist get it too: each is granted, to manage, to the person its
-- creator's account is linked to, unless it is already granted to them. An account with no identity (a service)
-- gets nothing, and neither does a subject that cannot be named as a principal.
INSERT INTO catalogue.place_grants (place_id, principal, level)
SELECT p.id, 'person:' || i.issuer || ':' || i.subject, 'manage'
FROM catalogue.places p
JOIN catalogue.account_identities i ON i.account_id = p.created_by
WHERE i.subject = btrim(i.subject)
  AND i.subject !~ '[[:cntrl:]]'
  AND i.issuer !~ '[:/]'
  AND char_length('person:' || i.issuer || ':' || i.subject) <= 300
ON CONFLICT (place_id, principal) DO NOTHING;

-- +goose Down
-- A person who was granted to manage a place they made by hand before this migration loses it too: the rows
-- cannot be told apart.
DELETE FROM catalogue.place_grants g
USING catalogue.places p, catalogue.account_identities i
WHERE g.place_id = p.id AND i.account_id = p.created_by
  AND g.level = 'manage' AND g.principal = 'person:' || i.issuer || ':' || i.subject;
