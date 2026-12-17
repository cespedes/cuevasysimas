// The logic of the photos and documents of a place (static/js/app/files.js). Run it with
// `node --test internal/publicsite/jstest/*.test.mjs`.
import assert from 'node:assert/strict';
import test from 'node:test';

assert.equal(typeof window, 'undefined');
assert.equal(typeof document, 'undefined');
const f = await import('../static/js/app/files.js');

test('the files are not more open than the location, and are attached by who may change them', () => {
  assert.equal(f.mayHaveFiles({}), true);
  assert.equal(f.mayHaveFiles({ withheld: ['coordinates'] }), false);
  assert.equal(f.mayHaveFiles({ withheld: ['files'] }), false);
  assert.equal(f.mayHaveFiles({ withheld: ['sheet'] }), true);
  assert.equal(f.mayAttach({ editable: ['place', 'files'] }), true);
  assert.equal(f.mayAttach({ editable: ['place'] }), false);
  assert.equal(f.mayAttach({ editable: ['files'], withheld: ['coordinates'] }), false);
  assert.equal(f.mayAttach({}), false);
});

test('the weight of a file is told as people read it', () => {
  assert.equal(f.humanSize(0), '0 B');
  assert.equal(f.humanSize(340), '340 B');
  assert.equal(f.humanSize(12500), '12,5 kB');
  assert.equal(f.humanSize(3200000), '3,2 MB');
  assert.equal(f.humanSize(10 << 20), '10,5 MB');
  assert.equal(f.humanSize(2000), '2 kB');
  assert.equal(f.humanSize(123456), '123 kB');
  assert.equal(f.humanSize(-1), '');
  assert.equal(f.humanSize(undefined), '');
});

test('a file of the list is described with its caption as its label, and whether it is an image', () => {
  const d = f.describeFile({ id: 3, file_name: 'boca.png', title: 'La boca', content_type: 'image/png', file_size: 2048, uploaded_by: 'Ana', removable: true });
  assert.deepEqual(d, { id: 3, name: 'boca.png', title: 'La boca', label: 'La boca', image: true, size: '2 kB', by: 'Ana', removable: true });
  const doc = f.describeFile({ id: 4, file_name: 'permiso.pdf', content_type: 'application/pdf', file_size: 10 });
  assert.equal(doc.label, 'permiso.pdf');
  assert.equal(doc.image, false);
  assert.equal(doc.removable, false);
});

test('a file that cannot be sent is said before it is', () => {
  assert.equal(f.checkFile(undefined), 'Elige un fichero.');
  assert.equal(f.checkFile({ size: 0 }), 'El fichero está vacío.');
  assert.match(f.checkFile({ size: f.MAX_FILE_SIZE + 1 }), /demasiado grande/);
  assert.equal(f.checkFile({ size: f.MAX_FILE_SIZE }), '');
});

test('the form has the file and the caption only if there is one', () => {
  class Form {
    constructor() {
      this.fields = [];
    }
    append(k, v) {
      this.fields.push([k, v]);
    }
  }
  assert.deepEqual(f.uploadForm('F', '  La boca ', Form).fields, [['file', 'F'], ['title', 'La boca']]);
  assert.deepEqual(f.uploadForm('F', '  ', Form).fields, [['file', 'F']]);
  assert.deepEqual(f.uploadForm('F', undefined, Form).fields, [['file', 'F']]);
});
