package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"io"
	"testing"
	"testing/iotest"
)

// A chat's video is sealed as it is read and opened as it is read
// (videos_chat.go): the same file as sealing it at once makes, whatever its
// size, read in whatever pieces; one cut short or changed does not pass.
func TestSealingStreams(t *testing.T) {
	block, err := aes.NewCipher(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	k := fileKey{id: 42, aead: aead}
	what := fileWhat("videos", "part", "t/1")
	for _, size := range []int{0, 1, filePiece - 1, filePiece, filePiece + 1, 3*filePiece + 77} {
		plain := make([]byte, size)
		for i := range plain {
			plain[i] = byte(i * 31)
		}
		// read a byte at a time, the plain file given a byte at a time too
		sealed, err := io.ReadAll(iotest.OneByteReader(newSealing(k, what, iotest.OneByteReader(bytes.NewReader(plain)), int64(size))))
		if err != nil {
			t.Fatalf("%d: %v", size, err)
		}
		if int64(len(sealed)) != sealedFileSize(int64(size)) || !isSealedFile(sealed) || sealed[4] != 42 {
			t.Fatalf("%d: sealed to %d bytes", size, len(sealed))
		}
		if got, err := openPieces(aead, what, sealed); err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: opened at once: %v", size, err)
		}
		u := &unsealing{rc: io.NopCloser(bytes.NewReader(sealed[fileHead:])), aead: aead, what: what, size: int64(size), n: filePieces(int64(size)),
			in: make([]byte, filePiece+filePieceOver)}
		if got, err := io.ReadAll(iotest.OneByteReader(u)); err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%d: opened as read: %v", size, err)
		}
		// cut short, or bound to another file: no
		u = &unsealing{rc: io.NopCloser(bytes.NewReader(sealed[fileHead : len(sealed)-1])), aead: aead, what: what, size: int64(size),
			n: filePieces(int64(size)), in: make([]byte, filePiece+filePieceOver)}
		if _, err := io.ReadAll(u); err == nil {
			t.Fatalf("%d: cut short, it opened", size)
		}
		u = &unsealing{rc: io.NopCloser(bytes.NewReader(sealed[fileHead:])), aead: aead, what: what + "x", size: int64(size),
			n: filePieces(int64(size)), in: make([]byte, filePiece+filePieceOver)}
		if _, err := io.ReadAll(u); err == nil {
			t.Fatalf("%d: another file's, it opened", size)
		}
	}
	// a body shorter than it said does not seal
	if _, err := io.ReadAll(newSealing(k, what, bytes.NewReader(make([]byte, 10)), 11)); err != io.ErrUnexpectedEOF {
		t.Fatalf("short body: %v", err)
	}
}
