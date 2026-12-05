package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"io"
	"math/rand/v2"
	"testing"
)

// The sealed files of conversations (file_seal.go), without a database: a
// file is sealed in pieces, opens whole or a range at a time, and its pieces
// cannot be swapped, moved to another file or cut off.
func TestSealedFilePieces(t *testing.T) {
	block, err := aes.NewCipher(randomBytes(32))
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	k := fileKey{id: 7, aead: aead}
	what := fileWhat("chat_media", "file", "abc")
	for _, size := range []int{0, 1, 100, filePiece - 1, filePiece, filePiece + 1, 3*filePiece + 5} {
		plain := randomBytes(size)
		sealed := k.seal(what, plain)
		if int64(len(sealed)) != sealedFileSize(int64(size)) || !isSealedFile(sealed) || sealed[4] != 7 {
			t.Fatalf("%d bytes sealed as %d", size, len(sealed))
		}
		if n, err := plainFileSize(int64(len(sealed))); err != nil || n != int64(size) {
			t.Fatalf("%d bytes sealed: the size back is %d %v", size, n, err)
		}
		if size > 16 && bytes.Contains(sealed, plain[:16]) {
			t.Fatalf("%d bytes: the file shows through", size)
		}
		back, err := openPieces(aead, what, sealed)
		if err != nil || !bytes.Equal(back, plain) {
			t.Fatalf("%d bytes opened: %v", size, err)
		}
		if _, err := openPieces(aead, fileWhat("chat_media", "poster", "abc"), sealed); err == nil {
			t.Fatalf("%d bytes opened as another file", size)
		}
		// read in ranges, as a player asks
		r := &sealedReader{what: what, size: int64(size), aead: aead, at: -1, read: func(off, n int64) ([]byte, error) {
			return sealed[off:min(off+n, int64(len(sealed)))], nil
		}}
		if all, err := io.ReadAll(r); err != nil || !bytes.Equal(all, plain) {
			t.Fatalf("%d bytes read through: %v", size, err)
		}
		if end, _ := r.Seek(0, io.SeekEnd); end != int64(size) {
			t.Fatalf("%d bytes: the end at %d", size, end)
		}
		for range 20 {
			if size == 0 {
				break
			}
			off := rand.IntN(size)
			n := min(rand.IntN(3*filePiece/2)+1, size-off)
			if _, err := r.Seek(int64(off), io.SeekStart); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, n)
			if _, err := io.ReadFull(r, got); err != nil || !bytes.Equal(got, plain[off:off+n]) {
				t.Fatalf("%d bytes: %d from %d: %v", size, n, off, err)
			}
		}
	}

	plain := randomBytes(3*filePiece + 5)
	sealed := k.seal(what, plain)
	whole := filePiece + filePieceOver
	// two pieces swapped
	swapped := bytes.Clone(sealed)
	copy(swapped[fileHead:], sealed[fileHead+whole:fileHead+2*whole])
	copy(swapped[fileHead+whole:], sealed[fileHead:fileHead+whole])
	if _, err := openPieces(aead, what, swapped); err == nil {
		t.Fatal("pieces swapped open")
	}
	// the last piece cut off: the one before it was not the last
	if _, err := openPieces(aead, what, sealed[:fileHead+3*whole]); err == nil {
		t.Fatal("a file cut short opens")
	}
	// a byte changed
	bad := bytes.Clone(sealed)
	bad[len(bad)-20] ^= 1
	if _, err := openPieces(aead, what, bad); err == nil {
		t.Fatal("a changed file opens")
	}
	for _, n := range []int64{0, fileHead, fileHead + filePieceOver - 1, fileHead + filePieceOver + filePiece + 1} {
		if _, err := plainFileSize(n); err == nil {
			t.Fatalf("%d bytes taken for a sealed file", n)
		}
	}
}
