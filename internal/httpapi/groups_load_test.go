package httpapi_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// TestGroupLoad is the zeroth batch of the customer groups
// (docs/CUSTOMER_GROUP_DESIGN.md §17.6): three groups of 500 members, each
// member holding the group's stream open and fetching what is new on every
// hint, as the group page does; the store writes once a second into every
// group, then 100 at once; then 500 customers claim one coupon batch at the
// same moment. It measures how long a message takes to reach the members,
// whether any is missed, and how the database pool and locks hold up.
//
// It runs only when asked:
//
//	GROUP_LOAD_TEST=1 GROUP_LOAD_SECS=600 TEST_DATABASE_URL=… go test ./internal/httpapi -run TestGroupLoad -v -timeout 30m
//
// GROUP_LOAD_SECS is how long the steady part lasts (60 by default);
// GROUP_LOAD_FULL=1 has the members read the whole page on every hint, as
// the first version of the page did.
func TestGroupLoad(t *testing.T) {
	if os.Getenv("GROUP_LOAD_TEST") == "" {
		t.Skip("set GROUP_LOAD_TEST=1 to run the group load test")
	}
	const groups, members, burst = 3, 500, 100
	secs := 60
	if v, err := strconv.Atoi(os.Getenv("GROUP_LOAD_SECS")); err == nil && v > 0 {
		secs = v
	}
	ctx := context.Background()
	f := newFixture(t)
	owner := login(t, f.owner)
	var staff *app.User
	for _, v := range owner.cookies {
		if u, err := a.UserBySession(ctx, v); err == nil && u != nil {
			staff = u
		}
	}
	if staff == nil {
		t.Fatal("the owner's session")
	}

	// the store may write 200 a minute (the most the platform allows): 60
	// steady and the burst of 100 fit in one minute
	admin := adminClient(t)
	was := admin.want(200, "", "GET", "/admin/community/group-rules", nil)
	rules := map[string]any{}
	for k, v := range was {
		rules[k] = v
	}
	if r, ok := was["rules"].(map[string]any); ok {
		rules = map[string]any{}
		for k, v := range r {
			rules[k] = v
		}
	}
	saved := map[string]any{}
	for k, v := range rules {
		saved[k] = v
	}
	rules["staff_minute"] = 200
	admin.want(200, "", "PUT", "/admin/community/group-rules", rules)
	t.Cleanup(func() { admin.want(200, "", "PUT", "/admin/community/group-rules", saved) })

	// three groups, 500 members each, every member signed in
	gids := make([]int64, groups)
	for g := range gids {
		out := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/groups", f.branchID),
			map[string]any{"name": fmt.Sprintf("load %d", g), "slow_secs": 0, "speak": "all"})
		gids[g] = int64(out["id"].(float64))
	}
	type member struct {
		group  int
		cookie string
		id     int64
	}
	people := make([]member, 0, groups*members)
	base := time.Now().UnixNano() % 10000
	for g, gid := range gids {
		for i := range members {
			phone := fmt.Sprintf("+639%04d%05d", base, g*members+i)
			var id int64
			if err := a.DB.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1) RETURNING id`, phone).Scan(&id); err != nil {
				t.Fatal(err)
			}
			raw := make([]byte, 32)
			_, _ = rand.Read(raw)
			token := base64.RawURLEncoding.EncodeToString(raw)
			h := sha256.Sum256([]byte(token))
			if _, err := a.DB.Exec(ctx, `INSERT INTO customer_sessions (token_hash, phone, customer_id, expires_at) VALUES ($1,$2,$3,$4)`,
				h[:], phone, id, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			if _, err := a.DB.Exec(ctx, `INSERT INTO chat_group_members (group_id, customer_id, brand_id, source)
				SELECT $1, $2, brand_id, 'qr' FROM chat_groups WHERE id=$1`, gid, id); err != nil {
				t.Fatal(err)
			}
			people = append(people, member{group: g, cookie: token, id: id})
		}
		if _, err := a.DB.Exec(ctx, `UPDATE chat_groups SET members=$2 WHERE id=$1`, gid, members); err != nil {
			t.Fatal(err)
		}
	}

	// every member: the stream, and a fetch of what is new on each hint
	tr := &http.Transport{MaxIdleConns: 4000, MaxIdleConnsPerHost: 4000, IdleConnTimeout: time.Minute}
	hc := &http.Client{Transport: tr}
	type got struct {
		seq int64
		at  time.Time
	}
	received := make([][]got, len(people))
	var fetches, fetchErrs, ready atomic.Int64
	stop, done := make(chan struct{}), sync.WaitGroup{}
	streamCtx, cancelStreams := context.WithCancel(ctx)
	defer cancelStreams()
	for i, p := range people {
		done.Add(1)
		go func() {
			defer done.Done()
			gid := gids[p.group]
			req, _ := http.NewRequestWithContext(streamCtx, "GET", fmt.Sprintf("%s/api/v1/customer/groups/%d/events", server.URL, gid), nil)
			req.AddCookie(&http.Cookie{Name: "cs", Value: p.cookie})
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.%d.%d.%d", i/65536, i/256%256, i%256))
			resp, err := hc.Do(req)
			if err != nil || resp.StatusCode != 200 {
				fetchErrs.Add(1)
				return
			}
			defer resp.Body.Close()
			hint := make(chan struct{}, 1)
			go func() {
				sc := bufio.NewScanner(resp.Body)
				for sc.Scan() {
					switch sc.Text() {
					case "event: ready":
						ready.Add(1)
					case "event: refresh":
						select {
						case hint <- struct{}{}:
						default:
						}
					}
				}
			}()
			var last int64
			fetch := func() {
				for {
					url := fmt.Sprintf("%s/api/v1/customer/groups/%d?after=%d", server.URL, gid, last)
					if last > 0 && os.Getenv("GROUP_LOAD_FULL") == "" {
						url += "&news=1" // what the page fetches on a hint
					}
					req, _ := http.NewRequest("GET", url, nil)
					req.AddCookie(&http.Cookie{Name: "cs", Value: p.cookie})
					req.Header.Set("X-Requested-With", "test")
					resp, err := hc.Do(req)
					fetches.Add(1)
					if err != nil {
						fetchErrs.Add(1)
						return
					}
					var out struct {
						Messages []struct {
							Seq int64 `json:"seq"`
						} `json:"messages"`
					}
					err = json.NewDecoder(resp.Body).Decode(&out)
					resp.Body.Close()
					if err != nil || resp.StatusCode != 200 {
						fetchErrs.Add(1)
						return
					}
					now := time.Now()
					for _, m := range out.Messages {
						if m.Seq > last {
							received[i] = append(received[i], got{m.Seq, now})
							last = m.Seq
						}
					}
					if len(out.Messages) < 200 { // a full page: there is more
						return
					}
				}
			}
			fetch() // what is there before the test begins
			for {
				select {
				case <-hint:
					fetch()
				case <-stop:
					fetch() // anything a hint did not bring
					return
				}
			}
		}()
	}
	deadline := time.Now().Add(time.Minute)
	for ready.Load() < int64(len(people)) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if ready.Load() < int64(len(people)) {
		t.Fatalf("only %d of %d streams opened", ready.Load(), len(people))
	}
	for i := range received {
		received[i] = received[i][:0]
	}
	t.Logf("%d streams open in %d groups", ready.Load(), groups)

	// the store writes: once a second into each group, then 100 at once
	sent := make([]map[int64]time.Time, groups)
	var sendMu sync.Mutex
	var sendDur []time.Duration
	var sendErrs atomic.Int64
	say := func(g, n int) {
		t0 := time.Now()
		m, err := a.GroupStaffSend(ctx, f.branchID, staff, gids[g], app.GroupSendIn{Kind: "text", Body: fmt.Sprintf("load %d-%d", g, n),
			ClientID: fmt.Sprintf("load-%d-%d-%d", base, g, n)})
		if err != nil {
			sendErrs.Add(1)
			t.Logf("send %d-%d: %v", g, n, err)
			return
		}
		sendMu.Lock()
		sent[g][m.Seq] = t0
		sendDur = append(sendDur, time.Since(t0))
		sendMu.Unlock()
	}
	var peakConns, peakWaiting int64
	sample := func() {
		var conns, waiting int64
		_ = a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE wait_event_type = 'Lock')
			FROM pg_stat_activity WHERE datname = current_database()`).Scan(&conns, &waiting)
		peakConns, peakWaiting = max(peakConns, conns), max(peakWaiting, waiting)
	}
	var ms0 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	started := time.Now()
	var senders sync.WaitGroup
	for g := range groups {
		sent[g] = map[int64]time.Time{}
		senders.Add(1)
		go func() {
			defer senders.Done()
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for n := range secs {
				<-tick.C
				say(g, n)
			}
		}()
	}
	sampling := time.NewTicker(time.Second)
	go func() {
		for range sampling.C {
			sample()
		}
	}()
	senders.Wait()
	steady := len(sendDur)
	for g := range groups {
		senders.Add(1)
		go func() {
			defer senders.Done()
			for n := range burst {
				say(g, secs+n)
			}
		}()
	}
	senders.Wait()
	time.Sleep(3 * time.Second)
	sampling.Stop()
	var ms1 runtime.MemStats
	runtime.ReadMemStats(&ms1)
	goroutines := runtime.NumGoroutine()
	close(stop)
	done.Wait()
	cancelStreams()

	// how long each message took to reach each member, and what was missed
	var lat []time.Duration
	missed, late := 0, 0
	for i, p := range people {
		have := map[int64]bool{}
		for _, r := range received[i] {
			have[r.seq] = true
			if t0, ok := sent[p.group][r.seq]; ok {
				lat = append(lat, r.at.Sub(t0))
			}
		}
		for seq := range sent[p.group] {
			if !have[seq] {
				missed++
			}
		}
	}
	slices.Sort(lat)
	pct := func(xs []time.Duration, p float64) time.Duration {
		if len(xs) == 0 {
			return 0
		}
		return xs[min(len(xs)-1, int(float64(len(xs))*p))]
	}
	for _, d := range lat {
		if d > time.Second {
			late++
		}
	}
	slices.Sort(sendDur)
	st := a.DB.Stat()
	t.Logf("sent %d steady + %d burst in %s; send p50 %s p95 %s max %s; send errors %d",
		steady, len(sendDur)-steady, time.Since(started).Round(time.Second), pct(sendDur, .5), pct(sendDur, .95), pct(sendDur, 1), sendErrs.Load())
	t.Logf("delivered %d: p50 %s p95 %s p99 %s max %s; over 1s %.2f%%; missed %d; fetches %d, fetch errors %d",
		len(lat), pct(lat, .5), pct(lat, .95), pct(lat, .99), pct(lat, 1), 100*float64(late)/float64(max(1, len(lat))), missed, fetches.Load(), fetchErrs.Load())
	t.Logf("process: heap %d MB → %d MB, %d goroutines (clients included); database: peak %d connections, peak %d waiting on locks; pool %d/%d, %d acquires waited",
		ms0.HeapInuse>>20, ms1.HeapInuse>>20, goroutines, peakConns, peakWaiting, st.TotalConns(), st.MaxConns(), st.EmptyAcquireCount())
	if missed > 0 || sendErrs.Load() > 0 {
		t.Errorf("%d deliveries missed, %d sends failed", missed, sendErrs.Load())
	}
	if p95 := pct(lat, .95); p95 > time.Second {
		t.Logf("NOTE: p95 %s is over the 1s target of §17.6", p95)
	}

	// 500 customers claim one batch of 300 at the same moment
	quota, one := 300, 1
	batch, err := a.SaveStoreBatch(ctx, f.branchID, 0, app.CouponBatchInput{Name: "load", Kind: app.CouponStoreThreshold,
		Value: 1000, Threshold: 5000, ValidDays: 7, TotalQuota: &quota, PerCustomer: &one, Source: "claim"}, app.Actor{Type: "staff", ID: staff.ID})
	if err != nil {
		t.Fatal(err)
	}
	var wins, gone, other atomic.Int64
	claimDur := make([]time.Duration, 500)
	gate := make(chan struct{})
	var claims sync.WaitGroup
	peakWaiting = 0
	sampling = time.NewTicker(20 * time.Millisecond)
	go func() {
		for range sampling.C {
			sample()
		}
	}()
	for i := range 500 {
		p := people[i]
		claims.Add(1)
		go func() {
			defer claims.Done()
			req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/v1/stores/%s/coupons/%d/claim", server.URL, f.slug, batch), nil)
			req.AddCookie(&http.Cookie{Name: "cs", Value: p.cookie})
			req.Header.Set("X-Requested-With", "test")
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.%d.%d.%d", 100+i/65536, i/256%256, i%256))
			<-gate
			t0 := time.Now()
			resp, err := hc.Do(req)
			claimDur[i] = time.Since(t0)
			if err != nil {
				other.Add(1)
				return
			}
			resp.Body.Close()
			switch resp.StatusCode {
			case 200:
				wins.Add(1)
			case 409:
				gone.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	t0 := time.Now()
	close(gate)
	claims.Wait()
	sampling.Stop()
	all := time.Since(t0)
	slices.Sort(claimDur)
	var issued int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE batch_id=$1`, batch).Scan(&issued); err != nil {
		t.Fatal(err)
	}
	t.Logf("claims: %d got one, %d too late, %d other in %s; each p50 %s p95 %s max %s; %d issued; peak %d waiting on locks",
		wins.Load(), gone.Load(), other.Load(), all.Round(time.Millisecond), pct(claimDur, .5), pct(claimDur, .95), pct(claimDur, 1), issued, peakWaiting)
	if wins.Load() != int64(quota) || issued != quota || other.Load() != 0 {
		t.Errorf("a batch of %d: %d claims won, %d issued, %d failed otherwise", quota, wins.Load(), issued, other.Load())
	}
}
