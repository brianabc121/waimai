package app

import (
	"context"
	"net/http"

	"github.com/brianabc121/waimai/internal/media"
)

// Voice messages and short videos of the rider chat
// (docs/RIDER_CHAT_DESIGN.md §5). Phones record in different formats (WebM
// with Opus on Android, MP4 on an iPhone), and not every phone plays every
// one of them, so each upload is turned into what all of them play: AAC in an
// M4A file for a voice message, H.264 in an MP4 for a video. ffmpeg does it,
// in the media worker (internal/media); without ffmpeg there no voice
// messages and videos are offered.

const (
	RiderVoiceMaxBytes = 2 << 20
	RiderVideoMaxBytes = 25 << 20
	riderVoiceMaxSec   = 60
	riderVideoMaxSec   = 30
	riderVoicesPerHour = 30
	riderVideosPerHour = 5
)

var errNoMediaTools = Err(http.StatusServiceUnavailable, "RIDER_CHAT_NO_MEDIA", "this server cannot take voice messages and videos")

var errBadMedia = ErrValidation("the file could not be read as a recording")

// recordingsOn says voice messages and videos can be taken: the media
// worker has ffmpeg.
func (a *App) recordingsOn() bool { return a.media.Recordings(context.Background()) }

// transcode turns an upload into the common format, in the media worker
// (docs/SECURITY_DESIGN.md Q18). kind is voice or video; it returns the
// file, a still picture (videos only) and the length in seconds.
func (a *App) transcode(ctx context.Context, kind string, in []byte) (content, poster []byte, sec int, err error) {
	rec, err := a.media.Transcode(ctx, kind, in)
	if err != nil {
		switch e := media.AsError(err); {
		case e == nil:
			return nil, nil, 0, wrap("transcode", err)
		case e.Code == media.CodeNoTools:
			return nil, nil, 0, errNoMediaTools
		case e.Code == media.CodeShort, e.Code == media.CodeLong:
			return nil, nil, 0, ErrValidation(e.Msg)
		}
		return nil, nil, 0, errBadMedia
	}
	return rec.Content, rec.Poster, rec.Seconds, nil
}

// AddRiderChatVoice keeps a voice message one side recorded and returns its token.
func (a *App) AddRiderChatVoice(ctx context.Context, v RiderChatViewer, orderID int64, recording []byte) (string, error) {
	return a.addRiderRecording(ctx, v, orderID, "voice", "audio/mp4", recording, RiderVoiceMaxBytes, riderVoicesPerHour)
}

// AddRiderChatVideo keeps a short video one side took and returns its token.
func (a *App) AddRiderChatVideo(ctx context.Context, v RiderChatViewer, orderID int64, recording []byte) (string, error) {
	return a.addRiderRecording(ctx, v, orderID, "video", "video/mp4", recording, RiderVideoMaxBytes, riderVideosPerHour)
}

func (a *App) addRiderRecording(ctx context.Context, v RiderChatViewer, orderID int64, kind, mime string, recording []byte, maxBytes, perHour int) (string, error) {
	if len(recording) == 0 || len(recording) > maxBytes {
		return "", Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	}
	// refused before the work, when it is clear already that it cannot be sent
	if err := a.riderChatCanAdd(ctx, v, orderID, kind, perHour); err != nil {
		return "", err
	}
	content, poster, sec, err := a.transcode(ctx, kind, recording)
	if err != nil {
		return "", err
	}
	return a.addRiderMedia(ctx, v, orderID, kind, mime, content, poster, sec, perHour)
}
