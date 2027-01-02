// Package telegram talks to the Telegram Bot API (https://core.telegram.org/
// bots/api, docs/TELEGRAM_DESIGN.md).
//
// A bot's token is its whole power, and the API puts it in the address of
// every request: no error of this package carries an address, and nothing
// here is logged (HT24).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Host is the only place requests go to (but in tests).
const Host = "https://api.telegram.org"

const (
	// MaxDownload is the largest file a bot may fetch.
	MaxDownload = 20 << 20
	// MaxUpload is the largest file a bot may send; a picture, MaxPhoto.
	MaxUpload = 50 << 20
	MaxPhoto  = 10 << 20
	// TextMax is how long a message may be, in UTF-16 units.
	TextMax = 4096
	// answerMax caps an answer that is read.
	answerMax = 8 << 20
)

// Client sends requests to Base.
type Client struct {
	Base string
	HTTP *http.Client
}

// New makes a client; base "" is Telegram itself.
func New(base string) *Client {
	if base == "" {
		base = Host
	}
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			MaxIdleConnsPerHost:   32,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
			ExpectContinueTimeout: time.Second,
		},
		// Telegram does not send elsewhere: following would take the token along
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Error is what went wrong with a request. Its text never has the address.
type Error struct {
	Method string
	// Code and Description are Telegram's answer; Code 0: none came.
	Code        int
	Description string
	// RetryAfter: too many requests, try again after this many seconds.
	RetryAfter int
	// Unsure: no answer came after the request had gone out, so it may have
	// been done.
	Unsure bool
}

func (e *Error) Error() string {
	if e.Code == 0 {
		return "telegram: " + e.Method + ": " + e.Description
	}
	return fmt.Sprintf("telegram: %s: %d %s", e.Method, e.Code, e.Description)
}

// AsError is the Error in err, nil when it has none.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

func (e *Error) says(words string) bool {
	return strings.Contains(strings.ToLower(e.Description), words)
}

// BadToken: the token is not (or no longer) a bot's.
func (e *Error) BadToken() bool {
	return e.Code == http.StatusUnauthorized || (e.Code == http.StatusNotFound && e.says("not found") && !e.says("message"))
}

// Gone: this person cannot be written to: they stopped the bot, deleted
// their account, or never began.
func (e *Error) Gone() bool {
	return e.Code == http.StatusForbidden || (e.Code == http.StatusBadRequest && (e.says("chat not found") || e.says("user is deactivated") || e.says("peer_id_invalid")))
}

// TooLarge: the file is more than Telegram takes.
func (e *Error) TooLarge() bool {
	return e.Code == http.StatusRequestEntityTooLarge || (e.Code == http.StatusBadRequest && e.says("too big")) || e.says("too large")
}

// Conflict: someone else fetches the same bot's messages.
func (e *Error) Conflict() bool { return e.Code == http.StatusConflict }

// Again: worth another try by itself: nothing was done.
func (e *Error) Again() bool {
	return !e.Unsure && (e.Code == 0 || e.Code == http.StatusTooManyRequests || e.Code >= 500)
}

var tokenRe = regexp.MustCompile(`^([0-9]{5,20}):[A-Za-z0-9_-]{30,64}$`)

// ParseToken takes a token out of what was pasted (the whole message of
// BotFather does too), and says which bot's it is.
func ParseToken(pasted string) (token string, botID int64, ok bool) {
	for _, w := range strings.FieldsFunc(pasted, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == ':' || r == '_' || r == '-')
	}) {
		if m := tokenRe.FindStringSubmatch(w); m != nil {
			id, err := strconv.ParseInt(m[1], 10, 64)
			return w, id, err == nil
		}
	}
	return "", 0, false
}

// File is a file sent along with a request.
type File struct {
	Field, Name string
	Data        []byte
}

type answer struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// Call asks for a method with params, and reads its result into out (nil:
// not wanted). Files go as a form.
func (c *Client) Call(ctx context.Context, token, method string, params map[string]any, out any, files ...File) error {
	var body bytes.Buffer
	kind := "application/json"
	if len(files) == 0 {
		if params == nil {
			params = map[string]any{}
		}
		if err := json.NewEncoder(&body).Encode(params); err != nil {
			return &Error{Method: method, Description: "cannot write the request"}
		}
	} else {
		w := multipart.NewWriter(&body)
		for k, v := range params {
			s, ok := v.(string)
			if !ok {
				b, err := json.Marshal(v)
				if err != nil {
					return &Error{Method: method, Description: "cannot write the request"}
				}
				s = string(b)
			}
			if err := w.WriteField(k, s); err != nil {
				return &Error{Method: method, Description: "cannot write the request"}
			}
		}
		for _, f := range files {
			p, err := w.CreateFormFile(f.Field, f.Name)
			if err == nil {
				_, err = p.Write(f.Data)
			}
			if err != nil {
				return &Error{Method: method, Description: "cannot write the request"}
			}
		}
		if err := w.Close(); err != nil {
			return &Error{Method: method, Description: "cannot write the request"}
		}
		kind = w.FormDataContentType()
	}
	// once its headers are out, a request without an answer may have been done
	var out1 atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { out1.Store(true) }})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Base+"/bot"+token+"/"+method, &body)
	if err != nil {
		return &Error{Method: method, Description: "cannot write the request"}
	}
	req.Header.Set("Content-Type", kind)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return &Error{Method: method, Description: why(err), Unsure: out1.Load()}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, answerMax))
	if err != nil {
		return &Error{Method: method, Description: why(err), Unsure: true}
	}
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil {
		// a page of something in between: what it did is known by its status
		return &Error{Method: method, Code: res.StatusCode, Description: "not an answer of Telegram", Unsure: res.StatusCode < 400 || res.StatusCode == http.StatusGatewayTimeout}
	}
	if !a.OK {
		if a.ErrorCode == 0 {
			a.ErrorCode = res.StatusCode
		}
		return &Error{Method: method, Code: a.ErrorCode, Description: clean(a.Description, token), RetryAfter: a.Parameters.RetryAfter}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(a.Result, out); err != nil {
		return &Error{Method: method, Description: "cannot read the answer", Unsure: true}
	}
	return nil
}

// why says what failed on the way without the address, which http's own
// errors have in them.
func why(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "stopped"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "no answer in time"
	}
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.As(err, &dns):
		return "the address is not found"
	case errors.As(err, &op):
		return "cannot connect (" + op.Op + ")"
	}
	return "the connection broke"
}

func clean(s, token string) string {
	s = strings.ReplaceAll(s, token, "…")
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "")
	}
	return s
}

// Download fetches the file a file_id names.
func (c *Client) Download(ctx context.Context, token, fileID string) ([]byte, error) {
	var f struct {
		Path string `json:"file_path"`
		Size int64  `json:"file_size"`
	}
	if err := c.Call(ctx, token, "getFile", map[string]any{"file_id": fileID}, &f); err != nil {
		return nil, err
	}
	if f.Size > MaxDownload {
		return nil, &Error{Method: "getFile", Code: http.StatusBadRequest, Description: "file is too big"}
	}
	if f.Path == "" || strings.Contains(f.Path, "..") || strings.ContainsAny(f.Path, "?#\\") {
		return nil, &Error{Method: "getFile", Code: http.StatusBadRequest, Description: "no path"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/file/bot"+token+"/"+strings.TrimLeft(f.Path, "/"), nil)
	if err != nil {
		return nil, &Error{Method: "file", Description: "cannot write the request"}
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &Error{Method: "file", Description: why(err)}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &Error{Method: "file", Code: res.StatusCode, Description: "cannot fetch the file"}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxDownload+1))
	if err != nil {
		return nil, &Error{Method: "file", Description: why(err)}
	}
	if len(b) > MaxDownload {
		return nil, &Error{Method: "file", Code: http.StatusBadRequest, Description: "file is too big"}
	}
	return b, nil
}
