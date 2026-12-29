package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/safeurl"
	"github.com/brianabc121/waimai/internal/sms"
	"github.com/brianabc121/waimai/internal/storage"
)

// Keys of outside services, set by the platform administrator in the back
// office. Each one has the name of the environment variable it replaces; a
// value saved here wins, and the environment stays the fallback. The database
// address and APP_SECRET are not here: the server needs them before it can
// read anything.

type settingDef struct {
	Key    string
	Group  string // maps, web_push, app_push, sms
	Secret bool   // shown masked, never sent back to the browser
	field  func(*config.Config) *string
}

var settingDefs = []settingDef{
	{"GOOGLE_MAPS_API_KEY", "maps", true, func(c *config.Config) *string { return &c.GoogleMapsKey }},
	{"GOOGLE_ROUTES_API_KEY", "maps", true, func(c *config.Config) *string { return &c.GoogleRoutesKey }},
	{"VAPID_PUBLIC_KEY", "web_push", false, func(c *config.Config) *string { return &c.VAPIDPublicKey }},
	{"VAPID_PRIVATE_KEY", "web_push", true, func(c *config.Config) *string { return &c.VAPIDPrivateKey }},
	{"VAPID_SUBJECT", "web_push", false, func(c *config.Config) *string { return &c.VAPIDSubject }},
	{"FCM_SERVICE_ACCOUNT", "app_push", true, func(c *config.Config) *string { return &c.FCMServiceAccount }},
	{"GOOGLE_INDEXING_ACCOUNT", "seo", true, func(c *config.Config) *string { return &c.GoogleIndexingAccount }},
	{"SMS_PROVIDER", "sms", false, func(c *config.Config) *string { return &c.SMSProvider }},
	{"SMS_WEBHOOK_URL", "sms", false, func(c *config.Config) *string { return &c.SMSWebhookURL }},
	{"SMS_WEBHOOK_AUTH", "sms", true, func(c *config.Config) *string { return &c.SMSWebhookAuth }},
	{"TWILIO_ACCOUNT_SID", "sms", false, func(c *config.Config) *string { return &c.TwilioAccountSID }},
	{"TWILIO_AUTH_TOKEN", "sms", true, func(c *config.Config) *string { return &c.TwilioAuthToken }},
	{"TWILIO_FROM", "sms", false, func(c *config.Config) *string { return &c.TwilioFrom }},
	{"TWILIO_MESSAGING_SERVICE_SID", "sms", false, func(c *config.Config) *string { return &c.TwilioMessagingSID }},
	// The relays and their keys are on their own page, /admin/ai-relays
	// (ai_relays); the AI_RELAY_* and ANTHROPIC_API_KEY saved here before
	// were moved there (migrateRelaySettings) and are kept, unread, for a
	// way back. These are the pool's rules.
	{"AI_ROUTE_STRATEGY", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteStrategy }},
	{"AI_ROUTE_STICKY", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteSticky }},
	{"AI_ROUTE_MAX_SWITCH", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteMaxSwitch }},
	{"AI_ROUTE_RATE_COOL", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteRateCool }},
	{"AI_ROUTE_ERROR_COOL", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteErrorCool }},
	{"AI_ROUTE_RESERVE_REALTIME", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteReserve }},
	{"AI_ROUTE_BUSY_AT", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteBusyAt }},
	{"AI_ROUTE_MERCHANT_SHARE", "ai_route", false, func(c *config.Config) *string { return &c.AIRouteMerchantShare }},
	{"AI_RELAY_CHECK_MINUTES", "ai_route", false, func(c *config.Config) *string { return &c.AIRelayCheckMinutes }},
	{"AI_MODEL_MISMATCH_ALERT", "ai_route", false, func(c *config.Config) *string { return &c.AIModelMismatch }},
	{"AI_ALERT_WEBHOOK", "ai_route", true, func(c *config.Config) *string { return &c.AIAlertWebhook }},
	{"TRANSLATE_PROVIDER", "translate", false, func(c *config.Config) *string { return &c.TranslateProvider }},
	{"GOOGLE_TRANSLATE_API_KEY", "translate", true, func(c *config.Config) *string { return &c.GoogleTranslateKey }},
	{"MENU_VISION_MODEL", "vision", false, func(c *config.Config) *string { return &c.MenuVisionModel }},
	{"MENU_VISION_DAILY_LIMIT", "vision", false, func(c *config.Config) *string { return &c.MenuVisionDailyLimit }},
	{"GOOGLE_VISION_API_KEY", "vision", true, func(c *config.Config) *string { return &c.GoogleVisionKey }},
	{"TRACK17_KEY", "parcel_track", true, func(c *config.Config) *string { return &c.Track17Key }},
	// the rates page's source and alerts (docs/EXCHANGE_RATE_DESIGN.md §11, §12)
	{"FX_SOURCE", "fx", false, func(c *config.Config) *string { return &c.FXSource }},
	{"FX_SOURCE_URL", "fx", false, func(c *config.Config) *string { return &c.FXSourceURL }},
	{"FX_OXR_APP_ID", "fx", true, func(c *config.Config) *string { return &c.FXOXRAppID }},
	{"FX_ALERT_WEBHOOK", "fx", true, func(c *config.Config) *string { return &c.FXAlertWebhook }},
	// the platform's emails: the results of news complaints (review 5b80f72 B26-7)
	{"MAIL_SMTP_URL", "mail", true, func(c *config.Config) *string { return &c.MailSMTPURL }},
	{"MAIL_FROM", "mail", false, func(c *config.Config) *string { return &c.MailFrom }},
	{"STORAGE_DRIVER", "storage", false, func(c *config.Config) *string { return &c.StorageDriver }},
	{"S3_PROVIDER", "storage", false, func(c *config.Config) *string { return &c.S3Provider }},
	{"S3_ENDPOINT", "storage", false, func(c *config.Config) *string { return &c.S3Endpoint }},
	{"S3_REGION", "storage", false, func(c *config.Config) *string { return &c.S3Region }},
	{"S3_ACCESS_KEY_ID", "storage", false, func(c *config.Config) *string { return &c.S3AccessKeyID }},
	{"S3_SECRET_ACCESS_KEY", "storage", true, func(c *config.Config) *string { return &c.S3SecretAccessKey }},
	{"S3_BUCKET_PUBLIC", "storage", false, func(c *config.Config) *string { return &c.S3BucketPublic }},
	{"S3_BUCKET_PRIVATE", "storage", false, func(c *config.Config) *string { return &c.S3BucketPrivate }},
	{"CDN_BASE_URL", "storage", false, func(c *config.Config) *string { return &c.CDNBaseURL }},
	{"UPLOAD_DIRECT", "storage", false, func(c *config.Config) *string { return &c.UploadDirect }},
	{"CF_ZONE_ID", "storage", false, func(c *config.Config) *string { return &c.CFZoneID }},
	{"CF_PURGE_TOKEN", "storage", true, func(c *config.Config) *string { return &c.CFPurgeToken }},
	{"STORE_SITE_DOMAIN", "site", false, func(c *config.Config) *string { return &c.StoreSiteDomain }},
	{"RIDER_CHAT_HOURS", "rider_chat", false, func(c *config.Config) *string { return &c.RiderChatHours }},
	{"LIVEKIT_URL", "rider_call", false, func(c *config.Config) *string { return &c.LiveKitURL }},
	{"LIVEKIT_API_KEY", "rider_call", false, func(c *config.Config) *string { return &c.LiveKitAPIKey }},
	{"LIVEKIT_API_SECRET", "rider_call", true, func(c *config.Config) *string { return &c.LiveKitAPISecret }},
	// the message assistant: set on its own page, /admin/assistant
	{"ASSISTANT_ON", "assistant", false, func(c *config.Config) *string { return &c.AssistantOn }},
	{"SUPPORT_ASSISTANT_ON", "assistant", false, func(c *config.Config) *string { return &c.SupportAssistantOn }},
	{"ASSISTANT_MODEL", "assistant", false, func(c *config.Config) *string { return &c.AssistantModel }},
	{"ASSISTANT_DAILY_CASES", "assistant", false, func(c *config.Config) *string { return &c.AssistantDailyCases }},
	{"ASSISTANT_DAILY_TOKENS", "assistant", false, func(c *config.Config) *string { return &c.AssistantDailyTokens }},
	{"ASSISTANT_MONTHLY_TOKENS", "assistant", false, func(c *config.Config) *string { return &c.AssistantMonthlyTokens }},
	{"ASSISTANT_MAX_TURNS", "assistant", false, func(c *config.Config) *string { return &c.AssistantMaxTurns }},
	{"ASSISTANT_LEARN_ON", "assistant", false, func(c *config.Config) *string { return &c.AssistantLearnOn }},
	{"ASSISTANT_MEMORY_ON", "assistant", false, func(c *config.Config) *string { return &c.AssistantMemoryOn }},
	{"SUPPORT_MEMORY_MAX_PEOPLE", "assistant", false, func(c *config.Config) *string { return &c.SupportMemoryMaxPeople }},
	{"ASSISTANT_PROMOTE_DEFAULT", "assistant", false, func(c *config.Config) *string { return &c.AssistantPromoteDefault }},
	{"ASSISTANT_EVAL_WEEKLY", "assistant", false, func(c *config.Config) *string { return &c.AssistantEvalWeekly }},
	{"ASSISTANT_DEBUG_DAILY_USD", "assistant", false, func(c *config.Config) *string { return &c.AssistantDebugDailyUSD }},
	{"ASSISTANT_DEBUG_RUN_USD", "assistant", false, func(c *config.Config) *string { return &c.AssistantDebugRunUSD }},
	// the helper: on its own page in the platform's back office (docs/HELPER_DESIGN.md §16.4)
	{"HELPER_CUSTOMER_ON", "helper", false, func(c *config.Config) *string { return &c.HelperCustomerOn }},
	{"HELPER_MERCHANT_ON", "helper", false, func(c *config.Config) *string { return &c.HelperMerchantOn }},
	{"HELPER_WORK_ON", "helper", false, func(c *config.Config) *string { return &c.HelperWorkOn }},
	{"HELPER_ADMIN_ON", "helper", false, func(c *config.Config) *string { return &c.HelperAdminOn }},
	{"HELPER_LOOK", "helper", false, func(c *config.Config) *string { return &c.HelperLook }},
	{"HELPER_TIPS_ON", "helper", false, func(c *config.Config) *string { return &c.HelperTipsOn }},
	{"HELPER_TIP_LIMITS", "helper", false, func(c *config.Config) *string { return &c.HelperTipLimits }},
	{"HELPER_MODEL_ON", "helper", false, func(c *config.Config) *string { return &c.HelperModelOn }},
	{"HELPER_LIMITS", "helper", false, func(c *config.Config) *string { return &c.HelperLimits }},
	{"HELPER_DAY_BUDGET", "helper", false, func(c *config.Config) *string { return &c.HelperDayBudget }},
	{"HELPER_MODEL", "helper", false, func(c *config.Config) *string { return &c.HelperModel }},
	{"HELPER_ASK_TEACH", "helper", false, func(c *config.Config) *string { return &c.HelperAskTeach }},
	// the helper learns by itself (docs/HELPER_GROW_DESIGN.md §17.4)
	{"HELPER_LEARN_ON", "helper", false, func(c *config.Config) *string { return &c.HelperLearnOn }},
	{"HELPER_LEARN_KINDS", "helper", false, func(c *config.Config) *string { return &c.HelperLearnKinds }},
	{"HELPER_LEARN_LIMITS", "helper", false, func(c *config.Config) *string { return &c.HelperLearnLimits }},
	{"HELPER_LEARN_AT", "helper", false, func(c *config.Config) *string { return &c.HelperLearnAt }},
	{"HELPER_LEARN_REVIEW", "helper", false, func(c *config.Config) *string { return &c.HelperLearnReview }},
	// typed on the message assistant's "models" tab
	{"AI_MODEL_PRICES", "ai_prices", false, func(c *config.Config) *string { return &c.AIModelPrices }},
	// the human check of the self-service sign-up
	{"TURNSTILE_SITE_KEY", "turnstile", false, func(c *config.Config) *string { return &c.TurnstileSiteKey }},
	{"TURNSTILE_SECRET_KEY", "turnstile", true, func(c *config.Config) *string { return &c.TurnstileSecretKey }},
}

func settingDefByKey(key string) *settingDef {
	for i := range settingDefs {
		if settingDefs[i].Key == key {
			return &settingDefs[i]
		}
	}
	return nil
}

const maxSettingLen = 16 << 10

// ---- encryption ----

// legacyCipher opens what was saved before DATA_KEY (sealed with a key
// made from APP_SECRET): read once at start and sealed again
// (resealSettings), so that keys already typed in need not be typed again.
func (a *App) legacyCipher() (cipher.AEAD, error) {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("platform-settings-v1"))
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// sealSetting seals a value with the settings' data key (vault.go). The
// name is bound in, so a stored value cannot be moved under another name.
func (a *App) sealSetting(ctx context.Context, key, value string) ([]byte, error) {
	return a.sealString(ctx, "settings", "setting:"+key, value)
}

func (a *App) openSetting(ctx context.Context, key string, sealed []byte) (string, error) {
	v, err := a.openString(ctx, "setting:"+key, sealed)
	if err == nil {
		return v, nil
	}
	if old, lerr := a.openLegacySetting(key, sealed); lerr == nil {
		return old, nil
	}
	return "", err
}

func (a *App) openLegacySetting(key string, sealed []byte) (string, error) {
	gcm, err := a.legacyCipher()
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("stored setting is too short")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte(key))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// resealSettings seals again with DATA_KEY the keys saved in the back office
// before it (platform settings and the relays' keys), once.
func (a *App) resealSettings(ctx context.Context) (int, error) {
	n := 0
	for _, t := range []struct{ list, name, put string }{
		{`SELECT key, value FROM platform_settings`, "", `UPDATE platform_settings SET value=$2 WHERE key=$1 AND value=$3`},
		{`SELECT id::text, secret FROM ai_relay_keys WHERE secret IS NOT NULL`, "ai_relay_key:", `UPDATE ai_relay_keys SET secret=$2 WHERE id=$1::bigint AND secret=$3`},
	} {
		rows, err := a.DB.Query(ctx, t.list)
		if err != nil {
			return n, err
		}
		type row struct {
			key    string
			sealed []byte
		}
		all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.key, &x.sealed)
		})
		if err != nil {
			return n, err
		}
		for _, x := range all {
			if _, err := a.openString(ctx, "setting:"+t.name+x.key, x.sealed); err == nil {
				continue
			}
			v, err := a.openLegacySetting(t.name+x.key, x.sealed)
			if err != nil {
				continue // another APP_SECRET's: the page says it is unreadable
			}
			sealed, err := a.sealSetting(ctx, t.name+x.key, v)
			if err != nil {
				return n, err
			}
			if _, err := a.DB.Exec(ctx, t.put, x.key, sealed, x.sealed); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// ---- what the keys turn on ----

// integrations is everything built from the keys.
type integrations struct {
	cfg     config.Config
	sms     SMSSender
	push    map[string]PushSender
	router  Router
	mapsOff bool
	tr      Translator
	gw      *modelGateway
	reader  MenuReader
	ocr     PriceChecker
	track   trackClient
	objects storage.Store
	// objectsOn: new files go to the object store
	objectsOn bool
	indexing  *googleAccount
}

// buildIntegrations builds the services. pool holds the relays' lines; with
// none (nil) the model service is the environment's one line, if any.
func buildIntegrations(cfg config.Config, pool *poolRows, rt *relayRuntime) (*integrations, error) {
	in := &integrations{cfg: cfg, sms: LogSMS{}, push: map[string]PushSender{}, mapsOff: cfg.GoogleMapsKey == ""}
	switch cfg.GoogleRoutesKey {
	case "":
	case "stub":
		in.router = StubRouter{}
	default:
		in.router = GoogleRoutes{Key: cfg.GoogleRoutesKey}
	}
	sender, err := sms.FromConfig(cfg)
	if err != nil {
		return nil, err
	}
	if sender != nil {
		in.sms = sender
	}
	if pool != nil && pool.pooled {
		in.gw, err = newPool(pool.specs, true, routeRulesOf(cfg), rt)
	} else {
		var specs []lineSpec
		s, ok, envErr := envLineSpec(cfg)
		if envErr != nil {
			return nil, envErr
		}
		if ok {
			specs = []lineSpec{s}
		}
		in.gw, err = newPool(specs, false, routeRulesOf(cfg), rt)
	}
	if err != nil {
		return nil, err
	}
	in.tr = newTranslator(cfg, in.gw)
	// The store is reachable whenever it is filled in, so that files already
	// in it keep showing after new ones were sent back to the database; the
	// driver only says where new files go.
	if sc := storageConfig(cfg); sc.Check() == "" {
		store, err := storage.NewS3(sc)
		if err != nil {
			return nil, fmt.Errorf("object storage: %w", err)
		}
		in.objects = store
	} else if strings.EqualFold(cfg.StorageDriver, "s3") {
		return nil, fmt.Errorf("object storage: %s", sc.Check())
	}
	in.objectsOn = in.objects != nil && strings.EqualFold(cfg.StorageDriver, "s3")
	in.reader = newMenuReader(cfg, in.gw)
	in.ocr = newPriceChecker(cfg)
	in.track = newTracker(cfg)
	if cfg.VAPIDPublicKey != "" && cfg.VAPIDPrivateKey != "" {
		subject := cfg.VAPIDSubject
		if subject == "" {
			subject = cfg.PublicBaseURL
		}
		in.push["web"] = WebPush{PublicKey: cfg.VAPIDPublicKey, PrivateKey: cfg.VAPIDPrivateKey, Subject: subject}
	}
	if cfg.FCMServiceAccount != "" {
		fcm, err := NewFCM(cfg.FCMServiceAccount)
		if err != nil {
			return nil, err
		}
		in.push["android"], in.push["ios"] = fcm, fcm
	}
	if cfg.GoogleIndexingAccount != "" {
		g, err := newGoogleAccount(cfg.GoogleIndexingAccount, indexingScope)
		if err != nil {
			return nil, err
		}
		in.indexing = g
	}
	return in, nil
}

func (a *App) install(in *integrations, signature string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.SMS, a.Push, a.Router, a.MapsOff, a.Translator = in.sms, in.push, in.router, in.mapsOff, in.tr
	a.MenuReader, a.PriceChecker = in.reader, in.ocr
	a.track = in.track
	a.indexing = in.indexing
	in.gw.rec, in.gw.event, in.gw.merchantOf = a.recordAICall, a.lineEvent, a.merchantOfBranch
	if a.aiLearned == nil {
		a.aiLearned = map[string]*aiLearned{}
	}
	shareLearned(a.aiLearned, in.gw)
	a.gateway = in.gw
	useModelPrices(in.cfg.AIModelPrices)
	if !a.objectsFixed {
		a.Objects, a.objectsOn = in.objects, in.objectsOn
	}
	a.effective, a.settingsSig = &in.cfg, signature
}

// The senders are swapped when an administrator saves a key, so they are read
// through these.

func (a *App) smsSender() SMSSender {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.SMS
}

func (a *App) pushSender(platform string) PushSender {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Push[platform]
}

func (a *App) router() Router {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Router
}

func (a *App) translator() Translator {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Translator
}

func (a *App) menuReader() MenuReader {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.MenuReader
}

func (a *App) priceChecker() PriceChecker {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.PriceChecker
}

// visionDailyLimit is how many pictures one store may have read in 24 hours.
func (a *App) visionDailyLimit() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.effective != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(a.effective.MenuVisionDailyLimit)); err == nil && n > 0 {
			return n
		}
	}
	return defaultVisionDailyLimit
}

func (a *App) mapsOff() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.MapsOff
}

// PublicConfig is what every page may know before anyone signs in: the
// browser map key, the public half of the web push pair and whether the
// phone apps can be pushed to. fallback serves an App that was not built
// from a configuration.
func (a *App) PublicConfig(fallback config.Config) (mapsKey, pushKey string, appPush bool) {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &fallback
	}
	return cfg.GoogleMapsKey, cfg.VAPIDPublicKey, cfg.FCMServiceAccount != ""
}

// ---- reading ----

type storedSetting struct {
	value      string
	unreadable bool // encrypted with another APP_SECRET
	updatedAt  time.Time
	updatedBy  string
}

// readSettings returns the saved values and a signature that changes
// whenever any of them does.
func (a *App) readSettings(ctx context.Context, q Querier) (map[string]storedSetting, string, error) {
	rows, err := q.Query(ctx, `SELECT s.key, s.value, s.updated_at, COALESCE(u.display_name, '')
		FROM platform_settings s LEFT JOIN users u ON u.id = s.updated_by ORDER BY s.key`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := map[string]storedSetting{}
	sig := sha256.New()
	for rows.Next() {
		var key string
		var sealed []byte
		var st storedSetting
		if err := rows.Scan(&key, &sealed, &st.updatedAt, &st.updatedBy); err != nil {
			return nil, "", err
		}
		sig.Write([]byte(key))
		sig.Write(sealed)
		if settingDefByKey(key) == nil {
			continue
		}
		// only one that never opens here is unreadable; a data key that
		// could not be read for now fails the reload, which is tried
		// again, instead of falling back to the environment until a
		// restart (review 5b80f72 B12b-8)
		if st.value, err = a.openSetting(ctx, key, sealed); sealUnreadable(err) {
			st.unreadable = true
		} else if err != nil {
			return nil, "", err
		}
		out[key] = st
	}
	return out, fmt.Sprintf("%x", sig.Sum(nil)), rows.Err()
}

// merged lays the saved values over the environment.
func (a *App) merged(saved map[string]storedSetting) config.Config {
	cfg := a.base
	for _, d := range settingDefs {
		if st, ok := saved[d.Key]; ok && !st.unreadable && st.value != "" {
			*d.field(&cfg) = st.value
		}
	}
	return cfg
}

// ReloadSettings rebuilds the senders from the environment and the saved
// keys. On an error the ones in use stay.
func (a *App) ReloadSettings(ctx context.Context) error {
	saved, sig, err := a.readSettings(ctx, a.DB)
	if err != nil {
		return err
	}
	pool, psig, err := a.readRelayPool(ctx, a.DB)
	if err != nil {
		return err
	}
	in, err := buildIntegrations(a.merged(saved), pool, a.relayRT)
	if err != nil {
		return err
	}
	a.install(in, sig+psig)
	return nil
}

// settingsPoll is how often a process looks for keys saved through another
// one (the worker, or a second API server).
const settingsPoll = 15 * time.Second

// WatchSettings picks up keys saved through another process, until ctx
// ends, and every few seconds what the other processes learned of the
// relay pool's lines (SyncRelayPool).
func (a *App) WatchSettings(ctx context.Context, logf func(string, ...any)) {
	t := time.NewTicker(relaySyncEvery)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := a.SyncRelayPool(ctx); err != nil && ctx.Err() == nil {
			logf("relay pool: %v", err)
		}
		if time.Since(last) < settingsPoll {
			continue
		}
		last = time.Now()
		// the platform's colour schemes, changed through another process
		// (the worker reads them here too: review 21f1e0c B39-2)
		if err := a.LoadThemePresets(ctx); err != nil && ctx.Err() == nil {
			logf("theme presets: %v", err)
		}
		changed, err := a.SettingsChanged(ctx)
		if err == nil && changed {
			if err = a.reloadKeys(ctx); err == nil {
				logf("settings: keys changed in the back office, now in use")
			}
		}
		if err != nil && ctx.Err() == nil {
			logf("settings: %v", err)
		}
	}
}

// freshSettings reads the keys again if they were saved since, so a job right
// after the platform set up a service uses it.
func (a *App) freshSettings(ctx context.Context) {
	if changed, err := a.SettingsChanged(ctx); err == nil && changed {
		_ = a.reloadKeys(ctx)
	}
}

// reloadKeys puts saved keys in use. When a translation service was just set
// up or changed, the mall's own texts are translated with it.
func (a *App) reloadKeys(ctx context.Context) error {
	before := translatorName(a.translator())
	if err := a.ReloadSettings(ctx); err != nil {
		return err
	}
	if now := translatorName(a.translator()); now != "" && now != before {
		return a.QueueTranslatePlatform(ctx)
	}
	return nil
}

func translatorName(t Translator) string {
	if t == nil {
		return ""
	}
	return t.Name()
}

// SettingsChanged reports whether keys were saved since this process last read them.
func (a *App) SettingsChanged(ctx context.Context) (bool, error) {
	_, sig, err := a.readSettings(ctx, a.DB)
	if err != nil {
		return false, err
	}
	psig, err := a.relayPoolSig(ctx, a.DB)
	if err != nil {
		return false, err
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return sig+psig != a.settingsSig, nil
}

// ---- the back office page ----

// Setting is one key as the back office shows it.
type Setting struct {
	Key    string `json:"key"`
	Group  string `json:"group"`
	Secret bool   `json:"secret"`
	// Source is where the value in use comes from: admin (saved here), env
	// (the server's environment) or none.
	Source string `json:"source"`
	// Value is the value in use; of a secret only a masked hint.
	Value string `json:"value"`
	// Unreadable: saved here but encrypted with another APP_SECRET.
	Unreadable bool       `json:"unreadable"`
	UpdatedAt  *time.Time `json:"updated_at"`
	UpdatedBy  string     `json:"updated_by"`
}

// SettingsView is the keys page.
type SettingsView struct {
	Items []Setting `json:"items"`
	// Active says what the keys in use turn on.
	Active struct {
		Maps    string `json:"maps"`   // on, stub, off
		Routes  string `json:"routes"` // on, stub, off
		WebPush bool   `json:"web_push"`
		AppPush bool   `json:"app_push"`
		SMS     string `json:"sms"` // log, webhook, twilio
		// Translate is the menu translation service in use, "off" without one.
		Translate string `json:"translate"`
		// Site is the domain of the stores' own pages, "" when not set.
		Site string `json:"site"`
		// Vision is the model that reads pictures of price lists, "off" without one.
		Vision string `json:"vision"`
		// VisionPDF: the service in use takes PDF files.
		VisionPDF bool `json:"vision_pdf"`
		// AI is the model service every model call goes through: the relay
		// pool, or the environment's one line while it has no relay.
		AI struct {
			Source   string `json:"source"`   // pool, relay, anthropic, or "" for none
			Protocol string `json:"protocol"` // anthropic, openai (the environment's line)
			URL      string `json:"url"`      // where questions are sent (the environment's line)
			Plain    bool   `json:"plain"`    // http, not https
			Relays   int    `json:"relays"`   // the pool's relays and keys
			Lines    int    `json:"lines"`
		} `json:"ai"`
		// RiderChatHours is how long after a delivery customer and rider still write.
		RiderChatHours int `json:"rider_chat_hours"`
		// RiderCalls: customers and riders can call each other (LiveKit is set up).
		RiderCalls bool `json:"rider_calls"`
		// Indexing: the Google Indexing API service account is set (jobs are told to Google).
		Indexing bool `json:"indexing"`
		// Track17: the parcel stores' last mile is tracked (on, stub, off).
		Track17 string `json:"track17"`
		// Mail: the platform's emails are sent (a mail server is set up).
		Mail bool `json:"mail"`
		// FX: where the rates page reads the prices (frankfurter, url, oxr,
		// stub; docs/EXCHANGE_RATE_DESIGN.md §11.1).
		FX string `json:"fx"`
	} `json:"active"`
	// WeakSecret: no DATA_KEY is set, so the keys are sealed with one made
	// from APP_SECRET (tests and demos; a real site does not start so).
	WeakSecret bool `json:"weak_secret"`
	// OTPSentToday counts the verification codes texted in the last 24 hours
	// (each costs a message). Only on the page load, not after a save.
	OTPSentToday *int `json:"otp_sent_today,omitempty"`
}

// accountKeys are the settings that hold a Google service account's JSON.
var accountKeys = map[string]bool{"FCM_SERVICE_ACCOUNT": true, "GOOGLE_INDEXING_ACCOUNT": true}

func maskSecret(key, v string) string {
	if accountKeys[key] {
		var sa struct {
			ProjectID   string `json:"project_id"`
			ClientEmail string `json:"client_email"`
		}
		if json.Unmarshal([]byte(v), &sa) == nil && sa.ProjectID != "" {
			return sa.ProjectID + " · " + sa.ClientEmail
		}
		return "••••••••"
	}
	if len(v) < 12 {
		return "••••••••"
	}
	return "••••••••" + v[len(v)-4:]
}

func keyState(v string) string {
	switch v {
	case "":
		return "off"
	case "stub":
		return "stub"
	}
	return "on"
}

func (a *App) settingsView(saved map[string]storedSetting) *SettingsView {
	cfg := a.merged(saved)
	env := a.base
	out := &SettingsView{WeakSecret: a.theVault().dev}
	for _, d := range settingDefs {
		s := Setting{Key: d.Key, Group: d.Group, Secret: d.Secret, Source: "none"}
		st, isSaved := saved[d.Key]
		value := *d.field(&cfg)
		switch {
		case isSaved && !st.unreadable && st.value != "":
			s.Source = "admin"
		case *d.field(&env) != "" && !(d.Key == "SMS_PROVIDER" && value == "log"):
			s.Source = "env"
		}
		if isSaved {
			at := st.updatedAt
			s.UpdatedAt, s.UpdatedBy, s.Unreadable = &at, st.updatedBy, st.unreadable
		}
		if s.Source != "none" || d.Key == "SMS_PROVIDER" {
			s.Value = value
			if d.Secret {
				s.Value = maskSecret(d.Key, value)
			}
		}
		out.Items = append(out.Items, s)
	}
	out.Active.Maps, out.Active.Routes = keyState(cfg.GoogleMapsKey), keyState(cfg.GoogleRoutesKey)
	out.Active.WebPush = cfg.VAPIDPublicKey != "" && cfg.VAPIDPrivateKey != ""
	out.Active.AppPush = cfg.FCMServiceAccount != ""
	out.Active.SMS = cfg.SMSProvider
	out.Active.Site = strings.ToLower(cfg.StoreSiteDomain)
	out.Active.RiderChatHours = riderChatHours(&cfg)
	out.Active.FX = strings.ToLower(strings.TrimSpace(cfg.FXSource))
	if out.Active.FX == "" {
		out.Active.FX = "frankfurter"
	}
	out.Active.Track17 = keyState(strings.TrimSpace(cfg.Track17Key))
	if out.Active.Track17 == "on" && strings.TrimSpace(cfg.Track17Key) == "off" {
		out.Active.Track17 = "off"
	}
	gw := a.aiGateway()
	if gw.on() {
		if gw.pooled {
			relays := map[int64]bool{}
			for _, l := range gw.lines {
				if l.on() {
					relays[l.relayID] = true
					out.Active.AI.Lines++
				}
			}
			out.Active.AI.Source, out.Active.AI.Relays = "pool", len(relays)
		} else {
			l := gw.lines[0]
			out.Active.AI.Source, out.Active.AI.Protocol, out.Active.AI.URL = l.source, l.protocol, l.endpointURL()
			out.Active.AI.Plain, out.Active.AI.Lines = strings.HasPrefix(l.baseURL, "http://"), 1
		}
	}
	out.Active.RiderCalls = liveKitOf(&cfg) != nil
	out.Active.Mail = mailServerOf(cfg) != nil
	out.Active.Indexing = cfg.GoogleIndexingAccount != ""
	out.Active.Translate = "off"
	if tr := newTranslator(cfg, gw); tr != nil {
		out.Active.Translate = tr.Name()
	}
	out.Active.Vision = "off"
	if r := newMenuReader(cfg, gw); r != nil {
		out.Active.Vision, out.Active.VisionPDF = r.Name(), readsPDF(r)
	}
	if out.Active.SMS == "" {
		out.Active.SMS = "log"
	}
	return out
}

// AdminSettings lists the keys for the back office.
func (a *App) AdminSettings(ctx context.Context) (*SettingsView, error) {
	saved, _, err := a.readSettings(ctx, a.DB)
	if err != nil {
		return nil, wrap("settings", err)
	}
	v := a.settingsView(saved)
	if n, err := a.OTPSentToday(ctx); err == nil {
		v.OTPSentToday = &n
	}
	return v, nil
}

func checkSetting(key, v string) error {
	if len(v) > maxSettingLen {
		return ErrValidation(key + " is too long")
	}
	switch key {
	case "FCM_SERVICE_ACCOUNT", "GOOGLE_INDEXING_ACCOUNT":
		// the environment may name a file; the back office takes the JSON only
		if !strings.HasPrefix(v, "{") {
			return ErrValidation(key + " must be the JSON content of the service account file")
		}
	case "SMS_PROVIDER":
		if v != "log" && v != "webhook" && v != "twilio" {
			return ErrValidation("SMS_PROVIDER must be log, webhook or twilio")
		}
	case "TRANSLATE_PROVIDER":
		if !validTranslateProvider(v) {
			return ErrValidation("TRANSLATE_PROVIDER must be a model's name (such as claude-haiku-5-5), google or off")
		}
	case "TRACK17_KEY":
		if !validTrack17Key(v) {
			return ErrValidation("TRACK17_KEY must be the 17TRACK API key (letters and digits)")
		}
	case "MAIL_SMTP_URL":
		if _, err := parseMailServer(v); err != nil {
			return ErrValidation("MAIL_SMTP_URL " + err.Error())
		}
	case "MAIL_FROM":
		if !validEmail(v) {
			return ErrValidation("MAIL_FROM must be an email address")
		}
	case "MENU_VISION_MODEL":
		if !validVisionModel(v) {
			return ErrValidation("MENU_VISION_MODEL must be a model's name (such as claude-opus-5-5) or off")
		}
	case "AI_ROUTE_STRATEGY":
		if !slices.Contains(routeStrategies, v) {
			return ErrValidation("AI_ROUTE_STRATEGY must be one of " + strings.Join(routeStrategies, ", "))
		}
	case "AI_ROUTE_STICKY":
		if v != "on" && v != "off" {
			return ErrValidation("AI_ROUTE_STICKY must be on or off")
		}
	case "AI_ROUTE_MAX_SWITCH", "AI_ROUTE_RATE_COOL", "AI_ROUTE_ERROR_COOL", "AI_ROUTE_RESERVE_REALTIME", "AI_ROUTE_BUSY_AT",
		"AI_ROUTE_MERCHANT_SHARE", "AI_RELAY_CHECK_MINUTES", "AI_MODEL_MISMATCH_ALERT":
		lo, hi := routeLimits(key)
		if n, err := strconv.Atoi(v); err != nil || n < lo || n > hi {
			return ErrValidation(fmt.Sprintf("%s must be a number from %d to %d", key, lo, hi))
		}
	case "FX_SOURCE":
		if v != "frankfurter" && v != "url" && v != "oxr" && v != "stub" {
			return ErrValidation("FX_SOURCE must be frankfurter, url, oxr or stub")
		}
	case "AI_ALERT_WEBHOOK", "SMS_WEBHOOK_URL", "FX_ALERT_WEBHOOK", "FX_SOURCE_URL":
		// phone numbers, codes and alerts: https on the internet (SEC-13)
		if err := safeurl.HTTPS(v); err != nil {
			return ErrValidation(key + " " + err.Error())
		}
	case "MENU_VISION_DAILY_LIMIT":
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 10000 {
			return ErrValidation("MENU_VISION_DAILY_LIMIT must be a number from 1 to 10000")
		}
	case "STORE_SITE_DOMAIN":
		if !validDomain(strings.ToLower(v)) {
			return ErrValidation("STORE_SITE_DOMAIN must be a domain such as abcfood.com")
		}
	case "LIVEKIT_URL":
		if err := safeurl.Check(v, "wss", "ws"); err != nil {
			return ErrValidation("LIVEKIT_URL " + err.Error())
		}
	case "RIDER_CHAT_HOURS":
		if h, err := strconv.Atoi(v); err != nil || h < 1 || h > 72 {
			return ErrValidation("RIDER_CHAT_HOURS must be a number of hours from 1 to 72")
		}
	case "ASSISTANT_ON", "SUPPORT_ASSISTANT_ON", "ASSISTANT_LEARN_ON", "ASSISTANT_MEMORY_ON", "ASSISTANT_PROMOTE_DEFAULT", "ASSISTANT_EVAL_WEEKLY":
		if v != "true" && v != "false" {
			return ErrValidation(key + " must be true or false")
		}
	case "HELPER_TIP_LIMITS":
		if _, err := parseTipLimits(v); err != nil {
			return err
		}
	case "HELPER_LIMITS":
		if _, err := parseHelperLimits(v); err != nil {
			return err
		}
	case "HELPER_DAY_BUDGET":
		if f, err := strconv.ParseFloat(v, 64); err != nil || f < 0 || f > 10000 {
			return ErrValidation("HELPER_DAY_BUDGET is dollars a day, from 0 to 10000")
		}
	case "HELPER_MODEL":
		if v != "stub" {
			return ErrValidation(`HELPER_MODEL is "stub" (the tests' stand-in) or empty (the model of the message assistant's "models" tab)`)
		}
	case "HELPER_LEARN_KINDS":
		if _, err := parseHelperLearnKinds(v); err != nil {
			return err
		}
	case "HELPER_LEARN_LIMITS":
		if _, err := parseHelperLearnLimits(v); err != nil {
			return err
		}
	case "HELPER_LEARN_AT":
		if _, err := parseHelperLearnAt(v); err != nil {
			return err
		}
	case "HELPER_CUSTOMER_ON", "HELPER_MERCHANT_ON", "HELPER_WORK_ON", "HELPER_ADMIN_ON", "HELPER_TIPS_ON", "HELPER_MODEL_ON", "HELPER_ASK_TEACH", "HELPER_LEARN_ON", "HELPER_LEARN_REVIEW":
		if v != "true" && v != "false" {
			return ErrValidation(key + " must be true or false")
		}
	case "HELPER_LOOK":
		if v != "pet" && v != "plain" {
			return ErrValidation("HELPER_LOOK must be pet or plain")
		}
	case "ASSISTANT_MODEL":
		if v != "stub" && !validModelName(v) {
			return ErrValidation("ASSISTANT_MODEL must be a model's name (such as claude-opus-5-5)")
		}
	case "ASSISTANT_DAILY_CASES", "ASSISTANT_DAILY_TOKENS", "ASSISTANT_MONTHLY_TOKENS", "ASSISTANT_MAX_TURNS":
		if err := checkAssistLimit(key, v); err != nil {
			return err
		}
	case "SUPPORT_MEMORY_MAX_PEOPLE":
		if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 100000 {
			return ErrValidation("SUPPORT_MEMORY_MAX_PEOPLE must be a number of customers from 0 to 100000")
		}
	case "ASSISTANT_DEBUG_DAILY_USD", "ASSISTANT_DEBUG_RUN_USD":
		// NaN passes both comparisons (review 5b80f72 B12b-16)
		if f, err := strconv.ParseFloat(v, 64); err != nil || math.IsNaN(f) || f < 0.01 || f > 10000 {
			return ErrValidation(key + " must be a number of dollars from 0.01 to 10000")
		}
	case "AI_MODEL_PRICES":
		if _, err := parseModelPrices(v); err != nil {
			return ErrValidation(err.Error())
		}
	case "VAPID_SUBJECT":
		if !strings.HasPrefix(v, "mailto:") && !strings.HasPrefix(v, "https://") {
			return ErrValidation("VAPID_SUBJECT must start with mailto: or https://")
		}
	}
	if !accountKeys[key] && strings.ContainsAny(v, "\r\n") {
		return ErrValidation(key + " must be a single line")
	}
	return nil
}

// AdminSaveSettings saves keys from the back office and puts them to use at
// once. An empty value removes the saved key, which falls back to the
// environment. Names that are not in values stay as they are. Nothing is
// saved when the result would not work (a provider without its token, a
// service account that is not one).
func (a *App) AdminSaveSettings(ctx context.Context, actor AdminActor, values map[string]string) (*SettingsView, error) {
	var set, cleared []string
	for key := range values {
		if settingDefByKey(key) == nil {
			return nil, ErrValidation("unknown setting " + key)
		}
		values[key] = strings.TrimSpace(values[key])
		if values[key] == "" {
			cleared = append(cleared, key)
			continue
		}
		if err := checkSetting(key, values[key]); err != nil {
			return nil, err
		}
		set = append(set, key)
	}
	if len(values) == 0 {
		return a.AdminSettings(ctx)
	}
	sort.Strings(set)
	sort.Strings(cleared)

	var in *integrations
	var sig string
	var saved map[string]storedSetting
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one administrator at a time: the check below must see the other's keys
		if _, err := tx.Exec(ctx, `LOCK TABLE platform_settings IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		for _, key := range cleared {
			if _, err := tx.Exec(ctx, `DELETE FROM platform_settings WHERE key=$1`, key); err != nil {
				return err
			}
		}
		for _, key := range set {
			sealed, err := a.sealSetting(ctx, key, values[key])
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO platform_settings (key, value, updated_by) VALUES ($1,$2,$3)
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now(), updated_by=EXCLUDED.updated_by`,
				key, sealed, actor.ID); err != nil {
				return err
			}
		}
		var err error
		if saved, sig, err = a.readSettings(ctx, tx); err != nil {
			return err
		}
		pool, psig, err := a.readRelayPool(ctx, tx)
		if err != nil {
			return err
		}
		sig += psig
		if in, err = buildIntegrations(a.merged(saved), pool, a.relayRT); err != nil {
			return Err(http.StatusUnprocessableEntity, "SETTINGS_INCOMPLETE", err.Error())
		}
		// the names only, never the values
		return adminAudit(ctx, tx, actor, "settings.update", "settings", 0, map[string]any{"set": set, "cleared": cleared})
	})
	if err != nil {
		return nil, wrap("save settings", err)
	}
	before := translatorName(a.translator())
	a.install(in, sig)
	// The keys are in use here already, so a worker in this process sees no
	// change: queue the mall's own texts for a new translation service now.
	if now := translatorName(a.translator()); now != "" && now != before {
		// the keys are saved and in use, which the page must show: a queue
		// that failed goes to the log (review 5b80f72 B12b-19)
		if err := a.QueueTranslatePlatform(ctx); err != nil {
			log.Printf("settings: the mall's texts were not queued for the new translation service: %v", err)
		}
	}
	return a.settingsView(saved), nil
}

// AdminNewVAPIDKeys makes a fresh web push key pair and saves it. Browsers
// that subscribed with the old pair have to turn reminders on again.
func (a *App) AdminNewVAPIDKeys(ctx context.Context, actor AdminActor) (*SettingsView, error) {
	private, public, err := NewVAPIDKeys()
	if err != nil {
		return nil, wrap("vapid keys", err)
	}
	return a.AdminSaveSettings(ctx, actor, map[string]string{"VAPID_PUBLIC_KEY": public, "VAPID_PRIVATE_KEY": private})
}
