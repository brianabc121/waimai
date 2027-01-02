package app

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The background worker: a loop of periodic tasks. Every run of a task and
// every turn of the loop is recorded, so that the back office can tell
// whether the worker is alive and what it last did.

const (
	workerTick      = 5 * time.Second
	cleanupInterval = 10 * time.Minute
	// how often finished orders are given to the posts that brought them
	attributionInterval = 2 * time.Minute
	// workerOffline is how long without a heartbeat before an instance counts
	// as gone: three missed turns of the loop.
	workerOffline = 20 * time.Second
)

// workerTasks lists the periodic tasks in the order they run, with how often:
// every task runTask is given, so the platform's monitor shows each (review
// 58fcf7d L33; TestReviewWorkerTasksListed).
var workerTasks = []struct {
	Name     string
	Interval time.Duration
}{
	{"expire_pending", workerTick},
	{"expire_addons", workerTick},
	{"expire_change_requests", workerTick},
	{"release_scheduled", workerTick},
	{"group_runs", workerTick},
	{"pay_asks", workerTick},
	{"rider_calls", workerTick},
	{"rider_trips", tripInterval},
	{"jobs", workerTick},
	{"assist_sweep", workerTick},
	// a learning's step that stopped half-way (review 5b80f72 B22b-14)
	{"assist_learn_resume", workerTick},
	{"ai_batch_poll", aiBatchCheck},
	{"move_files", workerTick}, // only while files are being moved
	{"check_domains", tripInterval},
	{"small_images", smallInterval}, // each turn while there are pictures without a small copy
	{"cleanup", cleanupInterval},
	{"settlements", cleanupInterval},
	// the platform's fees: last month's statement told to each merchant, a
	// rate that goes up told before it starts (docs/PLATFORM_FEE_DESIGN.md §4.5, §4.1)
	{"fee_notes", cleanupInterval},
	{"fee_watch", cleanupInterval},
	// the paid clicks on ads of each hour that ended, one journal a merchant
	// (docs/MALL_ADS_DESIGN.md §9.4)
	{"tg_charge", cleanupInterval},
	{"wallet_check", walletCheckInterval},
	// what is worked out once and kept: the members something changed for,
	// the months of the fee books that are over, and each night's comparison
	// (docs/RECOMPUTE_DESIGN.md 5.1)
	{"member_totals", workerTick},
	{"fee_months", cleanupInterval},
	{"stored_check", storedCheckInterval},
	{"order_money", storedCheckInterval},
	{"growth", storedCheckInterval},
	{"opening_reminders", cleanupInterval},
	{"new_stores", cleanupInterval},
	{"ai_relay_check", relayCheckInterval},
	{"assist_nightly", cleanupInterval},
	// the helper learns, once a night (docs/HELPER_GROW_DESIGN.md §7–9)
	{"helper_learn", cleanupInterval},
	{"membership_reminders", cleanupInterval},
	{"comeback_reminders", cleanupInterval},
	// class waitlists past the store's cut (docs/SERVICE_DESIGN.md §5.11)
	{"class_waits", cleanupInterval},
	{"jobs_long", workerTick},
	// the training videos and documents, a lane of their own (docs/TRAINING_DESIGN.md §12.4)
	{"jobs_media", workerTick},
	// the posts' videos joined and looked at (docs/PLAZA_VIDEO_DESIGN.md §14.3)
	{"jobs_video", workerTick},
	{"publish_posts", workerTick},
	{"post_orders", attributionInterval},
	{"hire_sweep", cleanupInterval},
	{"market_sweep", cleanupInterval},
	// homes past their days, "还在租吗", 谈着呢 back to open (docs/HOMES_DESIGN.md FY46–FY49)
	{"house_sweep", cleanupInterval},
	{"plaza_merge", cleanupInterval},
	{"group_clock", workerTick},
	// meetups' deadlines, reminders and ends (docs/MEETUP_DESIGN.md HZ21, HZ23)
	{"meetup_clock", workerTick},
	// the head office's hand-downs set for a time (docs/CHAIN_DESIGN.md §7.5)
	{"hq_publish", workerTick},
	{"group_brake", cleanupInterval},
	{"seo_notify", seoNotifyInterval},
	// the news's sources read, the licences looked at (docs/NEWS_DESIGN.md §6.4, §4.2)
	{"news_fetch", newsFetchInterval},
	{"news_sweep", newsSweepInterval},
	// the safety alerts and the morning news pushed (§5.7)
	{"news_push", newsPushInterval},
	// 汇率页: the hourly read and the five years read back (docs/EXCHANGE_RATE_DESIGN.md §11.1)
	{"fx_fetch", fxCheckEvery},
	{"fx_backfill", fxCheckEvery},
	// the city pages' lists each night, a city's monthly data each month (docs/GEO_DESIGN.md §6.7, §7)
	{"geo_city", cleanupInterval},
	// the AI check on Sundays (§8)
	{"geo_check", cleanupInterval},
	// parcels: problems and long kept, receivers' IDs forgotten, the
	// platform's watch (docs/PARCEL_DESIGN.md §4.9, §8.4, §18)
	{"parcel_clock", cleanupInterval},
	{"parcel_receivers", cleanupInterval},
	{"parcel_watch", parcelWatchInterval},
	// the last mile's courier asked after (17TRACK, §20)
	{"parcel_track", parcelWatchInterval},
	// training manuals deleted 30 days ago and files no manual uses (docs/TRAINING_DESIGN.md §5.5)
	{"training_clean", cleanupInterval},
	// the daily checklists' times made, closed and reminded; their photos
	// deleted after the store's days (docs/CHECKLIST_DESIGN.md §17.3)
	{"checklist_clock", checklistInterval},
	{"checklist_purge", cleanupInterval},
	{"vision_spent", cleanupInterval},
	// staff requests nobody decided in a day reminded once, the photos of
	// leave deleted after the store's days; leave given each year
	// (docs/STAFF_REQUEST_DESIGN.md §17.3)
	{"request_remind", cleanupInterval},
	{"leave_grant", cleanupInterval},
	// musts worked out again for staff who came or went, reminders before the due (§6.3)
	{"training_due", cleanupInterval},
	// swaps nobody answered in a day lapse; open shifts told to the post
	// (§6.7)
	{"rota_open_notice", cleanupInterval},
	// inventory: low stock and items sold out by their stock (or back) told;
	// items limited each day filled up before opening, the daily use
	// (docs/INVENTORY_DESIGN.md §21.3)
	{"stock_alerts", cleanupInterval},
	{"stock_daily", cleanupInterval},
	// the open API's minutes folded into hours and days, the old dropped
	// (docs/OPEN_API_DESIGN.md §9.3)
	{"open_api_roll", cleanupInterval},
	// the open API's alerts looked at each minute (§9.5)
	{"open_alerts", openAlertsInterval},
	// keys about to expire and keys nobody uses told to the owner (§5.2)
	{"open_key_remind", cleanupInterval},
	// the store templates stores show, watched (docs/STORE_THEME_DESIGN.md §9)
	{"theme_watch", themeWatchInterval},
	// the heat of the posts in the plaza worked out again (docs/PLAZA_HEAT_DESIGN.md §5.4)
	{"post_heat", heatInterval},
	// what new and changed posts are about, worked out (docs/PLAZA_RECO_DESIGN.md §16.2)
	{"post_tag", postTagInterval},
	// which posts are alike by who liked both (docs/PLAZA_RECO_DESIGN.md RC81)
	{"post_similar", postSimilarInterval},
	// where the heat's tiers start and the average of each kind of post,
	// once a day (docs/PLAZA_RECO_DESIGN.md RC21)
	{"heat_night", heatNightInterval},
	{"tag_grow", tagGrowInterval},
	// what the day before brought each writer, a line a day at most
	// (docs/PLAZA_RECO_DESIGN.md RC74)
	{"post_digest", postDigestInterval},
	// the pictures and videos of posts nobody used, a week after (docs/PLAZA_PERF_DESIGN.md PF2)
	{"post_pictures", postPicturesInterval},
	// 用户等级: once a day everyone something changed for is worked out, on
	// the 1st the month's review (docs/USER_LEVEL_DESIGN.md §7.2, DJ30)
	{"level_daily", levelDailyInterval},
	// 黄页: the stores' entries kept from their shops, who saw what
	// forgotten after its days (docs/YELLOW_PAGES_DESIGN.md §16.5)
	{"yp_sweep", cleanupInterval},
	// 关注: new followers told in one notice, the new posts of "特别关注"
	// pushed (docs/FOLLOW_DESIGN.md §12)
	{"follow_sweep", followSweepInterval},
	// 陌生消息: who has strangers waiting told once a day, old ones let be
	// (docs/CONTACTS_DESIGN.md §6)
	{"stranger_sweep", followSweepInterval},
	// the platform's accounts' batches, item by item (docs/OPS_API_DESIGN.md YY34, YY40)
	{"ops_jobs", workerTick},
	// the platform's accounts reported or blocked too much, paused (docs/OPS_API_DESIGN.md YY24)
	{"ops_watch", cleanupInterval},
	// Telegram: a lane of its own (telegram_run.go), which notes what it did
	// once a minute
	{"telegram_send", telegramNoteEvery},
	{"telegram_files", telegramNoteEvery},
	{"telegram_poll", telegramNoteEvery},
}

// levelDailyInterval is how often the worker looks whether the day's run
// of the levels is due (and goes on with one that did not finish): the run
// itself is once a day, at the rules' hour.
const levelDailyInterval = time.Minute

// themeWatchInterval is how often the store templates' numbers are looked
// at: a template more than 1% of whose opens broke is blocked within minutes.
const themeWatchInterval = 5 * time.Minute

// openAlertsInterval is how often the open API's alerts are looked at: their
// windows are 5 minutes.
const openAlertsInterval = time.Minute

// checklistInterval is how often the daily checklists' clock runs: their
// reminders are to the minute.
const checklistInterval = time.Minute

// parcelWatchInterval is how often the platform's watch of the parcel
// stores runs; a store is reminded once a day all the same.
const parcelWatchInterval = time.Hour

// relayCheckInterval is how often the worker looks for keys out of quota
// whose next try came (docs/AI_RELAY_POOL_DESIGN.md §7.1).
const relayCheckInterval = time.Minute

// Worker is one running worker loop.
type Worker struct {
	app              *App
	logf             func(string, ...any)
	instance         string
	hostname         string
	embedded         bool
	startedAt        time.Time
	lastCleanup      time.Time
	lastBooks        time.Time
	lastStored       time.Time
	lastNight        time.Time
	lastAttribution  time.Time
	lastTrips        time.Time
	lastDomains      time.Time
	lastSmalls       time.Time
	lastBatches      time.Time
	lastRelays       time.Time
	lastSEO          time.Time
	lastNewsFetch    time.Time
	lastNewsSweep    time.Time
	lastNewsPush     time.Time
	lastFx           time.Time
	lastParcelWatch  time.Time
	lastChecklists   time.Time
	lastOpenAlerts   time.Time
	lastThemeWatch   time.Time
	lastHeat         time.Time
	heat             heatRound
	lastPostTags     time.Time
	lastPostSimilar  time.Time
	lastHeatNight    time.Time
	lastTagGrow      time.Time
	lastPostDigest   time.Time
	lastPostPictures time.Time
	lastFollows      time.Time
	lastLevels       time.Time
}

// NewWorker prepares a worker loop. embedded says that it runs inside the api process.
func (a *App) NewWorker(logf func(string, ...any), embedded bool) *Worker {
	host, _ := os.Hostname()
	if host == "" {
		host = "unknown"
	}
	return &Worker{app: a, logf: logf, embedded: embedded, hostname: host, startedAt: time.Now(),
		instance: "worker-" + hex.EncodeToString(randomBytes(4))}
}

// Instance is the id this worker reports its heartbeat under.
func (w *Worker) Instance() string { return w.instance }

// taskSteps makes one task of a few that have nothing to do with each other:
// each runs whatever became of those before it (review d70f746 B09…B23-8:
// one bad row of the statistics kept customers' numbers from being hidden).
func taskSteps(steps ...func(context.Context) (int, error)) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		n := 0
		var failed []error
		for _, step := range steps {
			k, err := step(ctx)
			n += k
			if err != nil {
				failed = append(failed, err)
			}
		}
		return n, errors.Join(failed...)
	}
}

// runTask runs one periodic task and records the outcome. Recording is best
// effort: a failure to write the status never stops the task loop.
func (w *Worker) runTask(ctx context.Context, name string, fn func(context.Context) (int, error)) {
	start := time.Now()
	n, err := fn(ctx)
	ms := int(time.Since(start).Milliseconds())
	if ctx.Err() != nil {
		return // shutting down: an interrupted run says nothing about the task
	}
	if err != nil {
		w.logf("worker: %s: %v", name, err)
		_, recErr := w.app.DB.Exec(ctx, `INSERT INTO worker_tasks (task, last_started_at, last_duration_ms, last_count,
				last_error, last_error_at, runs, failures) VALUES ($1,$2,$3,$4,$5,now(),1,1)
			ON CONFLICT (task) DO UPDATE SET last_started_at=$2, last_duration_ms=$3, last_count=$4, last_error=$5,
				last_error_at=now(), runs=worker_tasks.runs+1, failures=worker_tasks.failures+1`,
			name, start, ms, n, truncate(err.Error(), 500))
		if recErr != nil {
			w.logf("worker: record %s: %v", name, recErr)
		}
		return
	}
	if _, recErr := w.app.DB.Exec(ctx, `INSERT INTO worker_tasks (task, last_started_at, last_ok_at, last_duration_ms, last_count, runs)
			VALUES ($1,$2,now(),$3,$4,1)
		ON CONFLICT (task) DO UPDATE SET last_started_at=$2, last_ok_at=now(), last_duration_ms=$3, last_count=$4,
			runs=worker_tasks.runs+1`, name, start, ms, n); recErr != nil {
		w.logf("worker: record %s: %v", name, recErr)
	}
}

func truncate(s string, n int) string {
	// what goes into a text column is valid UTF-8, cut between characters:
	// one bad message failed the whole metrics write, the heartbeat too
	// (review 58fcf7d M39)
	// and has no NUL, which a text column refuses too (review 5b80f72 B12b-17)
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// SearchText is a search box's words for a query: valid UTF-8, trimmed, at
// most n characters. Cutting the bytes split a Chinese character and the
// database refused the query (review 58fcf7d M40).
func SearchText(q string, n int) string {
	// nor a NUL, which PostgreSQL's text refuses (review 5b80f72 B12b-17)
	return firstRunes(strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(q, ""), "\x00", "")), n)
}

// Tick runs every task that is due once and then reports the heartbeat.
func (w *Worker) Tick(ctx context.Context) {
	w.tickLong(ctx)
	w.tickMedia(ctx)
	w.tickVideo(ctx)
	w.tickJobs(ctx)
	w.tickSlow(ctx)
	w.tickPlaza(ctx)
	w.tickBooks(ctx)
	w.tickStored(ctx)
	w.tickNight(ctx)
	w.tickOrders(ctx)
	w.tickOps(ctx)
}

// tickOps is the lane of the platform's accounts' batches: a turn of
// writing posts never waits behind a customer's text, nor holds one back.
func (w *Worker) tickOps(ctx context.Context) {
	w.runTask(ctx, "ops_jobs", w.app.RunOpsJobs)
}

// tickJobs is the lane of the quick jobs (texts, pushes, alerts, the
// assistant's replies): a news source or a courier's tracking that hangs
// in tickSlow does not hold back a new order's push (review 5b80f72 B12b-22).
func (w *Worker) tickJobs(ctx context.Context) {
	w.runTask(ctx, "jobs", w.app.runJobs)
}

// tickLong is the lane of long jobs (reading images, translating menus, the
// assistant's learning), in a loop of its own so that they hold back nothing.
func (w *Worker) tickLong(ctx context.Context) {
	w.runTask(ctx, "jobs_long", w.app.runLongJobs)
}

// tickMedia is the lane of the training videos and documents
// (docs/TRAINING_DESIGN.md §12.4): one at a time, minutes each, in a loop of
// their own so that a translation never waits behind a video.
func (w *Worker) tickMedia(ctx context.Context) {
	w.runTask(ctx, "jobs_media", w.app.runMediaJobs)
}

// tickVideo is the lane of the posts' videos (docs/PLAZA_VIDEO_DESIGN.md
// §14.3): joined and looked at in seconds, two at a time, never behind one
// that is converted.
func (w *Worker) tickVideo(ctx context.Context) {
	w.runTask(ctx, "jobs_video", w.app.runVideoJobs)
}

// tickOrders is the fast loop: the order timers (accept timeout, add-on
// timeout, releasing scheduled orders) and the heartbeat. Nothing in it calls
// an outside service, so a slow translation or text message cannot hold back
// an order that is due.
func (w *Worker) tickOrders(ctx context.Context) {
	start := time.Now()
	a := w.app
	w.runTask(ctx, "expire_pending", func(ctx context.Context) (int, error) {
		n, err := a.ExpirePendingOrders(ctx)
		if n > 0 {
			w.logf("worker: cancelled %d orders that were not accepted in time", n)
		}
		return n, err
	})
	w.runTask(ctx, "expire_addons", a.ExpireAddons)
	w.runTask(ctx, "expire_change_requests", a.ExpireChangeRequests)
	w.runTask(ctx, "release_scheduled", a.ReleaseScheduled)
	// 商家拼单 deadlines: their orders accepted or refused together (group_runs_clock.go)
	w.runTask(ctx, "group_runs", a.RunGroupRunClock)
	// orders no friend paid in time (pay_asks.go)
	w.runTask(ctx, "pay_asks", a.RunPayAskClock)
	w.runTask(ctx, "rider_calls", a.SweepRiderCalls)
	if time.Since(w.lastTrips) > tripInterval {
		w.runTask(ctx, "rider_trips", a.AdvanceTrips)
		w.lastTrips = time.Now()
	}
	if ctx.Err() != nil {
		return
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO worker_instances (instance, hostname, embedded, started_at, last_beat_at, last_loop_ms)
			VALUES ($1,$2,$3,$4,now(),$5)
		ON CONFLICT (instance) DO UPDATE SET last_beat_at=now(), last_loop_ms=$5`,
		w.instance, w.hostname, w.embedded, w.startedAt, int(time.Since(start).Milliseconds())); err != nil {
		w.logf("worker: heartbeat: %v", err)
	}
}

// tickBooks is the lane of the money books: the platform's statements and
// fees, then the check of the books (docs/BALANCE_CHECK.md §5.4), in this
// order, for the check goes by what the ones before it booked and decided.
// It is a loop of its own because the check of everything, once a day, takes
// longer the more orders there are: it held back the posts, the checklists'
// and the meetups' reminders (docs/RECOMPUTE_DESIGN.md CF7).
func (w *Worker) tickBooks(ctx context.Context) {
	if time.Since(w.lastBooks) <= cleanupInterval {
		return
	}
	a := w.app
	// apart from the cleanup so that nothing there keeps the monthly
	// statements from being written (review 2e50bcc M03)
	w.runTask(ctx, "settlements", a.MakeSettlements)
	w.runTask(ctx, "fee_notes", a.FeeNotes)
	// who is stopped for what it owes, as far as time decides it: a pass
	// that ended, an oldest fee standing too long (FW12)
	w.runTask(ctx, "fee_watch", a.FeeWatch)
	// the clicks on ads of the hours that ended (W74)
	w.runTask(ctx, "tg_charge", a.TgCharge)
	w.runTask(ctx, "wallet_check", a.WalletCheckDue)
	w.lastBooks = time.Now()
}

// tickStored is the lane of the numbers worked out once and kept
// (docs/RECOMPUTE_DESIGN.md 5.1): the lists that sort by them are as far
// behind the orders as this lane is, so it waits for nothing else.
func (w *Worker) tickStored(ctx context.Context) {
	w.runTask(ctx, "member_totals", w.app.SettleMemberTotals)
	if time.Since(w.lastStored) > cleanupInterval {
		w.runTask(ctx, "fee_months", w.app.CloseFeeMonths)
		w.runTask(ctx, "stored_check", w.app.StoredCheckDue)
		w.lastStored = time.Now()
	}
}

// tickNight is the lane of the checks that go over a lot at night, once each
// (docs/RECOMPUTE_DESIGN.md CF13): it may take minutes and nothing waits for it.
func (w *Worker) tickNight(ctx context.Context) {
	if time.Since(w.lastNight) <= cleanupInterval {
		return
	}
	w.runTask(ctx, "order_money", w.app.OrderMoneyDue)
	w.runTask(ctx, "growth", w.app.GrowthDue)
	w.lastNight = time.Now()
}

// tickSlow is the loop of the housekeeping that may take a while; the
// quick jobs have tickJobs, the plaza's work tickPlaza, the money books tickBooks.
func (w *Worker) tickSlow(ctx context.Context) {
	a := w.app
	w.runTask(ctx, "assist_sweep", a.AssistSweep)
	w.runTask(ctx, "assist_learn_resume", a.AssistLearnResume)
	// the stores' posts and the news, each at its time (docs/NEWS_DESIGN.md §6.3)
	w.runTask(ctx, "publish_posts", func(ctx context.Context) (int, error) {
		n, err := a.PublishDuePosts(ctx)
		if err != nil {
			return n, err
		}
		m, err := a.PublishDueNews(ctx)
		return n + m, err
	})
	if time.Since(w.lastChecklists) > checklistInterval {
		w.runTask(ctx, "checklist_clock", a.ChecklistClock)
		w.lastChecklists = time.Now()
	}
	if time.Since(w.lastAttribution) > attributionInterval {
		// and what the orders say of what their customers like
		// (PLAZA_RECO_DESIGN RC42), whether or not the first went well (review
		// bea0966 B09…B23-4)
		w.runTask(ctx, "post_orders", taskSteps(a.AttributePostOrders, func(ctx context.Context) (int, error) {
			_, err := a.TasteOrders(ctx)
			return 0, err
		}))
		w.lastAttribution = time.Now()
	}
	// customer groups: rush reminders and starts, polls ending, scheduled sends (docs/CUSTOMER_GROUP_DESIGN.md §17.5)
	w.runTask(ctx, "hq_publish", a.RunHQSchedules)
	w.runTask(ctx, "group_clock", func(ctx context.Context) (int, error) {
		n, err := a.RunGroupPerkClock(ctx)
		if err != nil {
			return n, err
		}
		m, err := a.RunGroupSchedules(ctx)
		return n + m, err
	})
	w.runTask(ctx, "meetup_clock", a.RunMeetupClock)
	if time.Since(w.lastBatches) > aiBatchCheck {
		w.runTask(ctx, "ai_batch_poll", a.AIBatchPoll)
		w.lastBatches = time.Now()
	}
	if a.moveAtWork(ctx) {
		w.runTask(ctx, "move_files", a.MoveFilesStep)
	}
	if time.Since(w.lastSmalls) > smallInterval {
		w.lastSmalls = time.Now()
		w.runTask(ctx, "small_images", func(ctx context.Context) (int, error) {
			n, err := a.MakeSmallImages(ctx)
			if n > 0 { // there may be more
				w.lastSmalls = time.Time{}
			}
			return n, err
		})
	}
	if time.Since(w.lastDomains) > tripInterval {
		w.runTask(ctx, "check_domains", a.CheckDomains)
		w.lastDomains = time.Now()
	}
	if time.Since(w.lastRelays) > relayCheckInterval {
		w.runTask(ctx, "ai_relay_check", a.RelayCheck)
		w.lastRelays = time.Now()
	}
	if time.Since(w.lastOpenAlerts) > openAlertsInterval {
		w.runTask(ctx, "open_alerts", a.OpenAlertsCheck)
		w.lastOpenAlerts = time.Now()
	}
	if time.Since(w.lastThemeWatch) > themeWatchInterval {
		w.runTask(ctx, "theme_watch", a.ThemeWatch)
		w.lastThemeWatch = time.Now()
	}
	if time.Since(w.lastFollows) > followSweepInterval {
		w.runTask(ctx, "follow_sweep", a.FollowSweep)
		// beside it, as often: who has strangers waiting is told (strangers.go)
		w.runTask(ctx, "stranger_sweep", a.StrangerSweep)
		w.lastFollows = time.Now()
	}
	if time.Since(w.lastLevels) > levelDailyInterval {
		w.runTask(ctx, "level_daily", a.LevelDaily)
		w.lastLevels = time.Now()
	}
	if time.Since(w.lastSEO) > seoNotifyInterval {
		w.runTask(ctx, "seo_notify", a.SEONotify)
		w.lastSEO = time.Now()
	}
	if time.Since(w.lastNewsFetch) > newsFetchInterval {
		w.runTask(ctx, "news_fetch", a.NewsFetch)
		w.lastNewsFetch = time.Now()
	}
	if time.Since(w.lastNewsSweep) > newsSweepInterval {
		w.runTask(ctx, "news_sweep", a.NewsSweep)
		w.lastNewsSweep = time.Now()
	}
	if time.Since(w.lastNewsPush) > newsPushInterval {
		w.runTask(ctx, "news_push", a.NewsPush)
		w.lastNewsPush = time.Now()
	}
	if time.Since(w.lastFx) > fxCheckEvery {
		w.runTask(ctx, "fx_fetch", a.FxFetchDue)
		w.runTask(ctx, "fx_backfill", a.FxBackfillDue)
		w.lastFx = time.Now()
	}
	if time.Since(w.lastCleanup) > cleanupInterval {
		w.runTask(ctx, "cleanup", taskSteps(func(ctx context.Context) (int, error) { return 0, a.Cleanup(ctx) }, a.ClearMeetupAnswers))
		w.runTask(ctx, "opening_reminders", a.RemindPreparing)
		w.runTask(ctx, "new_stores", a.SweepNewStores)
		w.runTask(ctx, "assist_nightly", a.AssistNightly)
		// the night's learning, and Mondays the weekly check (docs/HELPER_GROW_DESIGN.md ZS78)
		w.runTask(ctx, "helper_learn", taskSteps(a.HelperLearnDue, a.HelperWeeklyDue))
		w.runTask(ctx, "membership_reminders", a.RemindMemberships)
		// "time for your next visit" (docs/BOOKING_DESIGN.md §11)
		w.runTask(ctx, "comeback_reminders", a.RemindComebacks)
		// class waitlists past the store's cut (docs/SERVICE_DESIGN.md §5.11)
		w.runTask(ctx, "class_waits", a.ExpireClassWaits)
		w.runTask(ctx, "hire_sweep", a.HireSweep)
		w.runTask(ctx, "market_sweep", a.MarketSweep)
		w.runTask(ctx, "house_sweep", a.HouseSweep)
		// cities whose middles are close merge by themselves (docs/PLAZA_RADIUS_DESIGN.md §5.3)
		w.runTask(ctx, "plaza_merge", a.AutoMergePlazas)
		// and the groups customers made whose time has come (docs/USER_GROUP_DESIGN.md §14.5)
		// and their group orders nobody placed in time (ZQ29)
		w.runTask(ctx, "group_brake", taskSteps(a.GroupBrake, a.OwnGroupSweep, a.GroupOrderSweep))
		w.runTask(ctx, "geo_city", taskSteps(a.MakeCityLists, a.MakeCityReports))
		w.runTask(ctx, "geo_check", a.GeoCheckDue)
		w.runTask(ctx, "parcel_clock", func(ctx context.Context) (int, error) { return 0, a.ParcelClock(ctx) })
		w.runTask(ctx, "parcel_receivers", func(ctx context.Context) (int, error) { return 0, a.forgetReceivers(ctx) })
		w.runTask(ctx, "training_clean", a.TrainingClean)
		w.runTask(ctx, "checklist_purge", a.PurgeChecklistPhotos)
		w.runTask(ctx, "vision_spent", a.PurgeVisionSpent)
		w.runTask(ctx, "request_remind", a.RemindRequests)
		w.runTask(ctx, "leave_grant", a.GrantLeave)
		// who has to learn which manual, and the reminders before the due (docs/TRAINING_DESIGN.md §16.3)
		w.runTask(ctx, "training_due", a.TrainingDueSweep)
		w.runTask(ctx, "rota_open_notice", a.RotaOpenNotice)
		w.runTask(ctx, "stock_daily", a.StockDaily)
		w.runTask(ctx, "stock_alerts", a.StockAlerts)
		// and the platforms' customers' numbers and doors, kept to deliver
		// their orders, hidden once those are 30 days over
		// (and the record of the ops keys: two years, their refs 90 days; what came
		// from a source whose licence ended put away; docs/OPS_API_DESIGN.md §13, YY94)
		w.runTask(ctx, "open_api_roll", taskSteps(func(ctx context.Context) (int, error) { return 0, a.RollOpenStats(ctx) }, a.MaskPushContacts,
			a.RollOpsActions, a.RollOpsSources))
		w.runTask(ctx, "open_key_remind", a.RemindOpenKeys)
		w.runTask(ctx, "yp_sweep", a.SweepYp)
		w.runTask(ctx, "ops_watch", a.RunOpsWatch)
		w.lastCleanup = time.Now()
	}
	if time.Since(w.lastParcelWatch) > parcelWatchInterval {
		w.runTask(ctx, "parcel_watch", a.NoteParcelStores)
		w.runTask(ctx, "parcel_track", a.TrackLastMiles)
		w.lastParcelWatch = time.Now()
	}
}

// tickPlaza is the lane of the plaza's own work over many posts: their heat,
// what they are about, which are alike, the pictures nobody uses. The first
// round after a start held back the posts due, the meetups and the group
// orders for more than a minute (docs/PLAZA_PERF_DESIGN.md PF7).
func (w *Worker) tickPlaza(ctx context.Context) {
	a := w.app
	if time.Since(w.lastHeat) > heatInterval {
		w.runTask(ctx, "post_heat", func(ctx context.Context) (int, error) { return w.heat.run(ctx, a) })
		w.lastHeat = time.Now()
	}
	if time.Since(w.lastPostTags) > postTagInterval {
		w.runTask(ctx, "post_tag", a.RunPostTags)
		w.lastPostTags = time.Now()
	}
	if time.Since(w.lastPostSimilar) > postSimilarInterval {
		w.runTask(ctx, "post_similar", a.RunPostSimilar)
		w.lastPostSimilar = time.Now()
	}
	if time.Since(w.lastHeatNight) > heatNightInterval {
		w.runTask(ctx, "heat_night", a.RunHeatNight)
		w.lastHeatNight = time.Now()
	}
	if time.Since(w.lastTagGrow) > tagGrowInterval {
		w.runTask(ctx, "tag_grow", a.RunTagGrow)
		w.lastTagGrow = time.Now()
	}
	if time.Since(w.lastPostDigest) > postDigestInterval {
		w.runTask(ctx, "post_digest", a.RunPostDigest)
		w.lastPostDigest = time.Now()
	}
	if time.Since(w.lastPostPictures) > postPicturesInterval {
		w.runTask(ctx, "post_pictures", a.PostPicturesClean)
		w.lastPostPictures = time.Now()
	}
}

// Stop removes the heartbeat row, so that a worker that was shut down on
// purpose does not show as lost.
func (w *Worker) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := w.app.DB.Exec(ctx, `DELETE FROM worker_instances WHERE instance=$1`, w.instance); err != nil {
		w.logf("worker: sign off: %v", err)
	}
}

// RunWorker loops until ctx is cancelled: the order timers and the heartbeat
// in one loop, the quick jobs (texts, pushes, alerts) in another, the
// housekeeping in a third, and the plaza's work, the money books, the kept
// numbers, the nightly checks, the long jobs and the media in their own.
func (a *App) RunWorker(ctx context.Context, logf func(string, ...any), embedded bool) {
	w := a.NewWorker(logf, embedded)
	defer w.Stop()
	var lanes sync.WaitGroup
	for _, tick := range []func(context.Context){w.tickJobs, w.tickSlow, w.tickPlaza, w.tickBooks, w.tickStored, w.tickNight, w.tickLong, w.tickMedia, w.tickVideo, w.tickOps} {
		lanes.Go(func() { loop(ctx, tick) })
	}
	lanes.Go(func() { w.runTelegram(ctx) })
	loop(ctx, w.tickOrders)
	lanes.Wait()
}

func loop(ctx context.Context, turn func(context.Context)) {
	tick := time.NewTicker(workerTick)
	defer tick.Stop()
	for {
		turn(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
