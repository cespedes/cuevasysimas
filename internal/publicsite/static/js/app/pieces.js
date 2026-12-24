// The pieces that a host may plug into the pages of the application: what a home has that the other does not (the activities of
// a club). `host.pieces` is optional and so is each piece; with none, the pages are as they are. A piece is a function that
// draws inside the box it is given and asks only its own host for what it needs. docs/integration.md says what each one takes.

// The piece of that name that the host brings, or null.
const pieceOf = (host, name) => {
  const piece = host.pieces?.[name];
  return typeof piece === 'function' ? piece : null;
};

// Runs a piece in its box. A piece is the host's own code: if it fails, at once or later, it is told to `onError` and the
// page goes on.
async function runPiece(piece, box, subject, onError) {
  try {
    await piece(box, subject);
  } catch (e) {
    onError(e);
  }
}

export { pieceOf, runPiece };
