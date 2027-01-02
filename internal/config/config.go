// Package config reads runtime settings from environment variables.
package config

import (
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr              string
	DatabaseURL       string
	ListenDatabaseURL string // direct (non-pooled) connection: LISTEN and migrations
	// Pooled: DATABASE_URL goes through a transaction-mode pooler (a direct
	// address was given beside it)
	Pooled bool
	// DBMaxConns is how many connections each process (api, worker) may open
	// (DB_MAX_CONNS, 20 when unset or not a number; docs/DEPLOY.md §10.5).
	// pool_max_conns in DATABASE_URL wins over it.
	DBMaxConns int
	// MigrateDatabaseURL is the books' owner, for migrations only, when the
	// app itself connects as the restricted role waimai_app
	// (docs/DEPLOY.md §8, docs/BALANCE_CHECK.md §5.1). Defaults to ListenDatabaseURL.
	MigrateDatabaseURL string
	// AppDBPassword, when set, lets waimai_app log in with it (set by migrate).
	AppDBPassword string
	// WalletAlertWebhook gets a JSON POST when a check of the balance books
	// finds a problem (Slack, Telegram bot, 企业微信 or any webhook).
	WalletAlertWebhook string
	AppSecret          string
	// DataKey is the master key of the stored sensitive data (chats,
	// assistant logs, forms, IDs, the keys saved in the back office;
	// docs/SECURITY_DESIGN.md §6.2.3): it wraps a data key a purpose and
	// month. Kept apart from APP_SECRET and from the backups. Empty outside
	// production: one made from APP_SECRET. DataKeyOld is the one before it
	// while it is changed: the data keys it wraps are wrapped again at start.
	DataKey, DataKeyOld string
	CookieSecure        bool
	OTPDevEcho          bool
	// OpenSandbox: this site is the open API's sandbox, whose keys are
	// hm_test_ and whose data is made up (docs/OPEN_API_DESIGN.md §10).
	OpenSandbox bool
	// OpenSandboxURL is where the sandbox is (https://sandbox.order.example.com),
	// for the live site's developers' page to send developers to; empty
	// when there is none.
	OpenSandboxURL string
	// GoogleMapsKey is the browser key for the delivery map. Empty turns the
	// map features off; "stub" serves a tile-less map for tests and demos.
	GoogleMapsKey string
	// GoogleRoutesKey is a server key for the Routes API: the planned route
	// of a rider's trip. Empty keeps the straight-line estimate; "stub" is a
	// stand-in for tests and demos.
	GoogleRoutesKey string

	// Menu translation (docs/I18N_DESIGN.md §6.5). TranslateProvider is
	// claude-haiku-5-5 (the default when an Anthropic key is set),
	// claude-sonnet-5-5, google, off, or stub (tests: marks the text instead
	// of translating it).
	TranslateProvider  string
	AnthropicAPIKey    string
	GoogleTranslateKey string
	// The token relay every model call goes through when it is set
	// (docs/AI_USAGE_DESIGN.md). AIRelayProtocol is anthropic (the Messages
	// API, the default) or openai (Chat Completions). Without a relay,
	// AnthropicAPIKey reaches Anthropic itself.
	// Since the relay pool (docs/AI_RELAY_POOL_DESIGN.md) these three and
	// AnthropicAPIKey are only used while the pool has no relay.
	AIRelayProtocol string
	AIRelayBaseURL  string
	AIRelayAPIKey   string
	// AIRelayChatOK says the relay of AI_RELAY_BASE_URL may be sent customers'
	// chats: it is the model maker's own service, or it promised in writing
	// to keep nothing (docs/SECURITY_DESIGN.md Q13). Anthropic and OpenAI's
	// own addresses need not say so.
	AIRelayChatOK bool
	// MediaURL is the media container (cmd/media) that runs ffmpeg and
	// reads the spreadsheets people upload, apart from the database and the
	// keys (docs/SECURITY_DESIGN.md Q18): http://media:8090. Empty does the
	// work in this process (tests, a machine without containers); a real
	// site must set it.
	MediaURL string
	// The pool's rules (§8.3), set on its page; "" is each one's default:
	// smart, on, 3 lines, 30 s, 60 s, 20 %, 80 %, 30 %, 10 minutes, 20 %.
	// AIAlertWebhook gets a JSON POST when a key is turned off.
	AIRouteStrategy, AIRouteSticky, AIRouteMaxSwitch, AIRouteRateCool, AIRouteErrorCool       string
	AIRouteReserve, AIRouteBusyAt, AIRouteMerchantShare, AIRelayCheckMinutes, AIModelMismatch string
	AIAlertWebhook                                                                            string
	// Reading goods off pictures of a price list (docs/MENU_IMAGE_IMPORT_DESIGN.md
	// §6). MenuVisionModel is the model's name (claude-opus-5-5, the default
	// when a model service is set up, or any name the relay knows), off, or
	// stub (tests).
	// MenuVisionDailyLimit is how many pictures one store may have read in 24
	// hours (60 when empty). GoogleVisionKey, when set, has every price
	// checked against a second, plain text reading of the picture.
	MenuVisionModel      string
	MenuVisionDailyLimit string
	GoogleVisionKey      string
	// Track17Key is the platform's 17TRACK key for the parcel stores' last
	// mile (docs/PARCEL_DESIGN.md §20): off without one, stub in tests.
	Track17Key string
	// The rates page's source (docs/EXCHANGE_RATE_DESIGN.md §11.1, Q5): FXSource
	// "" or "frankfurter" (the public Frankfurter), "url" (one's own
	// Frankfurter at FXSourceURL), "oxr" (Open Exchange Rates with
	// FXOXRAppID; the history still from the public Frankfurter) or "stub"
	// (tests). FXAlertWebhook gets a JSON POST when the prices could not be
	// read for 6 hours, a price was held back or a major one is old (HL43).
	FXSource       string
	FXSourceURL    string
	FXOXRAppID     string
	FXAlertWebhook string
	// MailSMTPURL is the mail server the platform's emails go out by
	// (smtp://user:password@host:587, or smtps:// for TLS from the start);
	// empty: they are written to the log, not sent. MailFrom is the sender.
	// Used for the results of news complaints (docs/NEWS_DESIGN.md §6.9).
	MailSMTPURL   string
	MailFrom      string
	EmbedWorker   bool
	StaticDir     string
	PublicBaseURL string // customer-facing origin, for order links in SMS
	// SiteURL is the company website's address (site/, SITE_URL): the
	// platform is one organisation there and here (docs/GEO_DESIGN.md §11.2).
	SiteURL string
	// StoreSiteDomain is the domain under which each store has its own page,
	// <store_no>.<StoreSiteDomain> (docs/ORDER_TYPES_DESIGN.md §5).
	StoreSiteDomain string
	// SEONoIndex keeps the whole site out of search engines (true, false;
	// empty: only while PUBLIC_BASE_URL is not set, a test site).
	// PageTemplateURL is where the api reads the built index.html the
	// public pages start from when it has no STATIC_DIR: the web container
	// (http://web/index.html) by default (docs/SEO_DESIGN.md §6.2).
	SEONoIndex, PageTemplateURL string
	// NewsFetchLocal lets the news's sources be read from this machine or
	// its network: for the browser tests' own feed only, never on a server
	// (docs/NEWS_DESIGN.md §6.4).
	NewsFetchLocal bool
	// WebhookLocal lets the open API's webhook addresses be http and on this
	// machine or network: for the browser tests' own receiver only, never on
	// a server (docs/OPEN_API_DESIGN.md §6.8).
	WebhookLocal bool
	// TelegramAPI is where the requests of the chats' Telegram bots go instead
	// of api.telegram.org (docs/TELEGRAM_DESIGN.md): the tests' stand-in, never
	// on a live site, where it would be given every bot's key.
	TelegramAPI string
	// ThemeDev offers the store page's templates still being made (theme.json
	// builtin false, app.DevThemes) to every store: for developers' machines
	// and the browser tests only (docs/STORE_THEME_API.md §9).
	ThemeDev bool
	// CFCountryTrusted reads the country of an open API call from
	// Cloudflare's CF-IPCountry: only when the site is behind Cloudflare
	// and takes no calls that skip it (a tunnel, or a firewall letting only
	// Cloudflare in); otherwise the caller writes it (review a8647ba A-12,
	// F-5) and the country is left out.
	CFCountryTrusted bool
	// GeoTrustLocal counts a request from this machine with the name of an
	// AI reading for someone as the AI's: for the browser tests only, never
	// on a server (docs/SECURITY_REVIEW_NEW_MODULES.md R34).
	GeoTrustLocal bool
	// PageCacheSeconds is how long the api keeps what it read for a public
	// page (its head and first screen) before reading it again: 60 when not
	// set, 0 reads it every time (docs/SEO_DESIGN.md §6.2).
	PageCacheSeconds string
	// RiderChatHours is how long after a delivery ended the customer and the
	// rider still write to each other (docs/RIDER_CHAT_DESIGN.md); "" is 3.
	RiderChatHours string
	// LiveKit carries the voice calls between customers and riders: the
	// address browsers connect to (wss://…) and the key pair that signs
	// their passes. Without all three there are no calls.
	LiveKitURL, LiveKitAPIKey, LiveKitAPISecret string
	// The message assistant (docs/MESSAGE_ASSISTANT_DESIGN.md §9.1): the two
	// switches (true/false, off when empty), the model (a model's name or
	// stub; "" is claude-opus-5-5) and the caps ("" is the default: 50
	// inquiries and 500000 tokens a store a day, no monthly cap, 8 answers an
	// inquiry).
	AssistantOn, SupportAssistantOn, AssistantModel string
	// The helper (docs/HELPER_DESIGN.md §16.4): its switch on each side
	// (true/false, on when empty) and what a person who did not choose sees
	// (pet or plain, pet when empty).
	HelperCustomerOn, HelperMerchantOn, HelperWorkOn, HelperAdminOn, HelperLook string
	// the hippo's tips (§12): on when empty; how long a stop is, the minutes
	// between two and how many a day, for customers, the back office and the
	// workbench ("idle:20,30,45 gap:3,5,10 day:3,5,2" when empty)
	HelperTipsOn, HelperTipLimits string
	// asking the model (§10, ZS24): on when empty; the calls a visitor, a
	// customer, a staff member and a store may make a day ("visitor:5
	// customer:20 staff:50 store:300" when empty); the platform's dollars a
	// day (10 when empty); HELPER_MODEL "stub" is the tests' stand-in, ""
	// the model of the message assistant's "models" tab
	HelperModelOn, HelperLimits, HelperDayBudget, HelperModel string
	// "刚才问的是这个吗？" after nothing was found (docs/HELPER_GROW_DESIGN.md
	// ZS53, Q3): on when empty
	HelperAskTeach string
	// HelperLearnOn, HelperLearnKinds, HelperLearnLimits, HelperLearnAt: the
	// helper learns by itself each night (docs/HELPER_GROW_DESIGN.md §17.4)
	HelperLearnOn     string
	HelperLearnKinds  string
	HelperLearnLimits string
	HelperLearnAt     string
	// HelperLearnReview: what the helper learned waits for the platform's
	// 用上 (ZS80, Q2): off when empty
	HelperLearnReview                         string
	AssistantDailyCases, AssistantDailyTokens string
	AssistantMonthlyTokens, AssistantMaxTurns string
	// AssistantLearnOn: the assistant learns from the staff (true/false, on
	// when empty; docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7).
	AssistantLearnOn string
	// AssistantMemoryOn: the assistant remembers what customers say of
	// themselves (true/false, on when empty; §6); SupportMemoryMaxPeople: how
	// many customers the platform's support remembers ("" is 500).
	AssistantMemoryOn, SupportMemoryMaxPeople string
	// AssistantPromoteDefault: "主动提活动" for stores that never changed it
	// (true/false, on when empty); AssistantEvalWeekly: the worker runs the
	// evaluation set once a week and alerts when it got worse (on when empty).
	AssistantPromoteDefault, AssistantEvalWeekly string
	// The debug page's caps in US dollars ("" is 20 a day, 10 a comparison
	// before asking again; docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.6).
	AssistantDebugDailyUSD, AssistantDebugRunUSD string
	// AIModelPrices are prices typed for models without a built-in one:
	// {"model": {"in":…, "out":…, "cache_read":…}} in US dollars a million tokens.
	AIModelPrices string
	// Cloudflare Turnstile, the human check of the self-service sign-up
	// (docs/MERCHANT_SIGNUP_DESIGN.md §8.5): off unless both keys are set,
	// and then only asked of an address that looks busy.
	TurnstileSiteKey, TurnstileSecretKey string

	// Web push for the staff workbench in a browser. Empty keys turn it off.
	// Make a pair with: admin vapid
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	VAPIDSubject    string // mailto: or https: contact for the push services
	// FCMServiceAccount is the Firebase service account for push to the
	// Android and iPhone apps: the JSON itself or the path of its file.
	FCMServiceAccount string
	// GoogleIndexingAccount is the Google service account that tells
	// Google's Indexing API about jobs (docs/SEO_DESIGN.md §9.4): the JSON
	// itself or the path of its file. Search Console names it an owner.
	GoogleIndexingAccount string

	SMSProvider        string // log (default), webhook, twilio
	SMSWebhookURL      string
	SMSWebhookAuth     string
	TwilioAccountSID   string
	TwilioAuthToken    string
	TwilioFrom         string
	TwilioMessagingSID string

	// Object storage and CDN (docs/OBJECT_STORAGE_DESIGN.md). StorageDriver is
	// "s3" to keep new files in an S3-compatible store; anything else keeps
	// them in the database.
	StorageDriver     string
	S3Provider        string // r2, s3, oss, minio, other
	S3Endpoint        string // the R2 account id or the full endpoint
	S3Region          string
	S3AccessKeyID     string
	S3SecretAccessKey string
	S3BucketPublic    string
	S3BucketPrivate   string
	CDNBaseURL        string // where public files are read from
	// UploadDirect "off" sends every upload through this server.
	UploadDirect string
	// CFZoneID and CFPurgeToken, both optional: the CDN's copy of a public
	// file is cleared when the file is taken away (Cloudflare's purge API).
	CFZoneID     string
	CFPurgeToken string
}

// dbMaxConns reads DB_MAX_CONNS: 0 (the default, db.DefaultMaxConns) when
// it is empty, not a number or not positive. More than maxDBConns is a slip
// of the hand: the most is taken, and said in the log. 3000000000 went over
// what the pool counts in, and neither process started (review d70f746
// B33-7).
func dbMaxConns(v string) int {
	v = strings.TrimSpace(v)
	n, err := strconv.Atoi(v)
	switch {
	case errors.Is(err, strconv.ErrRange) && !strings.HasPrefix(v, "-"), err == nil && n > maxDBConns:
		log.Printf("DB_MAX_CONNS=%s is more than a process can use: %d is taken (docs/DEPLOY.md §10.5)", v, maxDBConns)
		return maxDBConns
	case err != nil || n <= 0:
		return 0
	}
	return n
}

// maxDBConns is the most connections one process may be told to open.
const maxDBConns = 1000

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}

func Load() Config {
	c := Config{
		Addr:        env("ADDR", ":8080"),
		DatabaseURL: env("DATABASE_URL", "postgres://postgres@localhost:5432/waimai?sslmode=disable"),
		DBMaxConns:  dbMaxConns(env("DB_MAX_CONNS", "")),
		AppSecret:   env("APP_SECRET", DevSecret),
		DataKey:     env("DATA_KEY", ""),
		DataKeyOld:  env("DATA_KEY_OLD", ""),
		// an https site sends its cookies over https only (SEC-15)
		CookieSecure:         envBool("COOKIE_SECURE", strings.HasPrefix(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "https://")),
		OTPDevEcho:           envBool("OTP_DEV_ECHO", false),
		OpenSandbox:          envBool("OPEN_SANDBOX", false),
		OpenSandboxURL:       strings.TrimRight(strings.TrimSpace(env("OPEN_SANDBOX_URL", "")), "/"),
		EmbedWorker:          envBool("EMBED_WORKER", false),
		StaticDir:            env("STATIC_DIR", ""),
		GoogleMapsKey:        env("GOOGLE_MAPS_API_KEY", ""),
		GoogleRoutesKey:      env("GOOGLE_ROUTES_API_KEY", ""),
		TranslateProvider:    env("TRANSLATE_PROVIDER", ""),
		AnthropicAPIKey:      env("ANTHROPIC_API_KEY", ""),
		GoogleTranslateKey:   env("GOOGLE_TRANSLATE_API_KEY", ""),
		AIRelayProtocol:      env("AI_RELAY_PROTOCOL", ""),
		AIRelayBaseURL:       env("AI_RELAY_BASE_URL", ""),
		AIRelayAPIKey:        env("AI_RELAY_API_KEY", ""),
		AIRelayChatOK:        envBool("AI_RELAY_CHAT_OK", false),
		MediaURL:             env("MEDIA_URL", ""),
		AIRouteStrategy:      env("AI_ROUTE_STRATEGY", ""),
		AIRouteSticky:        env("AI_ROUTE_STICKY", ""),
		AIRouteMaxSwitch:     env("AI_ROUTE_MAX_SWITCH", ""),
		AIRouteRateCool:      env("AI_ROUTE_RATE_COOL", ""),
		AIRouteErrorCool:     env("AI_ROUTE_ERROR_COOL", ""),
		AIRouteReserve:       env("AI_ROUTE_RESERVE_REALTIME", ""),
		AIRouteBusyAt:        env("AI_ROUTE_BUSY_AT", ""),
		AIRouteMerchantShare: env("AI_ROUTE_MERCHANT_SHARE", ""),
		AIRelayCheckMinutes:  env("AI_RELAY_CHECK_MINUTES", ""),
		AIModelMismatch:      env("AI_MODEL_MISMATCH_ALERT", ""),
		AIAlertWebhook:       env("AI_ALERT_WEBHOOK", ""),
		MenuVisionModel:      env("MENU_VISION_MODEL", ""),
		MenuVisionDailyLimit: env("MENU_VISION_DAILY_LIMIT", ""),
		GoogleVisionKey:      env("GOOGLE_VISION_API_KEY", ""),
		Track17Key:           env("TRACK17_KEY", ""),
		FXSource:             env("FX_SOURCE", ""),
		FXSourceURL:          env("FX_SOURCE_URL", ""),
		FXOXRAppID:           env("FX_OXR_APP_ID", ""),
		FXAlertWebhook:       env("FX_ALERT_WEBHOOK", ""),
		MailSMTPURL:          env("MAIL_SMTP_URL", ""),
		MailFrom:             env("MAIL_FROM", ""),

		VAPIDPublicKey:        env("VAPID_PUBLIC_KEY", ""),
		VAPIDPrivateKey:       env("VAPID_PRIVATE_KEY", ""),
		VAPIDSubject:          env("VAPID_SUBJECT", ""),
		FCMServiceAccount:     env("FCM_SERVICE_ACCOUNT", ""),
		GoogleIndexingAccount: env("GOOGLE_INDEXING_ACCOUNT", ""),

		AssistantOn:             env("ASSISTANT_ON", ""),
		HelperCustomerOn:        env("HELPER_CUSTOMER_ON", ""),
		HelperMerchantOn:        env("HELPER_MERCHANT_ON", ""),
		HelperWorkOn:            env("HELPER_WORK_ON", ""),
		HelperAdminOn:           env("HELPER_ADMIN_ON", ""),
		HelperLook:              env("HELPER_LOOK", ""),
		HelperTipsOn:            env("HELPER_TIPS_ON", ""),
		HelperTipLimits:         env("HELPER_TIP_LIMITS", ""),
		HelperModelOn:           env("HELPER_MODEL_ON", ""),
		HelperLimits:            env("HELPER_LIMITS", ""),
		HelperDayBudget:         env("HELPER_DAY_BUDGET", ""),
		HelperModel:             env("HELPER_MODEL", ""),
		HelperAskTeach:          env("HELPER_ASK_TEACH", ""),
		HelperLearnOn:           env("HELPER_LEARN_ON", ""),
		HelperLearnKinds:        env("HELPER_LEARN_KINDS", ""),
		HelperLearnLimits:       env("HELPER_LEARN_LIMITS", ""),
		HelperLearnAt:           env("HELPER_LEARN_AT", ""),
		HelperLearnReview:       env("HELPER_LEARN_REVIEW", ""),
		TurnstileSiteKey:        env("TURNSTILE_SITE_KEY", ""),
		TurnstileSecretKey:      env("TURNSTILE_SECRET_KEY", ""),
		SupportAssistantOn:      env("SUPPORT_ASSISTANT_ON", ""),
		AssistantModel:          env("ASSISTANT_MODEL", ""),
		AssistantDailyCases:     env("ASSISTANT_DAILY_CASES", ""),
		AssistantDailyTokens:    env("ASSISTANT_DAILY_TOKENS", ""),
		AssistantMonthlyTokens:  env("ASSISTANT_MONTHLY_TOKENS", ""),
		AssistantMaxTurns:       env("ASSISTANT_MAX_TURNS", ""),
		AssistantLearnOn:        env("ASSISTANT_LEARN_ON", ""),
		AssistantMemoryOn:       env("ASSISTANT_MEMORY_ON", ""),
		SupportMemoryMaxPeople:  env("SUPPORT_MEMORY_MAX_PEOPLE", ""),
		AssistantPromoteDefault: env("ASSISTANT_PROMOTE_DEFAULT", ""),
		AssistantEvalWeekly:     env("ASSISTANT_EVAL_WEEKLY", ""),
		AssistantDebugDailyUSD:  env("ASSISTANT_DEBUG_DAILY_USD", ""),
		AssistantDebugRunUSD:    env("ASSISTANT_DEBUG_RUN_USD", ""),
		AIModelPrices:           env("AI_MODEL_PRICES", ""),

		PublicBaseURL:      env("PUBLIC_BASE_URL", ""),
		SiteURL:            env("SITE_URL", ""),
		StoreSiteDomain:    env("STORE_SITE_DOMAIN", ""),
		SEONoIndex:         env("SEO_NOINDEX", ""),
		NewsFetchLocal:     envBool("NEWS_FETCH_LOCAL", false),
		WebhookLocal:       envBool("WEBHOOK_LOCAL", false),
		TelegramAPI:        env("TELEGRAM_API", ""),
		ThemeDev:           envBool("THEME_DEV", false),
		CFCountryTrusted:   envBool("CF_IPCOUNTRY_TRUSTED", false),
		GeoTrustLocal:      envBool("GEO_TRUST_LOCAL", false),
		PageTemplateURL:    env("PAGE_TEMPLATE_URL", ""),
		PageCacheSeconds:   env("PAGE_CACHE_SECONDS", "60"),
		RiderChatHours:     env("RIDER_CHAT_HOURS", ""),
		LiveKitURL:         env("LIVEKIT_URL", ""),
		LiveKitAPIKey:      env("LIVEKIT_API_KEY", ""),
		LiveKitAPISecret:   env("LIVEKIT_API_SECRET", ""),
		SMSProvider:        env("SMS_PROVIDER", "log"),
		SMSWebhookURL:      env("SMS_WEBHOOK_URL", ""),
		SMSWebhookAuth:     env("SMS_WEBHOOK_AUTH", ""),
		TwilioAccountSID:   env("TWILIO_ACCOUNT_SID", ""),
		TwilioAuthToken:    env("TWILIO_AUTH_TOKEN", ""),
		TwilioFrom:         env("TWILIO_FROM", ""),
		TwilioMessagingSID: env("TWILIO_MESSAGING_SERVICE_SID", ""),

		StorageDriver:     env("STORAGE_DRIVER", ""),
		S3Provider:        env("S3_PROVIDER", ""),
		S3Endpoint:        env("S3_ENDPOINT", ""),
		S3Region:          env("S3_REGION", ""),
		S3AccessKeyID:     env("S3_ACCESS_KEY_ID", ""),
		S3SecretAccessKey: env("S3_SECRET_ACCESS_KEY", ""),
		S3BucketPublic:    env("S3_BUCKET_PUBLIC", ""),
		S3BucketPrivate:   env("S3_BUCKET_PRIVATE", ""),
		CDNBaseURL:        env("CDN_BASE_URL", ""),
		UploadDirect:      env("UPLOAD_DIRECT", ""),
		CFZoneID:          env("CF_ZONE_ID", ""),
		CFPurgeToken:      env("CF_PURGE_TOKEN", ""),
	}
	// DIRECT_DATABASE_URL (older name: LISTEN_DATABASE_URL) is only needed when
	// DATABASE_URL goes through a transaction-mode pooler.
	c.ListenDatabaseURL = env("DIRECT_DATABASE_URL", env("LISTEN_DATABASE_URL", c.DatabaseURL))
	if c.Pooled = c.ListenDatabaseURL != c.DatabaseURL; c.Pooled {
		c.DatabaseURL = PoolerSafe(c.DatabaseURL)
	}
	c.MigrateDatabaseURL = env("MIGRATE_DATABASE_URL", c.ListenDatabaseURL)
	c.AppDBPassword = env("APP_DB_PASSWORD", "")
	c.WalletAlertWebhook = env("WALLET_ALERT_WEBHOOK", "")
	return c
}

// PoolerSafe makes a connection URL usable through a transaction-mode pooler
// (PgBouncer and the "pooled" endpoints of managed databases). Such a pooler
// hands every transaction to whichever server connection is free, so named
// prepared statements, which pgx caches per connection by default, end up on
// the wrong connection ("prepared statement already exists / does not exist").
// cache_describe keeps typed parameters but never leaves a statement behind.
// A mode already chosen in the URL is kept. The keyword form
// (host=... dbname=...) takes it as one more keyword (review 58fcf7d L61).
func PoolerSafe(url string) string {
	if strings.Contains(url, "default_query_exec_mode=") {
		return url
	}
	if u := strings.TrimSpace(url); !strings.HasPrefix(u, "postgres://") && !strings.HasPrefix(u, "postgresql://") {
		return strings.TrimRight(url, " ") + " default_query_exec_mode=cache_describe"
	}
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	return url + sep + "default_query_exec_mode=cache_describe"
}
