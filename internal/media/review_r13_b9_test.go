package media

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// Review bea0966, batch 9: the videos put together here.

// stuckPiece is a piece the store stopped sending: a read ends only when it
// is closed.
type stuckPiece struct{ reading, closed chan struct{} }

func (s *stuckPiece) Read([]byte) (int, error) {
	close(s.reading)
	<-s.closed
	return 0, errors.New("closed under the read")
}

func (s *stuckPiece) Close() error { close(s.closed); return nil }

// B49-18: closed while the store is stuck in the middle of a piece, the read
// ends and the closing too.
func TestR13B9ClosedInTheMiddleOfAPiece(t *testing.T) {
	was := closeWait
	closeWait = 50 * time.Millisecond
	defer func() { closeWait = was }()
	st := &stuckPiece{reading: make(chan struct{}), closed: make(chan struct{})}
	opened := 0
	open := func() (io.ReadCloser, error) { opened++; return st, nil }
	body := Pieces([]Piece{{Size: 100, Open: open}, {Size: 100, Open: open}})
	read := make(chan error, 1)
	go func() { _, err := io.ReadAll(body); read <- err }()
	<-st.reading
	shut := make(chan error, 1)
	go func() { shut <- body.Close() }()
	for what, ch := range map[string]chan error{"the closing": shut, "the read": read} {
		select {
		case err := <-ch:
			if (what == "the read") != (err != nil) {
				t.Fatalf("%s: %v", what, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s waits for the store", what)
		}
	}
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := body.Read(make([]byte, 1)); err == nil || opened != 1 {
		t.Fatalf("read on after it was closed: %v, %d pieces opened", err, opened)
	}
}

// B49-17: too long is said in seconds; half a minute allowed was "longer than
// 0 minutes".
func TestR13B9TooLongSaysHowLong(t *testing.T) {
	for sec, want := range map[int]string{23: "23 seconds", 63: "63 seconds", 1800: "30 minutes"} {
		if e := AsError(tooLong(sec)); e == nil || e.Code != CodeLong || !strings.HasSuffix(e.Error(), want) {
			t.Errorf("%d: %v", sec, e)
		}
	}
}
