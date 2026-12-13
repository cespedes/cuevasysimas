// What it takes to change one of the long texts of a place by itself (the access, the description, the technical sheet), with no
// page in it: the body of the PATCH. The page that draws the form is text-edit-view.js.

// The text as it is saved: with no spaces around it, and nothing at all is not a text but none.
const cleaned = (value) => String(value ?? '').trim() || null;

// The body of the change of `field` to `value` in `place`, or null if it would change nothing. It says the revision it was
// made on, so that if somebody saved the place in the meantime the API says so instead of overwriting it.
function patchBody(place, field, value) {
  const wanted = cleaned(value);
  if (wanted === cleaned(place[field])) return null;
  return { [field]: wanted, base_revision: place.revision };
}

export { cleaned, patchBody };
