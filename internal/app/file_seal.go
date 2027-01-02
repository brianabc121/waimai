package app

import (
	"context"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The files of conversations are kept sealed (docs/SECURITY_DESIGN.md
// §6.2.3): a picture, a voice message, a video and its still, in the
// database or in the private bucket alike, so that neither holds them as
// they were sent. They come in through this server only (never put in the
// bucket by the browser) and go out through it, to the sides of the
// conversation (SEC-7), opened on the way.
//
// A file is sealed in pieces of 64 KiB, so that a piece of a video can be
// read and opened alone (a player asks for ranges): 1 byte version, 4 bytes
// the number of the data key, then each piece as 12 bytes nonce, its text
// and 16 bytes tag. A piece is bound to the file (table, column, token), to
// its number, and the last to being the last: pieces cannot be moved,
// swapped or cut off.

const (
	fileSealV1    = 2
	filePiece     = 64 << 10
	filePieceOver = 12 + 16
	fileHead      = 5
)

// fileWhat names a file as its pieces are bound to: table.column:token.
func fileWhat(table, col, token string) string { return table + "." + col + ":" + token }

func pieceAAD(what string, i int64, last bool) []byte {
	s := "v1|" + what + "#" + strconv.FormatInt(i, 10)
	if last {
		s += "$"
	}
	return []byte(s)
}

// filePieces is how many pieces a file of size bytes is sealed in (an empty
// file is one empty piece).
func filePieces(size int64) int64 { return max(1, (size+filePiece-1)/filePiece) }

// errNotSealedFile and errFileBroken: bytes that will never open, whenever
// asked (not something that failed on the way, as a bucket out of reach)
var (
	errNotSealedFile = errors.New("vault: not a sealed file")
	errFileBroken    = errors.New("vault: the file does not open")
)

// fileLost says a file cannot open now nor ever: its key destroyed, its
// bytes not a sealed file of this key, or nothing left to open (its object
// or its row gone)
func fileLost(err error) bool {
	return errors.Is(err, ErrSealedGone) || errors.Is(err, errNotSealedFile) || errors.Is(err, errFileBroken) ||
		errors.Is(err, ErrNotFound) || errors.Is(err, storage.ErrNotFound) || isNoRows(err)
}

// sealedFileSize is the size of a file of size bytes once sealed.
func sealedFileSize(size int64) int64 { return fileHead + size + filePieces(size)*filePieceOver }

// plainFileSize is the size a sealed file of n bytes had.
func plainFileSize(n int64) (int64, error) {
	body := n - fileHead
	if body < filePieceOver {
		return 0, errNotSealedFile
	}
	// every piece but the last is whole
	whole := (body - 1) / (filePiece + filePieceOver)
	size := whole*filePiece + body - whole*(filePiece+filePieceOver) - filePieceOver
	if size < 0 || sealedFileSize(size) != n {
		return 0, errNotSealedFile
	}
	return size, nil
}

// isSealedFile: the bytes are a sealed file.
func isSealedFile(b []byte) bool { return len(b) >= fileHead+filePieceOver && b[0] == fileSealV1 }

// fileKey is the data key files are sealed with: a file and its still are
// sealed with the same one, whose number their row keeps (sealed_key), for
// the evidence key (keepFileSurvivors).
type fileKey struct {
	id   int32
	aead cipher.AEAD
}

// fileKeyOf is this month's key of a purpose (chat, evidence).
func (a *App) fileKeyOf(ctx context.Context, purpose string) (fileKey, error) {
	id, aead, err := a.sealKey(ctx, purpose)
	return fileKey{id, aead}, err
}

// seal seals a file (what names it, fileWhat).
func (k fileKey) seal(what string, plain []byte) []byte {
	n := filePieces(int64(len(plain)))
	out := make([]byte, fileHead, sealedFileSize(int64(len(plain))))
	out[0] = fileSealV1
	binary.BigEndian.PutUint32(out[1:fileHead], uint32(k.id))
	for i := int64(0); i < n; i++ {
		p := plain[i*filePiece : min((i+1)*filePiece, int64(len(plain)))]
		nonce := randomBytes(k.aead.NonceSize())
		out = append(out, nonce...)
		out = k.aead.Seal(out, nonce, p, pieceAAD(what, i, i == n-1))
	}
	return out
}

// openFile opens a whole sealed file. ErrSealedGone when its key was
// destroyed.
func (a *App) openFile(ctx context.Context, what string, sealed []byte) ([]byte, error) {
	if !isSealedFile(sealed) {
		return nil, errNotSealedFile
	}
	aead, err := a.openKey(ctx, int32(binary.BigEndian.Uint32(sealed[1:fileHead])))
	if err != nil {
		return nil, err
	}
	return openPieces(aead, what, sealed)
}

// openPieces opens the pieces of a sealed file with its key.
func openPieces(aead cipher.AEAD, what string, sealed []byte) ([]byte, error) {
	size, err := plainFileSize(int64(len(sealed)))
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, size)
	n := filePieces(size)
	at := int64(fileHead)
	for i := int64(0); i < n; i++ {
		l := min(filePiece, size-i*filePiece) + filePieceOver
		piece := sealed[at : at+l]
		out, err = aead.Open(out, piece[:12], piece[12:], pieceAAD(what, i, i == n-1))
		if err != nil {
			return nil, fmt.Errorf("vault: %s does not open: %w (%w)", what, errFileBroken, err)
		}
		at += l
	}
	return out, nil
}

// sealedReader reads a sealed file some pieces at a time from where it is kept
// (read: the sealed bytes from off, n of them), giving the file as it was:
// what a player's ranges need. Every read from the bucket is a way there and
// back, so one that goes on where the last ended takes twice as much, up to
// aheadMost, and one elsewhere (the person moved along the video) begins
// small again (docs/IM_PERF_DESIGN.md LT13).
type sealedReader struct {
	ctx  context.Context
	a    *App
	what string
	size int64 // the file's, as it was
	pos  int64
	read func(off, n int64) ([]byte, error)
	aead cipher.AEAD
	// the pieces read last: have of them from piece at on, sealed as they
	// came; bit i of opened says that at+i was opened, where it lies
	at, have int64
	raw      []byte
	opened   uint64
	ahead    int64 // how many were asked for last
}

// aheadLeast and aheadMost are how many pieces are read at once: 256 KB, up
// to 1 MB, which is also what each person watching takes of the memory.
const (
	aheadLeast = 4
	aheadMost  = 16
)

// newSealedReader opens the reading of a sealed file of sealedSize bytes.
func (a *App) newSealedReader(ctx context.Context, what string, sealedSize int64, read func(off, n int64) ([]byte, error)) (*sealedReader, error) {
	size, err := plainFileSize(sealedSize)
	if err != nil {
		return nil, err
	}
	head, err := read(0, fileHead)
	if err != nil {
		return nil, err
	}
	if len(head) != fileHead || head[0] != fileSealV1 {
		return nil, errNotSealedFile
	}
	aead, err := a.openKey(ctx, int32(binary.BigEndian.Uint32(head[1:])))
	if err != nil {
		return nil, err
	}
	return &sealedReader{ctx: ctx, a: a, what: what, size: size, read: read, aead: aead}, nil
}

func (r *sealedReader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	i := r.pos / filePiece
	piece, err := r.piece(i)
	if err != nil {
		return 0, err
	}
	k := copy(p, piece[r.pos-i*filePiece:])
	r.pos += int64(k)
	return k, nil
}

// piece is piece i as it was, read with those after it when it is not here.
func (r *sealedReader) piece(i int64) ([]byte, error) {
	n := filePieces(r.size)
	sealed := func(i int64) int64 { return min(filePiece, r.size-i*filePiece) + filePieceOver }
	if i < r.at || i >= r.at+r.have {
		if r.have > 0 && i == r.at+r.have {
			r.ahead = min(r.ahead*2, aheadMost)
		} else {
			r.ahead = aheadLeast
		}
		have := min(r.ahead, n-i)
		l := (have-1)*(filePiece+filePieceOver) + sealed(i+have-1)
		raw, err := r.read(fileHead+i*(filePiece+filePieceOver), l)
		if err != nil {
			return nil, err
		}
		if int64(len(raw)) != l {
			return nil, io.ErrUnexpectedEOF
		}
		r.at, r.have, r.raw, r.opened = i, have, raw, 0
	}
	from := (i - r.at) * (filePiece + filePieceOver)
	b := r.raw[from : from+sealed(i)]
	if bit := uint64(1) << (i - r.at); r.opened&bit == 0 {
		if _, err := r.aead.Open(b[12:12], b[:12], b[12:], pieceAAD(r.what, i, i == n-1)); err != nil {
			r.have = 0 // what lies there now is nothing
			return nil, fmt.Errorf("vault: %s does not open: %w", r.what, err)
		}
		r.opened |= bit
	}
	return b[12 : len(b)-(filePieceOver-12)], nil
}

func (r *sealedReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.pos
	case io.SeekEnd:
		offset += r.size
	}
	if offset < 0 {
		return 0, ErrValidation("seek before the start")
	}
	r.pos = offset
	return offset, nil
}

// ---- where the sealed files of conversations are kept ----

// sealedMime is the type a sealed file is kept as, in the bucket.
const sealedMime = "application/octet-stream"

// sealedUploadKinds: the kinds of upload whose files are sealed here; the
// browser never puts them in the bucket itself (BeginUpload answers proxy).
var sealedUploadKinds = map[string]bool{"chat": true, "support": true, "chat_video": true, "chat_voice": true, "rider_media": true, "door": true, "house_doc": true}

// errChatFileHere: a file of a conversation is never put in the bucket by
// the browser (BeginUpload answers proxy for them).
var errChatFileHere = ErrValidation("the files of a conversation are sent to this server")

// keepChatFile seals a file of a conversation with k (what names it,
// fileWhat) and keeps it: in the private bucket when there is one, else in
// the database. The bytes have been checked by the caller.
func (a *App) keepChatFile(ctx context.Context, k fileKey, kind string, up Upload, branchID int64, what string) (*placed, error) {
	if up.Token != "" {
		return nil, errChatFileHere
	}
	sealed := k.seal(what, up.Data)
	store := a.uploadStore()
	if store == nil {
		return &placed{Data: sealed, Size: len(up.Data)}, nil
	}
	token, err := a.putObject(ctx, store, kind, up.By, branchID, sealedMime, sealed)
	if err != nil {
		return nil, err
	}
	return &placed{Object: &token, Size: len(up.Data)}, nil
}

// keptPicture is a picture of a conversation as it is kept: itself, and its
// small copy when there is one.
type keptPicture struct{ File, Small placed }

// keepChatPicture is keepChatFile for a picture of a conversation (the row
// token of table), with a copy 480 wide beside it, which the conversation
// shows (docs/IM_PERF_DESIGN.md LT12).
func (a *App) keepChatPicture(ctx context.Context, k fileKey, kind string, up Upload, branchID int64, table, token string) (*keptPicture, error) {
	f, err := a.keepChatFile(ctx, k, kind, up, branchID, fileWhat(table, "file", token))
	if err != nil {
		return nil, err
	}
	p := &keptPicture{File: *f}
	// what goes wrong from here on is no reason to refuse the picture: it is
	// shown itself
	if out, err := media.Copies(ctx, up.Data, media.MidWidth); err == nil && out[0] != nil {
		if s, err := a.keepChatFile(ctx, k, kind, Upload{Data: out[0], By: up.By}, branchID, fileWhat(table, "small", token)); err == nil {
			p.Small = *s
		}
	}
	return p, nil
}

// pictureCols are the columns chatFileBy reads of a picture's row: the
// picture, or (small) its small copy when there is one.
func pictureCols(table string, small bool) string {
	if !small {
		return `'` + table + `', 'file', token, content, object`
	}
	const has = `(small IS NOT NULL OR small_object IS NOT NULL)`
	return `'` + table + `', CASE WHEN ` + has + ` THEN 'small' ELSE 'file' END, token, CASE WHEN ` + has + ` THEN small ELSE content END,
		CASE WHEN ` + has + ` THEN small_object ELSE object END`
}

// chatFileMax caps what is read of a sealed file in one piece (a picture, a
// still): a video is read in ranges.
const chatFileMax = 4 << 20

// objectAt is where an object of the uploads is.
func (a *App) objectAt(ctx context.Context, object string) (storage.Store, storage.Bucket, string, int64, error) {
	store := a.objects()
	if store == nil {
		return nil, "", "", 0, ErrNotFound
	}
	var bucket, key string
	var size int64
	err := a.DB.QueryRow(ctx, `SELECT bucket, key, size FROM uploads WHERE token=$1 AND state='ready'`, object).Scan(&bucket, &key, &size)
	if isNoRows(err) {
		return nil, "", "", 0, ErrNotFound
	}
	return store, storage.Bucket(bucket), key, size, err
}

// errNotSealed: every file of a conversation is kept sealed; one that is not
// is not given out.
var errNotSealed = errors.New("vault: a file of a conversation kept as it was sent")

// chatFileOf opens a whole file of a conversation from what its row holds:
// its bytes here, or its object. One whose key was destroyed reads as gone.
func (a *App) chatFileOf(ctx context.Context, what string, data []byte, object *string) (File, error) {
	if object != nil && (data == nil || !a.readMovedFromDB(ctx)) {
		store, bucket, key, _, err := a.objectAt(ctx, *object)
		if err != nil {
			return File{}, err
		}
		if data, err = store.Get(ctx, bucket, key, chatFileMax, ""); err != nil {
			return File{}, wrap("read file", err)
		}
	}
	if !isSealedFile(data) {
		return File{}, errNotSealed
	}
	plain, err := a.openFile(ctx, what, data)
	if errors.Is(err, ErrSealedGone) {
		return File{}, ErrNotFound
	}
	return File{Data: plain}, err
}

// chatFileBy runs a query that answers the table, which file of the row (file,
// small or poster), the token, the bytes and the object of one file, and
// opens it.
func (a *App) chatFileBy(ctx context.Context, query string, args ...any) (File, error) {
	var table, col, token string
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, query, args...).Scan(&table, &col, &token, &data, &object)
	if isNoRows(err) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	return a.chatFileOf(ctx, fileWhat(table, col, token), data, object)
}

// chatFileReader reads a sealed file of a conversation in ranges: from the
// column content of its row (table, token), or from its object.
func (a *App) chatFileReader(ctx context.Context, table, token string, object *string) (*sealedReader, error) {
	what := fileWhat(table, "file", token)
	if object != nil {
		store, bucket, key, size, err := a.objectAt(ctx, *object)
		if err != nil {
			return nil, err
		}
		return a.newSealedReader(ctx, what, size, func(off, n int64) ([]byte, error) {
			b, err := store.GetRange(ctx, bucket, key, off, n)
			return b, wrap("read file", err)
		})
	}
	var size int64
	if err := a.DB.QueryRow(ctx, `SELECT octet_length(content) FROM `+table+` WHERE token=$1`, token).Scan(&size); err != nil {
		return nil, err
	}
	return a.newSealedReader(ctx, what, size, func(off, n int64) ([]byte, error) {
		var b []byte
		err := a.DB.QueryRow(ctx, `SELECT substring(content FROM $2::int FOR $3::int) FROM `+table+` WHERE token=$1`, token, off+1, n).Scan(&b)
		return b, err
	})
}

// ---- the files still kept when their key goes ----

// chatFileCol is one file of a row: its name in the binding (fileWhat), the
// column of its bytes, and of its object ("" for none).
type chatFileCol struct{ col, content, object string }

// chatFilePlaces are where the files of conversations are kept; kind is the
// kind of upload a file sealed again goes into the bucket as.
var chatFilePlaces = []struct {
	table, kind string
	cols        []chatFileCol
}{
	{"chat_images", "chat", []chatFileCol{{"file", "content", "object"}, {"small", "small", "small_object"}}},
	{"support_images", "support", []chatFileCol{{"file", "content", "object"}, {"small", "small", "small_object"}}},
	{"chat_group_images", "chat", []chatFileCol{{"file", "content", "object"}, {"small", "small", "small_object"}}},
	{"chat_media", "chat_video", []chatFileCol{{"file", "content", "object"}, {"poster", "poster", "poster_object"}}},
	{"telegram_files", "chat_video", []chatFileCol{{"file", "content", "object"}, {"small", "small", "small_object"}}},
	{"rider_media", "rider_media", []chatFileCol{{"file", "content", "object"}, {"poster", "poster", "poster_object"}, {"small", "small", "small_object"}}},
}

// keepFileSurvivors runs before data keys are destroyed, as keepSurvivors
// does for words: the files still kept under them (a conversation reported
// and not dealt with yet, or a while after) are sealed again with this
// month's evidence key; an object sealed again is a new object, and the old
// one goes with the uploads no row uses. A file that does not open (its key
// gone, its bytes broken) never will: its row goes, and the message says the
// file has expired; any other failure stops here, keys kept.
func (a *App) keepFileSurvivors(ctx context.Context, keys []int32) error {
	var k *fileKey
	for _, p := range chatFilePlaces {
		rows, err := a.DB.Query(ctx, `SELECT token FROM `+p.table+` WHERE sealed_key = ANY($1)`, keys)
		if err != nil {
			return err
		}
		tokens, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, token := range tokens {
			if k == nil {
				ek, err := a.fileKeyOf(ctx, "evidence")
				if err != nil {
					return err
				}
				k = &ek
			}
			set, args, err := a.sealFileAgain(ctx, *k, p.table, p.kind, p.cols, token)
			// only a file that will never open goes; anything else (the
			// bucket out of reach for a minute, the database) stops the
			// keys being destroyed today, to try again tomorrow with them
			// whole (review 5b80f72 B12a-3)
			if err != nil && !fileLost(err) {
				return fmt.Errorf("chat: %s %s not sealed again: %w", p.table, token, err)
			}
			if err != nil {
				log.Printf("chat: %s %s kept as expired: %v", p.table, token, err)
				if _, err := a.DB.Exec(ctx, `DELETE FROM `+p.table+` WHERE token=$1`, token); err != nil {
					return err
				}
				continue
			}
			args = append(args, k.id, token)
			set = append(set, fmt.Sprintf("sealed_key=$%d", len(args)-1))
			if _, err := a.DB.Exec(ctx, `UPDATE `+p.table+` SET `+strings.Join(set, ", ")+fmt.Sprintf(` WHERE token=$%d`, len(args)), args...); err != nil {
				return err
			}
		}
	}
	return nil
}

// sealFileAgain opens the files of a row and seals them with k: what to set
// on the row.
func (a *App) sealFileAgain(ctx context.Context, k fileKey, table, kind string, cols []chatFileCol, token string) ([]string, []any, error) {
	var set []string
	var args []any
	for _, c := range cols {
		obj := "NULL::text"
		if c.object != "" {
			obj = c.object
		}
		var data []byte
		var object *string
		if err := a.DB.QueryRow(ctx, `SELECT `+c.content+`, `+obj+` FROM `+table+` WHERE token=$1`, token).Scan(&data, &object); err != nil {
			return nil, nil, err
		}
		if data == nil && object == nil {
			continue
		}
		sealed := data
		if object != nil && (data == nil || !a.readMovedFromDB(ctx)) {
			store, bucket, key, size, err := a.objectAt(ctx, *object)
			if err != nil {
				return nil, nil, err
			}
			if sealed, err = store.Get(ctx, bucket, key, size+1, ""); err != nil {
				return nil, nil, err
			}
		}
		what := fileWhat(table, c.col, token)
		plain, err := a.openFile(ctx, what, sealed)
		if err != nil {
			return nil, nil, err
		}
		again := k.seal(what, plain)
		if data != nil {
			args = append(args, again)
			set = append(set, fmt.Sprintf("%s=$%d", c.content, len(args)))
		}
		if object != nil {
			store := a.objects()
			if store == nil {
				return nil, nil, ErrNotFound
			}
			to, err := a.putObject(ctx, store, kind, UploadActor{Type: "system"}, 0, sealedMime, again)
			if err != nil {
				return nil, nil, err
			}
			args = append(args, to)
			set = append(set, fmt.Sprintf("%s=$%d", c.object, len(args)))
		}
	}
	return set, args, nil
}
