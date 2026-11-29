package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// Clearing the CDN's copy of a public file that was taken away
// (docs/OBJECT_STORAGE_DESIGN.md Q15). Without it the CDN may go on showing
// a deleted picture until its own copy runs out. Only Cloudflare is spoken
// to; nothing is set up, nothing happens.

// cloudflareAPI is where Cloudflare's API is; tests point it elsewhere.
var cloudflareAPI = "https://api.cloudflare.com/client/v4"

// SetCloudflareAPI points the purge at another address, for tests.
func SetCloudflareAPI(base string) (restore func()) {
	old := cloudflareAPI
	cloudflareAPI = base
	return func() { cloudflareAPI = old }
}

// purgeCDN asks the CDN to forget the files at urls. It is a courtesy: a
// failure is written to the log and the file is gone from the bucket all the same.
func (a *App) purgeCDN(ctx context.Context, urls ...string) {
	a.mu.RLock()
	zone, token := "", ""
	if a.effective != nil {
		zone, token = a.effective.CFZoneID, a.effective.CFPurgeToken
	}
	a.mu.RUnlock()
	if zone == "" || token == "" || len(urls) == 0 {
		return
	}
	if err := purgeCloudflare(ctx, zone, token, urls); err != nil {
		log.Printf("storage: clearing the CDN copy of %d files: %v", len(urls), err)
	}
}

func purgeCloudflare(ctx context.Context, zone, token string, urls []string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Cloudflare takes at most 30 addresses at a time
	for len(urls) > 0 {
		n := min(len(urls), 30)
		body, _ := json.Marshal(map[string]any{"files": urls[:n]})
		urls = urls[n:]
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cloudflareAPI+"/zones/"+zone+"/purge_cache", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		res.Body.Close()
		if res.StatusCode/100 != 2 {
			return fmt.Errorf("HTTP %d: %s", res.StatusCode, msg)
		}
	}
	return nil
}
