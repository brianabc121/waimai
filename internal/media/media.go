// Package media does the work on files people upload that runs other
// people's code on them: ffmpeg on voice messages and videos, the
// spreadsheet reader on .xlsx files (docs/SECURITY_DESIGN.md SEC-2, SEC-11,
// Q18). In production it runs in its own container (cmd/media): no
// database, no key, no internet, a read-only disk, so that a file made to
// break ffmpeg or the reader finds nothing there. The api reaches it with
// Remote; tests and a machine without MEDIA_URL use Local, in the process.
package media

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// Worker does the work, here or in the media container.
type Worker interface {
	// Transcode turns a recording into what every phone plays (kind voice
	// or video; voice_long: a voice message from elsewhere).
	Transcode(ctx context.Context, kind string, in []byte) (*Recording, error)
	// Sheet reads the first sheet of a workbook: its rows, each a row of
	// cells; raw leaves numbers and dates as stored (as typed), else as
	// the sheet shows them.
	Sheet(ctx context.Context, in []byte, raw bool) ([][]string, error)
	// Sticker checks a picture uploaded as a sticker (kind static) or a GIF
	// (kind gif) and makes the files it is shown with; what is wrong with
	// it is said in Problems. stillMS is when a GIF's still is taken.
	Sticker(ctx context.Context, kind string, in []byte, stillMS int) (*StickerMedia, error)
	// Recordings says whether ffmpeg is there.
	Recordings(ctx context.Context) bool
	// Video turns a training video of at most maxSec seconds into an MP4
	// of at most 720p (docs/TRAINING_DESIGN.md §12); Done removes it.
	Video(ctx context.Context, in io.Reader, maxSec int) (*Video, error)
	// Long makes a video of the plaza of its pieces, as Pieces reads them
	// (long.go); Close it.
	Long(ctx context.Context, pieces io.Reader, in LongIn) (*LongVideo, error)
	// PDF draws the first maxPages pages of a PDF as JPEG pictures.
	PDF(ctx context.Context, in io.Reader, maxPages int) (*Pages, error)
	// Documents says whether PDFs can be drawn (poppler is there).
	Documents(ctx context.Context) bool
	// Picture draws a picture fetched from a link again as a JPEG
	// (picture.go).
	Picture(ctx context.Context, in []byte) (*Picture, error)
}

// Recording is a transcoded recording: the file (M4A for a voice message,
// MP4 for a video), a still picture of a video, and the length.
type Recording struct {
	Content []byte
	Poster  []byte
	Seconds int
}

// Limits of the work.
const (
	VoiceMaxSec = 60
	VideoMaxSec = 30
	// VoiceLongMaxSec: a voice message that came from Telegram (kind
	// voice_long), where they may be longer than ours
	VoiceLongMaxSec = 600
	// SheetMaxRows and SheetMaxCells: what one sheet may hold (each
	// import has its own, smaller, limit on the rows that count)
	SheetMaxRows  = 20000
	SheetMaxCells = 2_000_000
)

// Error is a problem with the file, to be told to whoever sent it. Code is
// one of the constants below.
type Error struct {
	Code string `json:"code"`
	Msg  string `json:"msg"`
	// Row is the sheet's row that could not be read (CodeRow).
	Row int `json:"row,omitempty"`
}

func (e *Error) Error() string { return e.Msg }

const (
	CodeNoTools  = "no_tools"  // ffmpeg is not there
	CodeBad      = "bad_media" // not a recording ffmpeg reads
	CodeShort    = "too_short"
	CodeLong     = "too_long"
	CodeNotSheet = "not_sheet" // not an .xlsx file
	CodeNoSheets = "no_sheets"
	CodeSheet    = "bad_sheet" // the first sheet cannot be read
	CodeRow      = "bad_row"
	CodeBig      = "too_big"
)

func fail(code, msg string) *Error { return &Error{Code: code, Msg: msg} }

// AsError is the file's problem err says, nil when it is another failure.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// For is the worker MEDIA_URL names: the media container, or this process
// when it is empty.
func For(url string) Worker {
	if url == "" {
		return Local{}
	}
	return NewRemote(url)
}

var errKind = fmt.Errorf("media: kind must be voice or video")
