package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/safeurl"
)

// Pictures given as a link to another site (a good's 主图链接 typed in or
// in an Excel sheet, a brand's logo, a template's cover): a copy is kept
// here, like a picture uploaded here, and the link is replaced by the
// copy's address. Pages then never load a picture from someone else's
// site, which can take it down, change it, or see who looks at it.

const (
	// imageLinksAtOnce: the links of a sheet are fetched a few at a time
	imageLinksAtOnce = 6
	// imageLinkRedirects: at most this many redirects
	imageLinkRedirects = 3
)

var (
	// imageLinkWait: the other site is given this long for one link
	imageLinkWait = 20 * time.Second
	// imageDrawWait: and the media worker this long to make the copy of
	// it, its turn waited for included (it draws two at a time, the links
	// come six at a time). A time of its own: taken from what the other
	// site left of the link's, a file that took 19 seconds to come left a
	// second to draw it, and running out of it was this server's fault,
	// which failed the whole save or the whole sheet with a 500 (review
	// 21f1e0c B28…B30-2).
	imageDrawWait = 60 * time.Second
)

// ErrImageLink: a link that does not give a picture. Details name it.
func errImageLink(link string) *Error {
	e := Err(http.StatusUnprocessableEntity, "IMAGE_LINK", "a picture link could not be read: "+link)
	e.Details = map[string]any{"url": link}
	return e
}

// ownImageRe is the address of a picture kept here.
var ownImageRe = regexp.MustCompile(`^` + regexp.QuoteMeta(imagePath) + `[0-9a-f]{16,64}$`)

// otherSite reports whether a picture's address is on another site. A path
// on this site ("/demo/logo.jpg", /api/v1/images/…) is not.
func otherSite(link string) bool {
	l := strings.ToLower(link)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")
}

// ownCDNLink turns the CDN's address of a picture kept here back into the
// address forms save (cdn.go writes the one for the other).
func (a *App) ownCDNLink(link string) (string, bool) {
	base := a.CDNImages()
	if base == "" || !strings.HasPrefix(link, base) {
		return "", false
	}
	tok, ok := strings.CutSuffix(strings.TrimPrefix(link, base), ".jpg")
	if !ok || !ownImageRe.MatchString(imagePath+tok) {
		return "", false
	}
	return imagePath + tok, true
}

// imageLinkClient fetches pictures from other sites: only addresses on the
// internet (not this machine, its network or a cloud's metadata), no proxy,
// a few redirects within the web.
func (a *App) imageLinkClient() *http.Client {
	dial := &net.Dialer{Timeout: 10 * time.Second}
	if !a.ImageLinkLocal {
		dial.Control = safeurl.DialGuard
	}
	return &http.Client{
		Timeout: imageLinkWait,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= imageLinkRedirects {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" && (req.URL.Scheme != "http" || !a.ImageLinkLocal) {
				return errors.New("redirected away from https")
			}
			return nil
		},
		Transport: &http.Transport{Proxy: nil, DialContext: dial.DialContext, TLSHandshakeTimeout: 10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second, MaxIdleConns: 10, IdleConnTimeout: time.Minute},
	}
}

// fetchImageLink reads the picture at link and makes it a JPEG in the
// media worker. errImageLink when it is not one, or one that takes longer
// to draw than a picture is given; any other error is this server's (the
// media worker away, the caller gone).
func (a *App) fetchImageLink(ctx context.Context, client *http.Client, link string) ([]byte, error) {
	if err := safeurl.HTTPS(link); err != nil && !a.ImageLinkLocal {
		return nil, errImageLink(link)
	}
	body, err := func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, imageLinkWait)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return nil, errImageLink(link)
		}
		req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/gif,image/*;q=0.8")
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; HippoOrder-ImageCopy/1.0)")
		res, err := client.Do(req) // #nosec G704 -- an https link on the internet only (DialGuard)
		if err != nil {
			return nil, errImageLink(link)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || res.ContentLength > media.PictureInMax {
			return nil, errImageLink(link)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, media.PictureInMax+1))
		if err != nil || len(body) == 0 || len(body) > media.PictureInMax {
			return nil, errImageLink(link)
		}
		return body, nil
	}()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err() // the caller is gone, not the link
		}
		return nil, err
	}
	draw, cancel := context.WithTimeout(ctx, imageDrawWait)
	defer cancel()
	pic, err := a.media.Picture(draw, body)
	if err != nil {
		// not a picture, or one not drawn in the time a picture has, with
		// the caller still there: this link's, the others go on
		if media.AsError(err) != nil || draw.Err() != nil && ctx.Err() == nil {
			return nil, errImageLink(link)
		}
		return nil, wrap("picture from a link", err)
	}
	return pic.Data, nil
}

// ownImageLinks keeps here a copy of every picture of links that is on
// another site, for the store branchID, and answers each link's address
// here (links already here as they are). A link that gives no picture is
// in failed (IMAGE_LINK), and so is one whose copy the store has no room
// for (NEW_STORE_LIMIT); err is a failure of this server.
func (a *App) ownImageLinks(ctx context.Context, branchID int64, links []string) (own map[string]string, failed map[string]error, err error) {
	own, failed = map[string]string{}, map[string]error{}
	var todo []string
	for _, l := range links {
		if _, seen := own[l]; seen || l == "" {
			continue
		}
		if u, ok := a.ownCDNLink(l); ok {
			own[l] = u
			continue
		}
		if !otherSite(l) {
			own[l] = l
			continue
		}
		own[l] = ""
		todo = append(todo, l)
	}
	if len(todo) == 0 {
		return own, failed, nil
	}
	// one client for them all, so that pictures of one site come over one
	// connection, and none left open after (a client a link left some
	// hundred idle connections for a minute; review 21f1e0c B28…B30-10)
	client := a.imageLinkClient()
	defer client.CloseIdleConnections()
	// a failure of this server stops the rest: the links not begun are not
	// fetched and those on their way are let go (all some hundred of a
	// sheet were fetched before the failure was told, and again on every
	// try; B28…B30-9)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, imageLinksAtOnce)
	var hard error
	failedHard := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return hard != nil
	}
	for _, l := range todo {
		slots <- struct{}{}
		if failedHard() {
			<-slots
			break
		}
		wg.Add(1)
		go func(l string) {
			defer wg.Done()
			defer func() { <-slots }()
			pic, err := a.fetchImageLink(ctx, client, l)
			var at string
			if err == nil {
				at, err = a.AddImage(ctx, UploadActor{Type: "system"}, branchID, pic)
			}
			mu.Lock()
			defer mu.Unlock()
			var e *Error
			switch {
			case err == nil:
				own[l] = at
			case errors.As(err, &e) && (e.Code == "IMAGE_LINK" || e.Code == "NEW_STORE_LIMIT"):
				// the link's, or the store's room for pictures; anything
				// else (the store gone) is not said of the link (B28…B30-7)
				failed[l] = err
			case hard == nil:
				hard = err
				stop()
			}
		}(l)
	}
	wg.Wait()
	if hard != nil {
		return nil, nil, hard
	}
	for l := range failed {
		delete(own, l)
	}
	return own, failed, nil
}

// keepImageLinks puts the address of a copy here in place of each picture
// on another site that the fields hold: one address each, or a list. The
// first link that gives no picture is the error.
func (a *App) keepImageLinks(ctx context.Context, branchID int64, one []*string, lists ...[]string) error {
	var links []string
	for _, p := range one {
		links = append(links, *p)
	}
	for _, l := range lists {
		links = append(links, l...)
	}
	if !anyOtherSite(a, links) {
		return nil
	}
	own, failed, err := a.ownImageLinks(ctx, branchID, links)
	if err != nil {
		return err
	}
	for _, l := range links {
		if e, bad := failed[l]; bad {
			return e
		}
	}
	for _, p := range one {
		if *p != "" {
			*p = own[*p]
		}
	}
	for _, l := range lists {
		for i := range l {
			l[i] = own[l[i]]
		}
	}
	return nil
}

func anyOtherSite(a *App, links []string) bool {
	for _, l := range links {
		if otherSite(l) {
			return true
		}
	}
	return false
}

// hqImageLinks is keepImageLinks for a head office: its pictures are kept
// with the store HQMediaStore names, as those it uploads.
func (a *App) hqImageLinks(ctx context.Context, merchantID int64, one []*string, lists ...[]string) error {
	links := []string{}
	for _, p := range one {
		links = append(links, *p)
	}
	for _, l := range lists {
		links = append(links, l...)
	}
	if !anyOtherSite(a, links) {
		return nil
	}
	bid, err := a.HQMediaStore(ctx, merchantID)
	if err == ErrNotFound {
		return fmt.Errorf("merchant %d has no store to keep pictures in", merchantID)
	}
	if err != nil {
		return err
	}
	return a.keepImageLinks(ctx, bid, one, lists...)
}

// importImageLinks keeps a copy here of the pictures on other sites that the
// rows of a sheet link to (主图链接, 更多图片链接), and puts the copies'
// addresses in their place: those of a head office's sheet (hq) with its
// pictures. A row with a link that gives no picture is not taken
// (image_unreachable), as one with a link that is not one.
func (a *App) importImageLinks(ctx context.Context, branchID int64, hq *int64, rows []ImportRow) error {
	var links []string
	for _, r := range rows {
		if len(r.Errors) == 0 {
			links = append(links, r.ImageURL)
			links = append(links, r.Photos...)
		}
	}
	if !anyOtherSite(a, links) {
		return nil
	}
	if hq != nil {
		bid, err := a.HQMediaStore(ctx, *hq)
		if err != nil {
			return err
		}
		branchID = bid
	}
	own, failed, err := a.ownImageLinks(ctx, branchID, links)
	if err != nil {
		return err
	}
	// why a row's picture was not kept: the link gives none, or the store
	// has no room for more (a new store's allowance). The second was told
	// as the first, of links that open (review 21f1e0c B28…B30-7).
	why := func(l string) string {
		var e *Error
		switch err := failed[l]; {
		case err == nil:
			return ""
		case errors.As(err, &e) && e.Code == "NEW_STORE_LIMIT":
			return "image_no_room"
		}
		return "image_unreachable"
	}
	for i := range rows {
		r := &rows[i]
		if len(r.Errors) > 0 {
			continue
		}
		bad := ""
		if r.ImageURL != "" {
			bad = why(r.ImageURL)
			r.ImageURL = own[r.ImageURL]
		}
		for j, p := range r.Photos {
			if w := why(p); w != "" && bad != "image_unreachable" {
				bad = w
			}
			r.Photos[j] = own[p]
		}
		if bad != "" {
			r.Errors = append(r.Errors, bad)
		}
	}
	return nil
}
