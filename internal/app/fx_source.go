package app

import (
	"os"
	"strings"
	"sync"

	"github.com/brianabc121/waimai/internal/fx"
)

// 汇率页 (docs/EXCHANGE_RATE_DESIGN.md): where the prices come from (§11.1,
// Q5). The latest prices come from FX_SOURCE: the public Frankfurter by
// default, one's own Frankfurter (url), Open Exchange Rates (oxr) or the
// tests' stub. The history, the central banks' own prices and the list of
// currencies always come from a Frankfurter (one's own when FX_SOURCE is
// url) or the stub.
//
// Every name in the fx_*.go files starts with fx, Fx or FX: internal/fx/guard_test.go
// checks that no other file of this package uses them, nor imports
// internal/fx (HL45).

var (
	fxClientsMu sync.Mutex
	fxClients   = map[string]*fx.Frankfurter{}
	// fxOXRBase is a test's server in place of Open Exchange Rates, "" its own
	fxOXRBase string
)

// fxFrankfurter keeps one client per address, with its list of currencies.
func fxFrankfurter(base string) *fx.Frankfurter {
	fxClientsMu.Lock()
	defer fxClientsMu.Unlock()
	if c, ok := fxClients[base]; ok {
		return c
	}
	c := fx.NewFrankfurter(base)
	fxClients[base] = c
	return c
}

// fxSetting is a setting of the source: saved in the back office, else the
// environment (the tests set it there).
func (a *App) fxSetting(key string) string {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	v := ""
	if cfg != nil {
		switch key {
		case "FX_SOURCE":
			v = cfg.FXSource
		case "FX_SOURCE_URL":
			v = cfg.FXSourceURL
		case "FX_OXR_APP_ID":
			v = cfg.FXOXRAppID
		case "FX_ALERT_WEBHOOK":
			v = cfg.FXAlertWebhook
		}
	}
	if strings.TrimSpace(v) == "" {
		v = os.Getenv(key)
	}
	return strings.TrimSpace(v)
}

// fxSources are the source of the latest prices and the one of the rest.
func (a *App) fxSources() (fx.Live, fx.Archive) {
	switch strings.ToLower(a.fxSetting("FX_SOURCE")) {
	case "stub":
		return fx.Stub{}, fx.Stub{}
	case "url":
		if u := a.fxSetting("FX_SOURCE_URL"); u != "" {
			c := fxFrankfurter(u)
			return c, c
		}
	case "oxr":
		o := fx.NewOXR(a.fxSetting("FX_OXR_APP_ID"))
		if fxOXRBase != "" {
			o.Base = fxOXRBase
		}
		return o, fxFrankfurter("")
	}
	c := fxFrankfurter("")
	return c, c
}

// fxSourceKind names the source of the latest prices.
func (a *App) fxSourceKind() string {
	live, _ := a.fxSources()
	return live.Kind()
}
