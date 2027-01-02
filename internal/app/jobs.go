package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	jobLease       = 60 * time.Second
	jobMaxAttempts = 5
	// A long job (a menu translation can take minutes) renews its lease this
	// often, so that no other worker takes it for abandoned and runs it again.
	jobRenew = 20 * time.Second
	// One turn of the job loop stops after this many jobs or this long and
	// lets the next turn carry on, so that the turn's outcome gets recorded.
	jobBatch     = 50
	jobBatchTime = 30 * time.Second
)

func (a *App) jobLease() time.Duration {
	if a.JobLease > 0 {
		return a.JobLease
	}
	return jobLease
}

// keepLease renews a job's lease until stop is called. A renewal that finds
// the lease gone (another worker has the job) cancels the job's context.
func (a *App) keepLease(ctx context.Context, j *claimedJob, every time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			tag, err := a.DB.Exec(ctx, `UPDATE jobs SET locked_until = now() + make_interval(secs => $3)
				WHERE id=$1 AND lease_token::text=$2 AND status='pending'`, j.ID, j.Token, a.jobLease().Seconds())
			if err == nil && tag.RowsAffected() == 0 {
				cancel()
				return
			}
		}
	}()
	return ctx, func() { cancel(); <-done }
}

type smsJob struct {
	Phone   string `json:"phone"`
	Message string `json:"message"`
}

func enqueue(ctx context.Context, tx pgx.Tx, kind string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO jobs (kind, payload) VALUES ($1, $2)`, kind, b)
	return err
}

// notifyCustomer leaves a message in the customer's message box and, when the
// branch has customer notifications switched on, enqueues a status SMS in the
// language the customer ordered in (docs/I18N_DESIGN.md §10). The message is
// only sent if the business change commits.
func (a *App) notifyCustomer(ctx context.Context, tx pgx.Tx, orderID int64, event string) error {
	return a.notifyCustomerWith(ctx, tx, orderID, event, nil)
}

// orderNews is what a message about an order says besides its store and
// number.
type orderNews struct {
	// Fields are the order's details that changed (details_changed,
	// docs/ORDER_EDIT_DESIGN.md §5.3): named in the reader's language, never
	// with their values, which may have gone to the wrong person.
	Fields []string
	// Money is what the order costs now when a new place moved the delivery
	// fee (docs/ORDER_EDIT_DESIGN.md §6).
	Money *orderNewsMoney
	// Amount is what the order comes to before and after a discount given
	// after the rider set off (docs/CASH_CHANGE_DESIGN.md §4.3).
	Amount *orderNewsAmount
	// Reason is why the store said no to the customer's request, or why it
	// ended (docs/ORDER_EDIT_DESIGN.md §7): one of RejectReasons, timeout
	// or picked_up; ReasonNote says "other" in a word.
	Reason, ReasonNote string
	// Args fill the {words} of the message itself: name, value (the
	// minutes the rider waits at the door, n; why a delivery failed, code,
	// said in the reader's language as why; docs/DELIVERY_FAIL_DESIGN.md §4.2).
	Args []string
	// Only is "text" for the text alone and "app" for all but the text, where
	// the one goes out before the other; empty: both.
	Only string
}

// newsArgs are news.Args for a text in lang: a failed delivery's code is
// said as why.
func (a *App) newsArgs(ctx context.Context, q Querier, lang string, news *orderNews) []string {
	if news == nil {
		return nil
	}
	out := []string{}
	for i := 0; i+1 < len(news.Args); i += 2 {
		if news.Args[i] == "code" {
			out = append(out, "why", a.sysTextIn(ctx, q, lang, "sys.order.fail_code."+news.Args[i+1]))
			continue
		}
		// what happened to the rider on the way (docs/RIDER_SWAP_DESIGN.md §4.6)
		if news.Args[i] == "trouble" {
			out = append(out, "why", a.sysTextIn(ctx, q, lang, "sys.order.trouble."+news.Args[i+1]))
			continue
		}
		out = append(out, news.Args[i], news.Args[i+1])
	}
	return out
}

// reasonText is why a request was turned down or ended, in lang.
func (a *App) reasonText(ctx context.Context, q Querier, lang string, news *orderNews) string {
	if news.Reason == "other" {
		return news.ReasonNote
	}
	return a.sysTextIn(ctx, q, lang, "sys.order.change_reason."+news.Reason)
}

// orderNewsMoney is a delivery fee before and after and the amount to pay.
type orderNewsMoney struct {
	FeeFrom, FeeTo, Total int64
	Currency              string
}

type orderNewsAmount struct {
	From, To int64
	Currency string
}

// fieldNames are the names of an order's fields in lang, as a list.
func (a *App) fieldNames(ctx context.Context, q Querier, lang string, fields []string) string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = a.sysTextIn(ctx, q, lang, "sys.order.field."+f)
	}
	sep := ", "
	switch lang {
	case "zh", "zh-Hant", "ja":
		sep = "、"
	case "ar":
		sep = "، "
	}
	return strings.Join(names, sep)
}

// notifyCustomerWith is notifyCustomer with what the message says besides.
func (a *App) notifyCustomerWith(ctx context.Context, tx pgx.Tx, orderID int64, event string, news *orderNews) error {
	key := "sys.order." + event
	if _, ok := sysTexts[key]; !ok {
		return nil
	}
	// what is given back is a friend's who paid it: they hear of it too
	// (docs/PAY_FOR_ME_DESIGN.md DF12)
	if payerNews(event) {
		if err := a.payerTold(ctx, tx, orderID, "pay_ask_back"); err != nil {
			return err
		}
	}
	var enabled bool
	var branchID int64
	var store, phone, publicNo, pickupCode, lang string
	var nonce []byte
	var customerID *int64
	if err := tx.QueryRow(ctx, `SELECT b.id, b.notify_sms, b.name, o.customer_phone, o.public_no, COALESCE('#' || o.day_seq::text, ''), o.token_nonce,
		o.customer_id, o.customer_lang FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).
		Scan(&branchID, &enabled, &store, &phone, &publicNo, &pickupCode, &nonce, &customerID, &lang); err != nil {
		return err
	}
	// a parcel at its pickup point is taken with the shipment's code
	if event == "parcel_at_point" {
		if err := tx.QueryRow(ctx, `SELECT pickup_code FROM parcel_shipments WHERE order_id=$1`, orderID).Scan(&pickupCode); err != nil {
			return err
		}
	}
	// a booking's news says when it is (docs/ORDER_KIND_DESIGN.md §5.2)
	when := ""
	if strings.HasPrefix(event, "svc_") {
		var at *time.Time
		var tz string
		if err := tx.QueryRow(ctx, `SELECT o.starts_at, b.timezone FROM orders o JOIN branches b ON b.id = o.branch_id
			WHERE o.id=$1`, orderID).Scan(&at, &tz); err != nil {
			return err
		}
		if at != nil {
			loc, err := time.LoadLocation(tz)
			if err != nil {
				loc = time.UTC
			}
			when = at.In(loc).Format("2006-01-02 15:04")
		}
	}
	// The customer's message box gets every update, whether or not the store texts.
	if customerID != nil && (news == nil || news.Only != "text") {
		m := Message{Kind: "order", Title: sysTexts[key]["zh"], TitleEn: sysTexts[key]["en"], Body: store + " · " + publicNo,
			Link: "/o/" + a.orderToken(nonce), Key: "order." + event, Args: map[string]string{"store": store, "no": publicNo}}
		m.BodyEn = m.Body
		if news != nil && len(news.Args) > 0 {
			m.Title = a.sysTextIn(ctx, tx, "zh", key, a.newsArgs(ctx, tx, "zh", news)...)
			m.TitleEn = a.sysTextIn(ctx, tx, "en", key, a.newsArgs(ctx, tx, "en", news)...)
			for i := 0; i+1 < len(news.Args); i += 2 {
				m.Args[news.Args[i]] = news.Args[i+1]
			}
		}
		if event == "ready_for_pickup" {
			m.Body, m.BodyEn = m.Body+" · 取餐号 "+pickupCode, m.BodyEn+" · pickup code "+pickupCode
			m.Args["code"] = pickupCode
		}
		if event == "parcel_at_point" {
			m.Body, m.BodyEn = m.Body+" · 取件码 "+pickupCode, m.BodyEn+" · pickup code "+pickupCode
			m.Args["code"] = pickupCode
		}
		if when != "" {
			m.Body, m.BodyEn = m.Body+" · "+when, m.BodyEn+" · "+when
			m.Args["time"] = when
		}
		if news != nil && len(news.Fields) > 0 {
			m.Body += " · " + a.fieldNames(ctx, tx, "zh", news.Fields)
			m.BodyEn += " · " + a.fieldNames(ctx, tx, "en", news.Fields)
			m.Args["fields"] = strings.Join(news.Fields, ",")
		}
		if news != nil && news.Money != nil {
			from, to, total := fmtMoney(news.Money.FeeFrom, news.Money.Currency), fmtMoney(news.Money.FeeTo, news.Money.Currency),
				fmtMoney(news.Money.Total, news.Money.Currency)
			m.Body += " · " + a.sysTextIn(ctx, tx, "zh", "sys.order.fee_changed", "from", from, "to", to, "total", total)
			m.BodyEn += " · " + a.sysTextIn(ctx, tx, "en", "sys.order.fee_changed", "from", from, "to", to, "total", total)
			m.Args["fee_from"], m.Args["fee_to"], m.Args["total"] = from, to, total
		}
		if news != nil && news.Amount != nil {
			from, to := fmtMoney(news.Amount.From, news.Amount.Currency), fmtMoney(news.Amount.To, news.Amount.Currency)
			m.Body += " · " + a.sysTextIn(ctx, tx, "zh", "sys.order.total_changed", "from", from, "to", to)
			m.BodyEn += " · " + a.sysTextIn(ctx, tx, "en", "sys.order.total_changed", "from", from, "to", to)
			m.Args["from"], m.Args["to"] = from, to
		}
		if news != nil && news.Reason != "" {
			m.Body += " · " + a.reasonText(ctx, tx, "zh", news)
			m.BodyEn += " · " + a.reasonText(ctx, tx, "en", news)
			m.Args["reason"], m.Args["note"] = news.Reason, news.ReasonNote
		}
		if err := tell(ctx, tx, *customerID, m); err != nil {
			return err
		}
		// the rider at the door, a delivery that failed: the phone is told at
		// once (docs/DELIVERY_FAIL_DESIGN.md §4.2, Q4)
		if slices.Contains(orderPushEvents, event) {
			var args []string
			if news != nil {
				args = news.Args
			}
			if err := enqueue(ctx, tx, "order_push", orderPushJob{CustomerID: *customerID, Event: event, Args: args,
				Body: store + " · " + publicNo, URL: m.Link}); err != nil {
				return err
			}
		}
		// parcel news reaches the phone once for a burst (parcel_push.go)
		if strings.HasPrefix(event, "parcel_") {
			if err := parcelPushLater(ctx, tx, *customerID); err != nil {
				return err
			}
		}
	}
	// a new amount after the rider set off is no text of its own (docs/CASH_CHANGE_DESIGN.md §4.3)
	if !enabled || event == "amount_changed" || news != nil && news.Only == "app" {
		return nil
	}
	// a new store's texts stop at its daily cap (docs/MERCHANT_SIGNUP_DESIGN.md §8.2)
	if ok, err := storeTextOK(ctx, tx, branchID); err != nil || !ok {
		return err
	}
	if names, err := storeNames(ctx, tx, lang, []int64{branchID}); err == nil && names[branchID] != "" {
		store = names[branchID]
	}
	msg := a.sysTextIn(ctx, tx, lang, "sys.sms.order", "store", store, "no", publicNo, "status",
		a.sysTextIn(ctx, tx, lang, key, a.newsArgs(ctx, tx, lang, news)...))
	if event == "ready_for_pickup" {
		msg += " " + a.sysTextIn(ctx, tx, lang, "sys.sms.pickup", "code", pickupCode)
	}
	if event == "parcel_at_point" {
		msg += " " + a.sysTextIn(ctx, tx, lang, "sys.sms.parcel_code", "code", pickupCode)
	}
	if when != "" {
		msg += " " + when
	}
	if news != nil && len(news.Fields) > 0 {
		msg += " " + a.sysTextIn(ctx, tx, lang, "sys.sms.order_changed", "fields", a.fieldNames(ctx, tx, lang, news.Fields))
	}
	if news != nil && news.Money != nil {
		msg += " " + a.sysTextIn(ctx, tx, lang, "sys.order.fee_changed", "from", fmtMoney(news.Money.FeeFrom, news.Money.Currency),
			"to", fmtMoney(news.Money.FeeTo, news.Money.Currency), "total", fmtMoney(news.Money.Total, news.Money.Currency))
	}
	if news != nil && news.Reason != "" {
		msg += " " + a.reasonText(ctx, tx, lang, news)
	}
	if a.PublicBaseURL != "" {
		msg += " " + strings.TrimRight(a.PublicBaseURL, "/") + "/o/" + a.orderToken(nonce)
	}
	return enqueue(ctx, tx, "sms", smsJob{Phone: phone, Message: msg})
}

type claimedJob struct {
	ID       int64
	Kind     string
	Payload  []byte
	Attempts int
	Token    string
}

// longJobs are the kinds that may take minutes (reading a price-list image,
// translating a menu, the assistant's learning and reports). They run in a
// lane of their own, so that texts, pushes, chat alerts and the assistant's
// replies to customers never wait behind them (codex review 979ad91, M12).
var longJobs = []string{"menu_import", "menu_image_read", "translate_menu", "translate_platform",
	"assist_learn", "assist_kb_compress", "assist_weekly", "assist_debug_batch", "geo_check"}

// claimJob leases one due job of its lane (long or not) in a short
// transaction. SKIP LOCKED lets several workers pull different jobs; the lease
// token guards completion so that a worker whose lease expired cannot finish
// a job another worker re-claimed.
func (a *App) claimJob(ctx context.Context, lane string) (*claimedJob, error) {
	var j claimedJob
	// the quick lane takes every kind the other lanes do not
	kinds, in := slices.Concat(longJobs, mediaJobs, videoJobs), false
	switch lane {
	case laneLong:
		kinds, in = longJobs, true
	case laneMedia:
		kinds, in = mediaJobs, true
	case laneVideo:
		kinds, in = videoJobs, true
	}
	err := a.DB.QueryRow(ctx, `UPDATE jobs SET attempts = attempts + 1, lease_token = gen_random_uuid(),
		locked_until = now() + make_interval(secs => $1)
		WHERE id = (SELECT id FROM jobs WHERE status='pending' AND run_at <= now()
			AND (locked_until IS NULL OR locked_until < now()) AND (kind = ANY($3)) = $2
			ORDER BY kind = '`+smallJob+`', payload->>'chat' IS NULL, payload->>'ops' IS NOT NULL, run_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, payload, attempts, lease_token::text`, a.jobLease().Seconds(), in, kinds).
		Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempts, &j.Token)
	if isNoRows(err) {
		return nil, nil
	}
	return &j, err
}

// jobTryKey carries which try of its job a run is.
type jobTryKey struct{}

// lastJobTry says the job is run for the last time: a failure now is final,
// so what it promised (a "being made" mark) is taken back.
func lastJobTry(ctx context.Context) bool {
	n, _ := ctx.Value(jobTryKey{}).(int)
	return n >= jobMaxAttempts
}

func (a *App) runJob(ctx context.Context, j *claimedJob) error {
	ctx = context.WithValue(ctx, jobTryKey{}, j.Attempts)
	switch j.Kind {
	case "sms":
		var p smsJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		return a.smsSender().Send(ctx, p.Phone, p.Message)
	case "push":
		var p pushJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.sendPush(ctx, p)
	case "email":
		var p mailJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.sendMail(ctx, p)
	case "card_send":
		var p cardSendJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runCardSend(ctx, p)
	case "community_review":
		var p communityReviewJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runCommunityReview(ctx, p)
	case "deal_alert":
		var p dealAlertJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runDealAlert(ctx, p)
	case "hire_new":
		var p hireNewJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runHireNew(ctx, p)
	case "fx_tell":
		return a.fxTellRun(ctx, j.Payload)
	case "community_store_note":
		var p storeNoteJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runStoreNote(ctx, p)
	case "run_place_push":
		var p runPlacePushJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runRunPlacePush(ctx, p)
	case "order_push":
		var p orderPushJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runOrderPush(ctx, p)
	case "parcel_push":
		var p parcelPushJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runParcelPush(ctx, p)
	case "chat_alert":
		var p chatAlertJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runChatAlert(ctx, p)
	case "group_alert":
		var p groupAlertJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runGroupAlert(ctx, p)
	case "rider_chat_alert":
		var p riderChatAlertJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runRiderChatAlert(ctx, p)
	case "chat_tr":
		var p chatTrJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runChatTr(ctx, p)
	case "telegram_alert", "telegram_tr", "telegram_delete":
		var p teleJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		switch j.Kind {
		case "telegram_alert":
			return a.runTelegramAlert(ctx, p)
		case "telegram_tr":
			return a.runTelegramTr(ctx, p)
		}
		return a.runTelegramDelete(ctx, p)
	case "rider_chat_tr":
		var p riderChatTrJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runRiderChatTr(ctx, p)
	case "support_alert":
		var p supportAlertJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runSupportAlert(ctx, p)
	case "assist_reply", "assist_summary", "assist_alert", "assist_idle":
		var p assistJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		var err error
		switch j.Kind {
		case "assist_reply":
			err = a.runAssistReply(ctx, p)
		case "assist_summary":
			err = a.runAssistSummary(ctx, p)
		case "assist_alert":
			err = a.runAssistAlert(ctx, p)
		default:
			err = a.runAssistIdle(ctx, p)
		}
		if errors.Is(err, errAssistSend) {
			return nil // the staff have it instead
		}
		return err
	case "assist_learn":
		var p assistJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runAssistLearn(ctx, p)
	case "assist_memory", "assist_waiting", "assist_forget":
		var p assistJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		switch j.Kind {
		case "assist_waiting":
			return a.runAssistWaiting(ctx, p)
		case "assist_forget":
			return a.runAssistForget(ctx, p)
		}
		return a.runAssistMemory(ctx, p)
	case "assist_kb_compress":
		var p kbCompressJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runKBCompress(ctx, p)
	case "svc_remind":
		return a.runRemind(ctx, j.Payload)
	case "geo_check":
		var p geoCheckJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runGeoCheck(ctx, p)
	case "assist_weekly":
		var p weeklyJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runAssistWeekly(ctx, p)
	case "assist_debug_batch":
		var p debugBatchJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runDebugBatch(ctx, p)
	case "menu_import":
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.parseMenuImport(ctx, p.ID)
	case "menu_image_read":
		a.freshSettings(ctx)
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
		defer cancel()
		return a.readImportImage(ctx, p.ID)
	case "translate_menu":
		a.freshSettings(ctx)
		var p translateJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		return a.TranslateMenu(ctx, p.BranchID, p.Force)
	case "training_video", "training_pdf":
		var p trainingFileJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		if j.Kind == "training_pdf" {
			return a.runTrainingPDF(ctx, p)
		}
		return a.runTrainingVideo(ctx, p)
	case "video_join", "video_render", "video_check", "video_send":
		var p videoJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		switch j.Kind {
		case "video_check":
			return a.runVideoCheck(ctx, p.Video)
		case "video_send":
			return a.runVideoSend(ctx, p.Video)
		}
		return a.runVideoMake(ctx, p.Video, j.Kind == "video_render")
	case "video_full":
		var p videoFullJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runVideoFull(ctx, p)
	case smallJob:
		var p videoJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return a.runVideoSmall(ctx, p.Video)
	case "translate_platform":
		a.freshSettings(ctx)
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		return a.TranslatePlatform(ctx, false)
	default:
		return fmt.Errorf("unknown job kind %q", j.Kind)
	}
}

// RunJobs processes due jobs of every lane until none are left. External
// calls happen outside any database transaction.
func (a *App) RunJobs(ctx context.Context) error {
	for {
		n, err := a.runJobs(ctx)
		if err != nil {
			return err
		}
		m, err := a.runLongJobs(ctx)
		if err != nil {
			return err
		}
		k, err := a.runMediaJobs(ctx)
		if err != nil {
			return err
		}
		v, err := a.runVideoJobs(ctx)
		if err != nil || n+m+k+v == 0 {
			return err
		}
	}
}

// The lanes of jobs: quick ones, long ones (longJobs), the training videos
// and documents and the posts' videos that are converted (mediaJobs), which
// take minutes of the media container each, and the posts' videos that are
// joined and looked at (videoJobs), which take seconds.
const (
	laneQuick = "quick"
	laneLong  = "long"
	laneMedia = "media"
	laneVideo = "video"
)

// runJobs runs a turn of the quick lane and reports how many jobs it ran.
func (a *App) runJobs(ctx context.Context) (int, error) { return a.runLane(ctx, laneQuick) }

// runLongJobs runs a turn of the lane of long jobs.
func (a *App) runLongJobs(ctx context.Context) (int, error) { return a.runLane(ctx, laneLong) }

// runMediaJobs runs a turn of the lane of what is converted (mediaJobs).
func (a *App) runMediaJobs(ctx context.Context) (int, error) { return a.runLane(ctx, laneMedia) }

func (a *App) runLane(ctx context.Context, lane string) (int, error) {
	n := 0
	start := time.Now()
	for ctx.Err() == nil && n < jobBatch && time.Since(start) < jobBatchTime {
		j, err := a.claimJob(ctx, lane)
		if err != nil {
			return n, err
		}
		if j == nil {
			return n, nil
		}
		n++
		renew := a.JobRenewEvery
		if renew == 0 {
			renew = jobRenew
		}
		jctx, stop := a.keepLease(ctx, j, renew)
		runErr := a.runJob(jctx, j)
		stop()
		switch {
		case runErr == nil:
			_, err = a.DB.Exec(ctx, `UPDATE jobs SET status='done', finished_at=now(), locked_until=NULL, last_error=''
				WHERE id=$1 AND lease_token::text=$2`, j.ID, j.Token)
		case j.Attempts >= jobMaxAttempts:
			err = a.inTx(ctx, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE jobs SET status='failed', finished_at=now(), locked_until=NULL, last_error=$3
					WHERE id=$1 AND lease_token::text=$2`, j.ID, j.Token, runErr.Error())
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				return videoJobOver(ctx, tx, j, runErr)
			})
		default:
			// Exponential backoff: 30s, 60s, 120s, 240s.
			delay := 30 * time.Second << (j.Attempts - 1)
			_, err = a.DB.Exec(ctx, `UPDATE jobs SET locked_until=NULL, last_error=$3,
				run_at = now() + make_interval(secs => $4) WHERE id=$1 AND lease_token::text=$2`,
				j.ID, j.Token, runErr.Error(), delay.Seconds())
		}
		if err != nil {
			return n, err
		}
	}
	return n, ctx.Err()
}
