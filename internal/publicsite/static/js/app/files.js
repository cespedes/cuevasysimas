// The logic of the photos and documents of a place, with no page in it: whether a place has them for this person, how a
// file is told, and what is checked before it is sent. The section that draws them is files-view.js.

// The most that a file may weigh, as the API says it (10 MiB).
const MAX_FILE_SIZE = 10 << 20;

// The files are not more open than where the place is: a person who may not see the location, or the files, has none.
function mayHaveFiles(place) {
  const withheld = place.withheld || [];
  return !withheld.includes('files') && !withheld.includes('coordinates');
}

// Whether the person may attach files: the place says it lets them change that part.
const mayAttach = (place) => mayHaveFiles(place) && (place.editable || []).includes('files');

// The weight of a file as people read it: "340 B", "12,5 kB", "3,2 MB" (the decimal comma of Spanish).
function humanSize(bytes) {
  if (!Number.isFinite(bytes) || bytes < 0) return '';
  if (bytes < 1000) return `${bytes} B`;
  const units = ['kB', 'MB', 'GB'];
  let value = bytes;
  let unit = -1;
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000;
    unit++;
  }
  const text = value >= 100 ? String(Math.round(value)) : value.toFixed(1).replace(/\.0$/, '');
  return `${text.replace('.', ',')} ${units[unit]}`;
}

// A file of the list as the page shows it: what to call it, whether it is an image, its weight and whether it may be
// removed.
function describeFile(file) {
  return {
    id: file.id,
    name: file.file_name,
    title: file.title || '',
    label: file.title || file.file_name,
    image: String(file.content_type || '').startsWith('image/'),
    size: humanSize(file.file_size),
    by: file.uploaded_by || '',
    removable: Boolean(file.removable),
  };
}

// What is wrong with the file that was chosen, said to the person, or '' if it may be sent: nothing chosen, empty, or
// too big. What type is allowed is for the server to say: it depends on who attaches.
function checkFile(file) {
  if (!file) return 'Elige un fichero.';
  if (file.size === 0) return 'El fichero está vacío.';
  if (file.size > MAX_FILE_SIZE) return 'El fichero es demasiado grande: como mucho 10 MB.';
  return '';
}

// The form that the API takes to attach a file.
function uploadForm(file, title, FormDataClass = FormData) {
  const form = new FormDataClass();
  form.append('file', file);
  const caption = String(title ?? '').trim();
  if (caption) form.append('title', caption);
  return form;
}

export { MAX_FILE_SIZE, checkFile, describeFile, humanSize, mayAttach, mayHaveFiles, uploadForm };
