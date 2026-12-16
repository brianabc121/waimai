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
	// imageLinkWait: one link is given this long, all of it
	imageLinkWait = 20 * time.Second
	// imageLinksAtOnce: the links of a sheet are fetched a few at a time
	imageLinksAtOnce = 6
	// imageLinkRedirects: at most this many redirects
	imageLinkRedirects = 3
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
// media worker. errImageLink when it is not one; any other error is this
// server's (the media worker away).
func (a *App) fetchImageLink(ctx context.Context, link string) ([]byte, error) {
	if err := safeurl.HTTPS(link); err != nil && !a.ImageLinkLocal {
		return nil, errImageLink(link)
	}
	ctx, cancel := context.WithTimeout(ctx, imageLinkWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errImageLink(link)
	}
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/gif,image/*;q=0.8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; HippoOrder-ImageCopy/1.0)")
	res, err := a.imageLinkClient().Do(req) // #nosec G704 -- an https link on the internet only (DialGuard)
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
	pic, err := a.media.Picture(ctx, body)
	if err != nil {
		if media.AsError(err) != nil {
			return nil, errImageLink(link)
		}
		return nil, wrap("picture from a link", err)
	}
	return pic.Data, nil
}

// ownImageLinks keeps here a copy of every picture of links that is on
// another site, for the store branchID, and answers each link's address
// here (links already here as they are). A link that gives no picture is
// in failed; err is a failure of this server.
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
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, imageLinksAtOnce)
	var hard error
	for _, l := range todo {
		wg.Add(1)
		slots <- struct{}{}
		go func(l string) {
			defer wg.Done()
			defer func() { <-slots }()
			pic, err := a.fetchImageLink(ctx, l)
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
			case errors.As(err, &e):
				failed[l] = err
			case hard == nil:
				hard = err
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
	for i := range rows {
		r := &rows[i]
		if len(r.Errors) > 0 {
			continue
		}
		bad := false
		if r.ImageURL != "" {
			_, bad = failed[r.ImageURL]
			r.ImageURL = own[r.ImageURL]
		}
		for j, p := range r.Photos {
			if _, no := failed[p]; no {
				bad = true
			}
			r.Photos[j] = own[p]
		}
		if bad {
			r.Errors = append(r.Errors, "image_unreachable")
		}
	}
	return nil
}
