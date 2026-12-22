package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // the report's screenshots
	"io"
	"log"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	xdraw "golang.org/x/image/draw"
)

// The platform's side of the store page's templates (docs/STORE_THEME_DESIGN.md
// §8.5, §8.6, §10; how it was built, §17.11): a template's code comes with
// the build, but no store may use it until the platform has looked at it,
// had a few stores try it and listed it. Each build carries one copy of
// each template, so a version is never kept beside the next: blocking a
// template sends the stores using it back to classic.

// Theme states (themes.state).
const (
	ThemeNew     = "new"     // in the build, open to no store yet
	ThemeTrial   = "trial"   // open to the stores trying it
	ThemeListed  = "listed"  // open to every store
	ThemeBlocked = "blocked" // open to none
)

// ThemeTrialDays is the week a trial's numbers are read over (§8.6).
const ThemeTrialDays = 7

// ThemeReviewChecks are what the reviewer looks at that no machine can
// (§8.2): keyboard and screen readers, privacy, original, not misleading,
// the words, the name and the screenshot.
var ThemeReviewChecks = []string{"MB10", "MB13", "MB21", "MB22", "MB23", "MB24"}

// themeFallback is the template every other falls back on: always open.
func themeFallback() string { return Themes[0].Key }

func isDevTheme(key string) bool {
	return slices.ContainsFunc(DevThemes, func(d ThemeDef) bool { return d.Key == key })
}

// SyncThemes records the templates this build carries and their versions
// (§11: like a migration, when the server starts). A template it has not
// seen before waits for review; a new version of one already listed is open
// at once (the build has no other copy) and waits to be looked over.
func (a *App) SyncThemes(ctx context.Context) error {
	for _, d := range Themes {
		manifest, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err := a.DB.Exec(ctx, `INSERT INTO themes (key) VALUES ($1) ON CONFLICT (key) DO NOTHING`, d.Key); err != nil {
			return err
		}
		if _, err := a.DB.Exec(ctx, `INSERT INTO theme_versions (theme, version, manifest) VALUES ($1,$2,$3)
			ON CONFLICT (theme, version) DO UPDATE SET manifest = EXCLUDED.manifest`, d.Key, d.Version, manifest); err != nil {
			return err
		}
	}
	return nil
}

// themeOpen says whether a store may show and pick a template: classic
// always; one still being made on a THEME_DEV server; another when listed,
// or on trial at this store.
func themeOpen(ctx context.Context, q Querier, branchID int64, key string) (bool, error) {
	if key == themeFallback() {
		return true, nil
	}
	if isDevTheme(key) {
		return themeDev.Load(), nil
	}
	var open bool
	err := q.QueryRow(ctx, `SELECT state = 'listed' OR (state = 'trial'
			AND EXISTS (SELECT 1 FROM theme_trials WHERE theme = $1 AND branch_id = $2))
		FROM themes WHERE key = $1`, key, branchID).Scan(&open)
	if isNoRows(err) {
		return false, nil
	}
	return open, err
}

// needThemeOpen refuses a template the platform has not opened to the store.
func needThemeOpen(ctx context.Context, q Querier, branchID int64, key string) error {
	open, err := themeOpen(ctx, q, branchID, key)
	if err != nil {
		return err
	}
	if !open {
		return Err(http.StatusConflict, "THEME_CLOSED", "the platform has not opened this template to this store")
	}
	return nil
}

// openLook is the look a guest sees: a template the platform has closed to
// the store (blocked, its trial ended) shows the default instead.
func openLook(ctx context.Context, q Querier, branchID int64, l ThemeLook, channel string) (ThemeLook, error) {
	open, err := themeOpen(ctx, q, branchID, l.Theme)
	if err != nil {
		return l, err
	}
	if !open {
		return DefaultLook(channel), nil
	}
	return l, nil
}

// themeTrials are the templates on trial at a store (the market marks them).
func themeTrials(ctx context.Context, q Querier, branchID int64) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT tt.theme FROM theme_trials tt JOIN themes t ON t.key = tt.theme
		WHERE tt.branch_id = $1 AND t.state = 'trial'`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// ---- the platform's list ----

// AdminThemeRow is a template as the platform's list shows it (§10).
type AdminThemeRow struct {
	Key string `json:"key"`
	// Version is the build's; ListedVersion the last one passed while listed
	Version       string     `json:"version"`
	State         string     `json:"state"` // new, trial, listed, blocked; dev: still being made
	ListedVersion string     `json:"listed_version"`
	ListedAt      *time.Time `json:"listed_at"`
	BlockedReason string     `json:"blocked_reason,omitempty"`
	// BlockedAuto: blocked by the watch (more than 1% of its opens broke)
	BlockedAuto bool `json:"blocked_auto,omitempty"`
	// Review of the build's version: waiting, passed, returned
	Review string `json:"review"`
	// Report: the automatic checks' outcome uploaded for that version (nil: none yet)
	Report *bool `json:"report"`
	// Stores showing it on any channel, and the ones trying it
	Stores int  `json:"stores"`
	Trials int  `json:"trials"`
	Dev    bool `json:"dev,omitempty"`
	// Week: its numbers over the last 7 days, all versions (§9)
	Week ThemeNumbers `json:"week"`
}

// AdminThemes are the templates of the build, and the ones still being made.
func (a *App) AdminThemes(ctx context.Context) ([]AdminThemeRow, error) {
	used, err := themeUse(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	weeks, err := themeWeeks(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := []AdminThemeRow{}
	for _, d := range Themes {
		r, err := adminThemeRow(ctx, a.DB, d)
		if err != nil {
			return nil, err
		}
		r.Stores, r.Week = used[d.Key], weeks[d.Key]
		out = append(out, *r)
	}
	for _, d := range DevThemes {
		out = append(out, AdminThemeRow{Key: d.Key, Version: d.Version, State: "dev", Review: "waiting", Dev: true, Stores: used[d.Key], Week: weeks[d.Key]})
	}
	return out, nil
}

func adminThemeRow(ctx context.Context, q Querier, d ThemeDef) (*AdminThemeRow, error) {
	r := AdminThemeRow{Key: d.Key, Version: d.Version, State: ThemeNew, Review: "waiting"}
	var pass *bool
	err := q.QueryRow(ctx, `SELECT t.state, t.listed_version, t.listed_at, t.blocked_reason, t.blocked_auto,
			coalesce(v.review, 'waiting'), (v.report->>'pass')::boolean,
			(SELECT count(*) FROM theme_trials tt WHERE tt.theme = t.key)
		FROM themes t LEFT JOIN theme_versions v ON v.theme = t.key AND v.version = $2
		WHERE t.key = $1`, d.Key, d.Version).Scan(&r.State, &r.ListedVersion, &r.ListedAt, &r.BlockedReason, &r.BlockedAuto, &r.Review, &pass, &r.Trials)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	r.Report = pass
	return &r, nil
}

// themeUse counts the open stores showing each template on any channel
// (published; a store counts once). Classic is what a channel shows with
// nothing published, so it counts every store not showing other templates
// on all its channels.
func themeUse(ctx context.Context, q Querier) (map[string]int, error) {
	rows, err := q.Query(ctx, `SELECT st.published->>'theme', count(DISTINCT st.branch_id)
		FROM store_themes st JOIN branches b ON b.id = st.branch_id JOIN merchants m ON m.id = b.merchant_id
		WHERE st.published IS NOT NULL AND b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active'
		GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var classic int
	err = q.QueryRow(ctx, `SELECT count(*) FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active'
		AND (SELECT count(DISTINCT st.channel) FROM store_themes st WHERE st.branch_id = b.id AND st.brand_id = 0
			AND st.published IS NOT NULL AND st.published->>'theme' <> $1) < $2`, themeFallback(), len(ThemeChannels)).Scan(&classic)
	out[themeFallback()] = classic
	return out, err
}

// AdminThemeVersion is one version of a template and its review.
type AdminThemeVersion struct {
	ID         int64             `json:"id"`
	Version    string            `json:"version"`
	SeenAt     time.Time         `json:"seen_at"`
	Review     string            `json:"review"`
	Report     json.RawMessage   `json:"report"`
	ReportAt   *time.Time        `json:"report_at"`
	Checks     map[string]string `json:"checks"`
	Note       string            `json:"note"`
	ReviewedAt *time.Time        `json:"reviewed_at"`
	ReviewedBy string            `json:"reviewed_by"`
	// Shots are the paths of the screenshots kept with the report
	Shots []string `json:"shots"`
	// Live: the build carries this version
	Live bool `json:"live"`
}

// AdminThemeTrial is a store trying a template.
type AdminThemeTrial struct {
	BranchID     int64     `json:"branch_id"`
	Name         string    `json:"name"`
	BusinessType string    `json:"business_type"`
	StartedAt    time.Time `json:"started_at"`
	EndsAt       time.Time `json:"ends_at"`
	// Uses: the store shows it on some channel now
	Uses bool `json:"uses"`
}

// AdminThemeDetail is one template for the platform: its versions with
// their reviews (newest first) and the stores trying it.
type AdminThemeDetail struct {
	AdminThemeRow
	Def      ThemeDef            `json:"def"`
	Versions []AdminThemeVersion `json:"versions"`
	Trials   []AdminThemeTrial   `json:"trials"`
	// Days: its numbers by day over the last 7 days (on trial: the
	// trial's); Alerts what the watch told of it in the last 30 days
	Days   []ThemeDay   `json:"days"`
	Alerts []ThemeAlert `json:"alerts"`
	// ClassicWeek: classic's numbers over the same 7 days, what a trial's
	// conversion is held to (§8.6; the numbers are not by store)
	ClassicWeek ThemeNumbers `json:"classic_week"`
	// Presets: the colour schemes the platform added to it (§17.15)
	Presets []AdminThemePreset `json:"presets"`
}

func builtTheme(key string) (ThemeDef, bool) {
	for _, d := range Themes {
		if d.Key == key {
			return d, true
		}
	}
	return ThemeDef{}, false
}

// AdminTheme is one template of the build.
func (a *App) AdminTheme(ctx context.Context, key string) (*AdminThemeDetail, error) {
	d, ok := builtTheme(key)
	if !ok {
		return nil, ErrNotFound
	}
	row, err := adminThemeRow(ctx, a.DB, d)
	if err != nil {
		return nil, err
	}
	used, err := themeUse(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	row.Stores = used[key]
	weeks, err := themeWeeks(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	row.Week = weeks[key]
	out := &AdminThemeDetail{AdminThemeRow: *row, Def: d, Versions: []AdminThemeVersion{}, Trials: []AdminThemeTrial{}, ClassicWeek: weeks[themeFallback()]}
	if out.Days, err = themeDays(ctx, a.DB, key); err != nil {
		return nil, err
	}
	if out.Presets, err = adminThemePresets(ctx, a.DB, key); err != nil {
		return nil, err
	}
	if out.Alerts, err = a.themeAlerts(ctx, `theme = $1 AND at >= now() - interval '30 days'`, 20, key); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT v.id, v.version, v.seen_at, v.review, v.report, v.report_at, v.checks, v.note,
			v.reviewed_at, coalesce(u.display_name, ''),
			coalesce((SELECT array_agg(s.path ORDER BY s.path) FROM theme_report_shots s WHERE s.version_id = v.id), '{}')
		FROM theme_versions v LEFT JOIN users u ON u.id = v.reviewed_by
		WHERE v.theme = $1 ORDER BY v.seen_at DESC, v.id DESC`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v AdminThemeVersion
		var report, checks []byte
		if err := rows.Scan(&v.ID, &v.Version, &v.SeenAt, &v.Review, &report, &v.ReportAt, &checks, &v.Note,
			&v.ReviewedAt, &v.ReviewedBy, &v.Shots); err != nil {
			return nil, err
		}
		if report != nil {
			v.Report = report
		}
		v.Checks = map[string]string{}
		if err := json.Unmarshal(checks, &v.Checks); err != nil {
			return nil, err
		}
		v.Live = v.Version == d.Version
		out.Versions = append(out.Versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	trows, err := a.DB.Query(ctx, `SELECT tt.branch_id, b.name, b.business_type, tt.started_at, tt.ends_at,
			EXISTS (SELECT 1 FROM store_themes st WHERE st.branch_id = tt.branch_id AND st.published->>'theme' = tt.theme)
		FROM theme_trials tt JOIN branches b ON b.id = tt.branch_id
		WHERE tt.theme = $1 ORDER BY tt.started_at, tt.branch_id`, key)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var t AdminThemeTrial
		if err := trows.Scan(&t.BranchID, &t.Name, &t.BusinessType, &t.StartedAt, &t.EndsAt, &t.Uses); err != nil {
			return nil, err
		}
		out.Trials = append(out.Trials, t)
	}
	return out, trows.Err()
}

// ---- the automatic checks' report ----

// themeReport is theme-report.json as web/scripts/theme-render.mjs writes it.
type themeReport struct {
	At      string            `json:"at"`
	Themes  []json.RawMessage `json:"themes"`
	Classic json.RawMessage   `json:"classic"`
}

// themeReportEntry is what is read of one template's part of it.
type themeReportEntry struct {
	Key     string `json:"key"`
	Version string `json:"version"`
	Quick   bool   `json:"quick"`
	Pass    bool   `json:"pass"`
	// Only: the run drew only these test stores (--only); Lighthouse false:
	// it left the quality scores out (--no-lighthouse). Either is a part of
	// the checks, not a report to review by (review 21f1e0c B39-13).
	Only       []string `json:"only"`
	Lighthouse *bool    `json:"lighthouse"`
	Runs       []struct {
		Shot     string `json:"shot"`
		DiffShot string `json:"diffShot"`
	} `json:"runs"`
}

// Limits on an uploaded report (the zip CI keeps, or make theme-check's
// folder zipped): its size, its screenshots and each one's size.
const (
	ThemeReportMaxBytes = 80 << 20
	themeReportMaxShots = 600
	themeShotMaxBytes   = 8 << 20
)

// ThemeReportSaved says what was kept of an uploaded report.
type ThemeReportSaved struct {
	Pass  bool `json:"pass"`
	Shots int  `json:"shots"`
	// ReviewBack: the version had passed review, and this report's checks
	// did not all pass: it waits for review again (review 21f1e0c B39-5).
	ReviewBack bool `json:"review_back,omitempty"`
}

// AdminThemeReport keeps the automatic checks' report of the build's
// version of a template (§8.4 step 5): the template's part of
// theme-report.json, from a full run (not --quick, --only or
// --no-lighthouse), and its screenshots made small. Uploading again
// replaces it; a version that had passed review waits for it again when
// the new report's checks did not all pass (the review was of the report
// before: the template stays with the stores that have it, and goes on no
// trial and is listed for nobody until looked over again).
func (a *App) AdminThemeReport(ctx context.Context, actor AdminActor, key, version string, zipped []byte) (*ThemeReportSaved, error) {
	d, ok := builtTheme(key)
	if !ok {
		return nil, ErrNotFound
	}
	if version != d.Version {
		return nil, Err(http.StatusConflict, "THEME_OLD", "only the version this build carries can be reviewed")
	}
	if len(zipped) > ThemeReportMaxBytes {
		return nil, Err(http.StatusRequestEntityTooLarge, "TOO_LARGE", "the report is too large")
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return nil, Err(422, "THEME_REPORT", "this is not a zip file of the report")
	}
	files := map[string]*zip.File{}
	var top string
	found := false
	for _, f := range zr.File {
		name := path.Clean(strings.TrimPrefix(f.Name, "/"))
		files[name] = f
		if path.Base(name) == "theme-report.json" && (!found || len(name) < len(top)+len("theme-report.json")) {
			top, found = path.Dir(name), true
		}
	}
	if !found {
		return nil, Err(422, "THEME_REPORT", "theme-report.json is not in the zip")
	}
	in := func(p string) string {
		if top == "." {
			return path.Clean(p)
		}
		return path.Join(top, p)
	}
	raw, err := readZipped(files[in("theme-report.json")], ThemeReportMaxBytes)
	if err != nil {
		return nil, Err(422, "THEME_REPORT", "theme-report.json cannot be read")
	}
	var rep themeReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, Err(422, "THEME_REPORT", "theme-report.json cannot be read")
	}
	var part json.RawMessage
	var entry themeReportEntry
	for _, t := range rep.Themes {
		var e themeReportEntry
		if json.Unmarshal(t, &e) == nil && e.Key == key {
			part, entry = t, e
		}
	}
	if part == nil {
		return nil, Err(422, "THEME_REPORT", "the report has nothing on this template")
	}
	if entry.Version != version {
		return nil, ErrD(422, "THEME_REPORT_VERSION", "the report is of another version", map[string]any{"report": entry.Version, "version": version})
	}
	if entry.Quick {
		return nil, Err(422, "THEME_REPORT_QUICK", "the report is a quick run; review needs the full one")
	}
	if len(entry.Only) > 0 || (entry.Lighthouse != nil && !*entry.Lighthouse) {
		return nil, ErrD(422, "THEME_REPORT_PART", "the report is of a part of the checks; review needs the full run",
			map[string]any{"only": entry.Only, "lighthouse": entry.Lighthouse == nil || *entry.Lighthouse})
	}
	// the template's part, with when it was made and classic's scores to compare with
	var kept map[string]any
	if err := json.Unmarshal(part, &kept); err != nil {
		return nil, err
	}
	kept["at"] = rep.At
	if len(rep.Classic) > 0 && string(rep.Classic) != "null" {
		kept["classic"] = rep.Classic
	}
	report, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	shots := map[string][]byte{}
	for _, r := range entry.Runs {
		for _, p := range []string{r.Shot, r.DiffShot} {
			if p == "" || shots[p] != nil {
				continue
			}
			if len(shots) >= themeReportMaxShots {
				return nil, Err(422, "THEME_REPORT", "the report has too many screenshots")
			}
			f := files[in(p)]
			if f == nil {
				return nil, ErrD(422, "THEME_REPORT_SHOT", "a screenshot of the report is not in the zip", map[string]any{"path": p})
			}
			b, err := readZipped(f, themeShotMaxBytes)
			if err != nil {
				return nil, ErrD(422, "THEME_REPORT_SHOT", "a screenshot of the report cannot be read", map[string]any{"path": p})
			}
			small, err := shotJPEG(b)
			if err != nil {
				return nil, ErrD(422, "THEME_REPORT_SHOT", "a screenshot of the report cannot be read", map[string]any{"path": p})
			}
			shots[p] = small
		}
	}
	back := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `UPDATE theme_versions v SET report = $3, report_at = now(), report_by = $4,
				review = CASE WHEN v.review = 'passed' AND NOT $5 THEN 'waiting' ELSE v.review END
			FROM theme_versions old WHERE v.theme = $1 AND v.version = $2 AND old.id = v.id
			RETURNING v.id, old.review = 'passed' AND NOT $5`, key, version, report, nullID(actor.ID), entry.Pass).Scan(&id, &back)
		if isNoRows(err) {
			return Err(http.StatusConflict, "THEME_NOT_SYNCED", "the server has not recorded this version yet")
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM theme_report_shots WHERE version_id = $1`, id); err != nil {
			return err
		}
		for p, b := range shots {
			if _, err := tx.Exec(ctx, `INSERT INTO theme_report_shots (version_id, path, jpeg) VALUES ($1,$2,$3)`, id, p, b); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "theme.report", "theme_version", id, map[string]any{"theme": key, "version": version, "pass": entry.Pass,
			"shots": len(shots), "review_back": back})
	})
	if err != nil {
		return nil, err
	}
	return &ThemeReportSaved{Pass: entry.Pass, Shots: len(shots), ReviewBack: back}, nil
}

func readZipped(f *zip.File, max int64) ([]byte, error) {
	if f == nil {
		return nil, io.ErrUnexpectedEOF
	}
	if f.UncompressedSize64 > uint64(max) {
		return nil, io.ErrShortBuffer
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, io.ErrShortBuffer
	}
	return b, nil
}

// themeShotWide is how wide a kept screenshot is at most: the report's
// widest page.
const themeShotWide = 1440

// shotJPEG makes a screenshot small enough to keep: JPEG, no wider than
// the report's widest page (a wider one, drawn at twice the size, is made
// that wide: it was kept as large as it came, review 21f1e0c B39-11).
func shotJPEG(png []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(png))
	if err != nil {
		return nil, err
	}
	if cfg.Width > 4000 || cfg.Height > 12000 {
		return nil, io.ErrShortBuffer
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return nil, err
	}
	if w := img.Bounds().Dx(); w > themeShotWide {
		h := max(img.Bounds().Dy()*themeShotWide/w, 1)
		small := image.NewRGBA(image.Rect(0, 0, themeShotWide, h))
		xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
		img = small
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 78}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// AdminThemeShot is one screenshot kept with a version's report.
func (a *App) AdminThemeShot(ctx context.Context, key, version, p string) ([]byte, error) {
	var b []byte
	err := a.DB.QueryRow(ctx, `SELECT s.jpeg FROM theme_report_shots s JOIN theme_versions v ON v.id = s.version_id
		WHERE v.theme = $1 AND v.version = $2 AND s.path = $3`, key, version, p).Scan(&b)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return b, err
}

// ---- review, trial, listing, blocking ----

// ThemeReviewInput is the reviewer's look at a version (§8.5): each of
// ThemeReviewChecks "ok" or what is wrong with it, and a note. Pass needs
// all of them ok and the automatic checks passed; three problems or more
// send it back at once (the page offers nothing else).
type ThemeReviewInput struct {
	Pass   bool              `json:"pass"`
	Checks map[string]string `json:"checks"`
	Note   string            `json:"note"`
}

// AdminReviewTheme passes or returns the build's version of a template.
// Passing a template already listed (a new version looked over) moves its
// listed version on; a new one may then go on trial.
func (a *App) AdminReviewTheme(ctx context.Context, actor AdminActor, key, version string, in ThemeReviewInput) error {
	d, ok := builtTheme(key)
	if !ok {
		return ErrNotFound
	}
	if version != d.Version {
		return Err(http.StatusConflict, "THEME_OLD", "only the version this build carries can be reviewed")
	}
	checks := map[string]string{}
	problems := 0
	for _, c := range ThemeReviewChecks {
		v := strings.TrimSpace(in.Checks[c])
		if len([]rune(v)) > 500 {
			return ErrValidation("say what is wrong in 500 characters or fewer")
		}
		if v == "" {
			if in.Pass {
				return ErrD(422, "THEME_REVIEW_UNCHECKED", "look at every item before passing", map[string]any{"check": c})
			}
			continue
		}
		checks[c] = v
		if v != "ok" {
			problems++
		}
	}
	for c := range in.Checks {
		if !slices.Contains(ThemeReviewChecks, c) {
			return ErrValidation("there is no such item to check")
		}
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 2000 {
		return ErrValidation("the note is too long")
	}
	if in.Pass && problems > 0 {
		return Err(422, "THEME_REVIEW_PROBLEMS", "a version with problems is returned, not passed")
	}
	if !in.Pass && problems == 0 && note == "" {
		return ErrValidation("say what is wrong")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var pass *bool
		var state string
		err := tx.QueryRow(ctx, `SELECT v.id, (v.report->>'pass')::boolean, t.state FROM theme_versions v JOIN themes t ON t.key = v.theme
			WHERE v.theme = $1 AND v.version = $2 FOR UPDATE OF v, t`, key, version).Scan(&id, &pass, &state)
		if isNoRows(err) {
			return Err(http.StatusConflict, "THEME_NOT_SYNCED", "the server has not recorded this version yet")
		} else if err != nil {
			return err
		}
		if in.Pass && pass == nil {
			return Err(http.StatusConflict, "THEME_NO_REPORT", "upload the automatic checks' report first")
		}
		if in.Pass && !*pass {
			return Err(http.StatusConflict, "THEME_REPORT_FAILED", "the automatic checks did not all pass")
		}
		review := "returned"
		if in.Pass {
			review = "passed"
		}
		cj, err := json.Marshal(checks)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE theme_versions SET review = $2, checks = $3, note = $4, reviewed_at = now(), reviewed_by = $5
			WHERE id = $1`, id, review, cj, note, nullID(actor.ID)); err != nil {
			return err
		}
		if in.Pass && state == ThemeListed {
			if _, err := tx.Exec(ctx, `UPDATE themes SET listed_version = $2, updated_at = now() WHERE key = $1`, key, version); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "theme.review", "theme_version", id, map[string]any{"theme": key, "version": version, "review": review, "problems": problems})
	})
}

// needPassed: the build's version of the template has passed review.
func needPassed(ctx context.Context, tx pgx.Tx, d ThemeDef) (string, error) {
	var state, review string
	err := tx.QueryRow(ctx, `SELECT t.state, coalesce(v.review, 'waiting') FROM themes t
		LEFT JOIN theme_versions v ON v.theme = t.key AND v.version = $2
		WHERE t.key = $1 FOR UPDATE OF t`, d.Key, d.Version).Scan(&state, &review)
	if isNoRows(err) {
		return "", Err(http.StatusConflict, "THEME_NOT_SYNCED", "the server has not recorded this template yet")
	} else if err != nil {
		return "", err
	}
	if state == ThemeBlocked {
		return "", Err(http.StatusConflict, "THEME_BLOCKED", "the template is blocked; unblock it first")
	}
	if review != "passed" {
		return "", Err(http.StatusConflict, "THEME_NOT_PASSED", "the version has not passed review")
	}
	return state, nil
}

// AdminTrialTheme puts stores on trial with a template that passed review
// and is not listed yet (§8.6): they find it in their market, marked, and
// may use it. A store it is not made for (what it sells) is refused.
func (a *App) AdminTrialTheme(ctx context.Context, actor AdminActor, key string, branchIDs []int64) error {
	d, ok := builtTheme(key)
	if !ok {
		return ErrNotFound
	}
	if len(branchIDs) == 0 || len(branchIDs) > 50 {
		return ErrValidation("pick 1 to 50 stores")
	}
	var added []int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// run again after a deadlock: the owners are told once (review
		// 21f1e0c B39-6)
		added = added[:0]
		state, err := needPassed(ctx, tx, d)
		if err != nil {
			return err
		}
		if state == ThemeListed {
			return Err(http.StatusConflict, "THEME_LISTED", "the template is listed already: every store has it")
		}
		var unfit []int64
		for _, id := range branchIDs {
			b, err := readBranch(ctx, tx, id)
			if err != nil {
				return err
			}
			if !d.covers(themeKindsOf(b)) {
				unfit = append(unfit, id)
			}
		}
		if len(unfit) > 0 {
			return ErrD(422, "THEME_KIND", "the template is not made for what these stores sell", map[string]any{"branches": unfit})
		}
		ends := time.Now().Add(ThemeTrialDays * 24 * time.Hour)
		for _, id := range branchIDs {
			tag, err := tx.Exec(ctx, `INSERT INTO theme_trials (theme, branch_id, ends_at, added_by) VALUES ($1,$2,$3,$4)
				ON CONFLICT (theme, branch_id) DO NOTHING`, key, id, ends, nullID(actor.ID))
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				added = append(added, id)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE themes SET state = 'trial', state_before = 'trial', updated_at = now() WHERE key = $1`, key); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "theme.trial", "theme", 0, map[string]any{"theme": key, "branches": branchIDs})
	})
	if err != nil {
		return err
	}
	// the owners are told, in the platform's messages (§17.14)
	text := fmt.Sprintf("你的店被选中先试用新的店铺页模板「%s」：在“店铺装修 › 模板”的模板市场里能看到（标“试用”），喜欢就换上；不满意随时换回原来的样子。平台会看 %d 天的数据再决定上不上架。", d.Name, ThemeTrialDays)
	for _, id := range added {
		if err := a.sendPlatformNote(ctx, id, text); err != nil {
			log.Printf("theme %s: tell store %d of its trial: %v", key, id, err)
		}
	}
	return nil
}

// AdminEndTrial takes a store off a template's trial: it shows classic
// again if it used it. The last store off ends the trial.
func (a *App) AdminEndTrial(ctx context.Context, actor AdminActor, key string, branchID int64) error {
	if _, ok := builtTheme(key); !ok {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one platform change to a template's trial at a time: a store
		// being added by someone else is seen below (it was not, and the
		// template went back to new with a store on trial; review 21f1e0c
		// B39-9)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM themes WHERE key = $1 FOR UPDATE`, key); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM theme_trials WHERE theme = $1 AND branch_id = $2`, key, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// the last store off ends the trial; of a blocked template too,
		// which then comes back as new, not as on trial with no store
		// (B39-14)
		if _, err := tx.Exec(ctx, `UPDATE themes SET state = CASE WHEN state = 'trial' THEN 'new' ELSE state END, state_before = 'new', updated_at = now()
			WHERE key = $1 AND (state = 'trial' OR (state = 'blocked' AND state_before = 'trial'))
				AND NOT EXISTS (SELECT 1 FROM theme_trials WHERE theme = $1)`, key); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "theme.trial_end", "branch", branchID, map[string]any{"theme": key})
	})
}

// AdminListTheme opens a template that passed review to every store: it
// shows in every market. The trial is over.
func (a *App) AdminListTheme(ctx context.Context, actor AdminActor, key string) error {
	d, ok := builtTheme(key)
	if !ok {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		state, err := needPassed(ctx, tx, d)
		if err != nil {
			return err
		}
		if state == ThemeListed {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE themes SET state = 'listed', state_before = 'listed', listed_version = $2,
			listed_at = now(), updated_at = now() WHERE key = $1`, key, d.Version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM theme_trials WHERE theme = $1`, key); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "theme.list", "theme", 0, map[string]any{"theme": key, "version": d.Version})
	})
}

// AdminBlockTheme closes a template to every store at once (§9): the stores
// using it show classic again, their looks kept for when it is unblocked.
// Classic, which everything falls back on, cannot be blocked.
func (a *App) AdminBlockTheme(ctx context.Context, actor AdminActor, key, reason string) error {
	if _, ok := builtTheme(key); !ok {
		return ErrNotFound
	}
	if key == themeFallback() {
		return Err(http.StatusConflict, "THEME_FALLBACK", "classic is what every template falls back on and cannot be blocked")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 500 {
		return ErrValidation("say why, in 500 characters or fewer")
	}
	was := ""
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE themes t SET state_before = CASE WHEN t.state = 'blocked' THEN t.state_before ELSE t.state END,
			state = 'blocked', blocked_reason = $2, blocked_at = now(), blocked_auto = false, updated_at = now()
			FROM themes old WHERE t.key = $1 AND old.key = t.key RETURNING old.state`, key, reason).Scan(&was)
		if isNoRows(err) {
			return Err(http.StatusConflict, "THEME_NOT_SYNCED", "the server has not recorded this template yet")
		} else if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "theme.block", "theme", 0, map[string]any{"theme": key, "reason": reason})
	})
	if err == nil && was != ThemeBlocked {
		a.tellThemeStores(ctx, key, true)
	}
	return err
}

// AdminUnblockTheme opens a blocked template again as it was before.
func (a *App) AdminUnblockTheme(ctx context.Context, actor AdminActor, key string) error {
	if _, ok := builtTheme(key); !ok {
		return ErrNotFound
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the watch reads it again from the next hour on: the hours it
		// broke in do not count again
		tag, err := tx.Exec(ctx, `UPDATE themes SET state = state_before, blocked_reason = '', blocked_at = NULL, blocked_auto = false,
			watch_from = now(), updated_at = now() WHERE key = $1 AND state = 'blocked'`, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "THEME_NOT_BLOCKED", "the template is not blocked")
		}
		return adminAudit(ctx, tx, actor, "theme.unblock", "theme", 0, map[string]any{"theme": key})
	})
	if err == nil {
		a.tellThemeStores(ctx, key, false)
	}
	return err
}

// ThemeTrialCandidate is a store the platform may put on a template's trial.
type ThemeTrialCandidate struct {
	BranchID     int64  `json:"branch_id"`
	Name         string `json:"name"`
	MerchantName string `json:"merchant_name"`
	BusinessType string `json:"business_type"`
	// Fits: the template is made for what the store sells (else refused)
	Fits  bool `json:"fits"`
	Trial bool `json:"trial"`
	// Volunteer: its owner asked to try new templates (§17.14)
	Volunteer bool `json:"volunteer"`
}

// AdminThemeCandidates are open stores whose name (or merchant's) has q, for
// the platform to pick a template's trial from: 50 at most, the ones whose
// owners asked to try new templates first, then the newest.
func (a *App) AdminThemeCandidates(ctx context.Context, key, q string) ([]ThemeTrialCandidate, error) {
	d, ok := builtTheme(key)
	if !ok {
		return nil, ErrNotFound
	}
	q = strings.TrimSpace(q)
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, m.name, b.business_type,
			EXISTS (SELECT 1 FROM theme_trials tt WHERE tt.theme = $1 AND tt.branch_id = b.id), v.branch_id IS NOT NULL
		FROM branches b JOIN merchants m ON m.id = b.merchant_id LEFT JOIN theme_volunteers v ON v.branch_id = b.id
		WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND b.opened_at IS NOT NULL
			AND ($2 = '' OR b.name ILIKE '%' || $2 || '%' OR m.name ILIKE '%' || $2 || '%' OR b.slug = $2)
		ORDER BY v.branch_id IS NULL, b.id DESC LIMIT 50`, key, likeEscape(q))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ThemeTrialCandidate{}
	var ids []int64
	for rows.Next() {
		var c ThemeTrialCandidate
		if err := rows.Scan(&c.BranchID, &c.Name, &c.MerchantName, &c.BusinessType, &c.Trial, &c.Volunteer); err != nil {
			return nil, err
		}
		out = append(out, c)
		ids = append(ids, c.BranchID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		b, err := readBranch(ctx, a.DB, ids[i])
		if err != nil {
			return nil, err
		}
		out[i].Fits = d.covers(themeKindsOf(b))
	}
	return out, nil
}
