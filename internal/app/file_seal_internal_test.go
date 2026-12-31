package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"io"
	"math/rand/v2"
	"slices"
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
		r := &sealedReader{what: what, size: int64(size), aead: aead, read: func(off, n int64) ([]byte, error) {
			return bytes.Clone(sealed[off:min(off+n, int64(len(sealed)))]), nil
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

// docs/IM_PERF_DESIGN.md LT13: a video read through asks where it is kept
// for more and more at once, up to 1 MB; one moved along begins small again;
// the pieces that came along are not asked for again.
func TestSealedFileReadsAhead(t *testing.T) {
	block, err := aes.NewCipher(randomBytes(32))
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	what, plain := fileWhat("chat_media", "file", "abc"), randomBytes(20<<20)
	sealed := fileKey{id: 7, aead: aead}.seal(what, plain)
	var asked []int64 // pieces at each read
	r := &sealedReader{what: what, size: int64(len(plain)), aead: aead, read: func(off, n int64) ([]byte, error) {
		if (off-fileHead)%(filePiece+filePieceOver) != 0 || off+n > int64(len(sealed)) {
			t.Fatalf("asked for %d from %d", n, off)
		}
		asked = append(asked, (n+filePiece)/(filePiece+filePieceOver))
		return bytes.Clone(sealed[off : off+n]), nil
	}}
	check := func(what string, from, n int64, want ...int64) {
		t.Helper()
		asked = nil
		if _, err := r.Seek(from, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, n)
		if _, err := io.ReadFull(r, got); err != nil || !bytes.Equal(got, plain[from:from+n]) {
			t.Fatalf("%s: %v, or other bytes", what, err)
		}
		if !slices.Equal(asked, want) {
			t.Fatalf("%s: pieces asked for %v, want %v", what, asked, want)
		}
	}
	const p = filePiece
	check("the first bytes", 0, 2, 4)
	check("the rest of what came along", 0, 4*p)
	check("on, in order", 4*p, 20*p, 8, 16)
	check("back within what is here", 13*p+5, 3*p)
	check("moved along the video", 200*p+7, p, 4)
	check("and on from there", 201*p, 8*p, 8)
	check("back to the start", 0, 5*p, 4, 8)
	check("the end", 319*p+9, p-9, 1)

	r = &sealedReader{what: what, size: r.size, aead: aead, read: r.read}
	asked = nil
	if all, err := io.ReadAll(r); err != nil || !bytes.Equal(all, plain) {
		t.Fatalf("read through: %v", err)
	}
	if len(asked) >= 30 || slices.Max(asked) > aheadMost {
		t.Fatalf("20 MB took %d reads: %v", len(asked), asked)
	}

	// a piece broken where it is kept: an error there, each time, and what is
	// before and after it opens
	sealed[fileHead+2*(filePiece+filePieceOver)+100] ^= 1
	r = &sealedReader{what: what, size: r.size, aead: aead, read: r.read}
	for range 2 {
		if _, err := r.Seek(p, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if n, err := io.ReadFull(r, make([]byte, 2*p)); err == nil || n != p {
			t.Fatalf("a broken piece: %d bytes, %v", n, err)
		}
	}
	check("after the broken one", 3*p, p, 4)
}
