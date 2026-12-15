package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/storage"
)

// The back office page "object storage and CDN" (docs/OBJECT_STORAGE_DESIGN.md §8).
// Its values are platform settings like the other keys; the page is its own
// because it also tests the store and sets the buckets up.

func storageConfig(cfg config.Config) storage.Config {
	return storage.Config{Provider: cfg.S3Provider, Endpoint: cfg.S3Endpoint, Region: cfg.S3Region,
		AccessKeyID: cfg.S3AccessKeyID, SecretKey: cfg.S3SecretAccessKey,
		PublicBucket: cfg.S3BucketPublic, PrivateBucket: cfg.S3BucketPrivate, CDNBase: cfg.CDNBaseURL}.Normalize()
}

// UseObjects puts a store in use that saved settings do not replace (tests).
func (a *App) UseObjects(s storage.Store) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Objects, a.objectsOn, a.objectsFixed = s, s != nil, s != nil
}

// StorageView is the page.
type StorageView struct {
	// Driver is where new files go: "s3" or "db".
	Driver        string `json:"driver"`
	Provider      string `json:"provider"`
	Endpoint      string `json:"endpoint"` // as typed: an R2 account id or an address
	EndpointURL   string `json:"endpoint_url"`
	AccessKeyID   string `json:"access_key_id"`
	SecretHint    string `json:"secret_hint"` // masked; "" when there is none
	PublicBucket  string `json:"public_bucket"`
	PrivateBucket string `json:"private_bucket"`
	CDNBase       string `json:"cdn_base"`
	Direct        bool   `json:"direct"`
	// FromEnv: some value comes from the server's environment, not from this page.
	FromEnv        bool       `json:"from_env"`
	UpdatedAt      *time.Time `json:"updated_at"`
	UpdatedBy      string     `json:"updated_by"`
	PurgeZone      string     `json:"purge_zone"`
	PurgeTokenHint string     `json:"purge_token_hint"`
	// Origins are the sites whose pages may upload straight to the store.
	Origins []string     `json:"origins"`
	Stats   StorageStats `json:"stats"`
}

// StorageStats counts the files in the object store.
type StorageStats struct {
	Ready      int   `json:"ready"`
	ReadyBytes int64 `json:"ready_bytes"`
	InUse      int   `json:"in_use"`
	Pending    int   `json:"pending"`
	Trashed    int   `json:"trashed"`
	// InDatabase counts the pictures of goods and stores still kept in the database.
	InDatabase      int   `json:"in_database"`
	InDatabaseBytes int64 `json:"in_database_bytes"`
}

// StorageInput is what the page saves. An empty Secret keeps the saved one.
type StorageInput struct {
	Driver        string `json:"driver"`
	Provider      string `json:"provider"`
	Endpoint      string `json:"endpoint"`
	AccessKeyID   string `json:"access_key_id"`
	Secret        string `json:"secret"`
	PublicBucket  string `json:"public_bucket"`
	PrivateBucket string `json:"private_bucket"`
	CDNBase       string `json:"cdn_base"`
	Direct        *bool  `json:"direct"`
	// Clearing the CDN's copy of a file that is taken away (Cloudflare):
	// the zone and a token that may purge its cache. Both optional; an
	// empty PurgeToken keeps the saved one, PurgeZone "" turns it off.
	PurgeZone  *string `json:"purge_zone"`
	PurgeToken string  `json:"purge_token"`
}

// StorageCheck is one line of the test.
type StorageCheck struct {
	ID     string `json:"id"`
	State  string `json:"state"` // ok, warn or bad
	Detail string `json:"detail"`
}

var storageProviders = map[string]bool{"r2": true, "s3": true, "oss": true, "minio": true, "other": true}

func (a *App) storageSettings(ctx context.Context) (config.Config, map[string]storedSetting, error) {
	saved, _, err := a.readSettings(ctx, a.DB)
	if err != nil {
		return config.Config{}, nil, err
	}
	return a.merged(saved), saved, nil
}

// uploadOrigins are the sites that send files straight to the store: the
// main site and every store's own page under the site domain. A merchant's
// own domain is not among them; uploads from there go through this server.
func (a *App) uploadOrigins(cfg config.Config, extra string) []string {
	var out []string
	add := func(o string) {
		u, err := url.Parse(o)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return
		}
		o = u.Scheme + "://" + u.Host
		for _, have := range out {
			if have == o {
				return
			}
		}
		out = append(out, o)
	}
	add(cfg.PublicBaseURL)
	add(a.PublicBaseURL)
	add(extra)
	if d := strings.ToLower(cfg.StoreSiteDomain); d != "" {
		add("https://" + d)
		out = append(out, "https://*."+d)
	}
	return out
}

// AdminStorage answers the page. origin is where the page itself is open.
func (a *App) AdminStorage(ctx context.Context, origin string) (*StorageView, error) {
	cfg, saved, err := a.storageSettings(ctx)
	if err != nil {
		return nil, wrap("storage settings", err)
	}
	sc := storageConfig(cfg)
	v := &StorageView{Driver: "db", Provider: sc.Provider, Endpoint: cfg.S3Endpoint, EndpointURL: sc.Endpoint,
		AccessKeyID: cfg.S3AccessKeyID, PublicBucket: cfg.S3BucketPublic, PrivateBucket: cfg.S3BucketPrivate,
		CDNBase: sc.CDNBase, Direct: !strings.EqualFold(cfg.UploadDirect, "off"), Origins: a.uploadOrigins(cfg, origin)}
	if strings.EqualFold(cfg.StorageDriver, "s3") {
		v.Driver = "s3"
	}
	if cfg.S3SecretAccessKey != "" {
		v.SecretHint = maskSecret("S3_SECRET_ACCESS_KEY", cfg.S3SecretAccessKey)
	}
	v.PurgeZone = cfg.CFZoneID
	if cfg.CFPurgeToken != "" {
		v.PurgeTokenHint = maskSecret("CF_PURGE_TOKEN", cfg.CFPurgeToken)
	}
	env := a.base
	for _, d := range settingDefs {
		if d.Group != "storage" {
			continue
		}
		if st, ok := saved[d.Key]; ok {
			if v.UpdatedAt == nil || st.updatedAt.After(*v.UpdatedAt) {
				at := st.updatedAt
				v.UpdatedAt, v.UpdatedBy = &at, st.updatedBy
			}
		} else if *d.field(&env) != "" {
			v.FromEnv = true
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE state='ready'), coalesce(sum(size) FILTER (WHERE state='ready'), 0),
			count(*) FILTER (WHERE state='ready' AND refs > 0),
			count(*) FILTER (WHERE state='pending'), count(*) FILTER (WHERE state='trashed'),
			(SELECT count(*) FROM store_images WHERE content IS NOT NULL), (SELECT coalesce(sum(octet_length(content)), 0) FROM store_images)
		FROM uploads`).Scan(&v.Stats.Ready, &v.Stats.ReadyBytes, &v.Stats.InUse, &v.Stats.Pending, &v.Stats.Trashed,
		&v.Stats.InDatabase, &v.Stats.InDatabaseBytes); err != nil {
		return nil, wrap("storage stats", err)
	}
	return v, nil
}

// candidate is the store the page's form describes, saved or not.
func (a *App) candidate(ctx context.Context, in *StorageInput) (*storage.S3, config.Config, error) {
	cfg, _, err := a.storageSettings(ctx)
	if err != nil {
		return nil, cfg, wrap("storage settings", err)
	}
	if in != nil {
		cfg.S3Provider, cfg.S3Endpoint, cfg.S3AccessKeyID = in.Provider, in.Endpoint, in.AccessKeyID
		cfg.S3BucketPublic, cfg.S3BucketPrivate, cfg.CDNBaseURL = in.PublicBucket, in.PrivateBucket, in.CDNBase
		if in.Secret != "" {
			cfg.S3SecretAccessKey = in.Secret
		}
	}
	s, err := storage.NewS3(storageConfig(cfg))
	if err != nil {
		return nil, cfg, Err(http.StatusUnprocessableEntity, "STORAGE_INCOMPLETE", err.Error())
	}
	return s, cfg, nil
}

// AdminTestStorage tries the store out: with the values of the form when in
// is given, else with the saved ones. Nothing is saved.
func (a *App) AdminTestStorage(ctx context.Context, in *StorageInput, origin string) ([]StorageCheck, error) {
	s, cfg, err := a.candidate(ctx, in)
	if err != nil {
		return nil, err
	}
	return testStorage(ctx, s, a.uploadOrigins(cfg, origin)), nil
}

// AdminSetupStorage sets the browser rule and the lifetimes on the private
// bucket, then tests.
func (a *App) AdminSetupStorage(ctx context.Context, actor AdminActor, origin string) ([]StorageCheck, error) {
	s, cfg, err := a.candidate(ctx, nil)
	if err != nil {
		return nil, err
	}
	origins := a.uploadOrigins(cfg, origin)
	if len(origins) == 0 {
		return nil, ErrValidation("set PUBLIC_BASE_URL first: the sites that may upload are not known")
	}
	if err := s.Setup(ctx, origins); err != nil {
		return nil, Err(http.StatusBadGateway, "STORAGE_SETUP_FAILED", "the store refused the bucket settings: "+err.Error())
	}
	if err := adminAudit(ctx, a.DB, actor, "storage.setup", "settings", 0, map[string]any{"origins": origins}); err != nil {
		return nil, err
	}
	return testStorage(ctx, s, origins), nil
}

// AdminSaveStorage saves the page. Switching to the object store is refused
// unless the store can be written to and read from: a wrong key would stop
// every upload on the site.
func (a *App) AdminSaveStorage(ctx context.Context, actor AdminActor, in StorageInput, origin string) (*StorageView, []StorageCheck, error) {
	in.Driver = strings.ToLower(strings.TrimSpace(in.Driver))
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	if in.Driver != "s3" && in.Driver != "db" {
		return nil, nil, ErrValidation("driver must be s3 or db")
	}
	if in.Provider == "" {
		in.Provider = "r2"
	}
	if !storageProviders[in.Provider] {
		return nil, nil, ErrValidation("unknown storage provider")
	}
	var checks []StorageCheck
	if in.Driver == "s3" {
		s, cfg, err := a.candidate(ctx, &in)
		if err != nil {
			return nil, nil, err
		}
		checks = testStorage(ctx, s, a.uploadOrigins(cfg, origin))
		for _, c := range checks {
			if c.State == "bad" && (c.ID == "connect" || c.ID == "readwrite") {
				return nil, checks, ErrD(http.StatusUnprocessableEntity, "STORAGE_TEST_FAILED", "the object store cannot be used with these settings: "+c.Detail, checks)
			}
		}
	}
	values := map[string]string{"STORAGE_DRIVER": in.Driver, "S3_PROVIDER": in.Provider, "S3_ENDPOINT": strings.TrimSpace(in.Endpoint),
		"S3_ACCESS_KEY_ID": strings.TrimSpace(in.AccessKeyID), "S3_BUCKET_PUBLIC": strings.TrimSpace(in.PublicBucket),
		"S3_BUCKET_PRIVATE": strings.TrimSpace(in.PrivateBucket), "CDN_BASE_URL": strings.TrimRight(strings.TrimSpace(in.CDNBase), "/")}
	if in.Secret != "" {
		values["S3_SECRET_ACCESS_KEY"] = in.Secret
	}
	if in.PurgeZone != nil {
		values["CF_ZONE_ID"] = strings.TrimSpace(*in.PurgeZone)
		if values["CF_ZONE_ID"] == "" {
			values["CF_PURGE_TOKEN"] = ""
		}
	}
	if in.PurgeToken != "" {
		values["CF_PURGE_TOKEN"] = strings.TrimSpace(in.PurgeToken)
	}
	if in.Direct != nil {
		values["UPLOAD_DIRECT"] = "on"
		if !*in.Direct {
			values["UPLOAD_DIRECT"] = "off"
		}
	}
	if _, err := a.AdminSaveSettings(ctx, actor, values); err != nil {
		return nil, checks, err
	}
	v, err := a.AdminStorage(ctx, origin)
	return v, checks, err
}

func anonymous(ctx context.Context, method, address string, body []byte, headers map[string]string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return res.StatusCode, got, nil
}

// testStorage tries everything the uploads depend on and cleans up after itself.
func testStorage(ctx context.Context, s *storage.S3, origins []string) []StorageCheck {
	var out []StorageCheck
	add := func(id, state, detail string, args ...any) {
		out = append(out, StorageCheck{ID: id, State: state, Detail: fmt.Sprintf(detail, args...)})
	}
	cfg := s.Config()
	for _, b := range []storage.Bucket{storage.Public, storage.Private} {
		ok, err := s.BucketExists(ctx, b)
		name := cfg.PublicBucket
		if b == storage.Private {
			name = cfg.PrivateBucket
		}
		if err != nil {
			add("connect", "bad", "%s: %v", name, err)
			return out
		}
		if !ok {
			add("connect", "bad", "the bucket %s does not exist", name)
			return out
		}
	}
	add("connect", "ok", "%s, %s", cfg.PublicBucket, cfg.PrivateBucket)

	if others, err := s.OtherBuckets(ctx); err == nil && len(others) > 0 {
		add("scope", "warn", "the key also reaches %d other bucket(s)", len(others))
	} else {
		add("scope", "ok", "")
	}

	id := hex.EncodeToString(randomBytes(8))
	tmp, pub := storage.TmpPrefix+"selftest-"+id, "selftest/"+id+".txt"
	body := []byte("waimai storage test " + id)
	defer func() {
		ctx := context.WithoutCancel(ctx)
		_ = s.Delete(ctx, storage.Private, tmp)
		_ = s.Delete(ctx, storage.Private, tmp+"-put")
		_ = s.Delete(ctx, storage.Public, pub)
	}()
	rw := func() error {
		if err := s.Put(ctx, storage.Private, tmp, "text/plain", "", body); err != nil {
			return fmt.Errorf("write: %w", err)
		}
		// what went wrong, never "<nil>" (review 58fcf7d L60)
		if info, err := s.Head(ctx, storage.Private, tmp); err != nil {
			return fmt.Errorf("read back: %w", err)
		} else if info.Size != int64(len(body)) {
			return fmt.Errorf("read back: the store has %d bytes, %d were written", info.Size, len(body))
		}
		if err := s.Copy(ctx, storage.Private, tmp, storage.Public, pub, "text/plain", "public, max-age=60", ""); err != nil {
			return fmt.Errorf("copy to the public bucket: %w", err)
		}
		got, err := s.Get(ctx, storage.Public, pub, 1024, "")
		if err != nil {
			return fmt.Errorf("read the copy: %w", err)
		}
		if !bytes.Equal(got, body) {
			return errors.New("read the copy: the public bucket gives back something else than was copied")
		}
		if err := s.Delete(ctx, storage.Private, tmp); err != nil {
			return fmt.Errorf("delete: %w", err)
		}
		return nil
	}
	if err := rw(); err != nil {
		add("readwrite", "bad", "%v", err)
		return out
	}
	add("readwrite", "ok", "")

	// A ticket for a file of one size and type must refuse any other.
	if address, headers, err := s.PresignPut(ctx, storage.Private, tmp+"-put", "text/plain", int64(len(body)), time.Minute); err != nil {
		add("ticket", "bad", "%v", err)
	} else {
		big, _, errBig := anonymous(ctx, http.MethodPut, address, append(append([]byte{}, body...), 'x'), headers)
		other, _, errType := anonymous(ctx, http.MethodPut, address, body, map[string]string{"Content-Type": "text/html"})
		right, _, errRight := anonymous(ctx, http.MethodPut, address, body, headers)
		switch {
		case errRight != nil || errBig != nil || errType != nil:
			add("ticket", "bad", "the upload address cannot be reached from the server: %v", firstErr(errRight, errBig, errType))
		case right/100 != 2:
			add("ticket", "bad", "an upload with the right size and type was refused (HTTP %d)", right)
		case big/100 == 2 || other/100 == 2:
			add("ticket", "warn", "the store accepts a file of another size or type than the ticket says; such files are still refused when the upload is checked")
		default:
			add("ticket", "ok", "")
		}
	}

	if got, err := s.CORSOrigins(ctx); errors.Is(err, storage.ErrNoCORS) {
		add("cors", "ok", "this service has no rule per bucket")
	} else if err != nil {
		add("cors", "warn", "cannot read the rule: %v", err)
	} else {
		missing := ""
		for _, want := range origins {
			found := false
			for _, g := range got {
				found = found || g == want || g == "*"
			}
			if !found && missing == "" {
				missing = want
			}
		}
		switch {
		case len(got) == 0:
			add("cors", "warn", "")
		case missing != "":
			add("cors", "warn", "%s is not allowed to upload", missing)
		default:
			add("cors", "ok", "%s", strings.Join(got, ", "))
		}
	}

	if days, err := s.Lifetimes(ctx); err != nil {
		add("lifecycle_tmp", "warn", "cannot read the rules: %v", err)
		add("lifecycle_trash", "warn", "cannot read the rules: %v", err)
	} else {
		for _, r := range []struct {
			id, prefix string
			days       int
		}{{"lifecycle_tmp", storage.TmpPrefix, storage.TmpDays}, {"lifecycle_trash", storage.TrashPrefix, storage.TrashDays}} {
			if d, ok := days[r.prefix]; !ok {
				add(r.id, "warn", "no rule for %s", r.prefix)
			} else if d > r.days {
				add(r.id, "warn", "%s is kept %d days, not %d", r.prefix, d, r.days)
			} else {
				add(r.id, "ok", "%s: %d", r.prefix, d)
			}
		}
	}

	// The private bucket must not answer without a signature.
	if err := s.Put(ctx, storage.Private, tmp, "text/plain", "", body); err == nil {
		if signed, err := s.PresignGet(ctx, storage.Private, tmp, time.Minute); err == nil {
			bare := signed
			if i := strings.IndexByte(bare, '?'); i > 0 {
				bare = bare[:i]
			}
			if code, _, err := anonymous(ctx, http.MethodGet, bare, nil, nil); err != nil {
				add("private", "warn", "cannot try reading the private bucket without a signature: %v", err)
			} else if code/100 == 2 {
				add("private", "bad", "the private bucket %s can be read by anyone", cfg.PrivateBucket)
			} else {
				add("private", "ok", "HTTP %d", code)
			}
		} else {
			// never silently left out (B29-9)
			add("private", "warn", "cannot sign a link to try the private bucket: %v", err)
		}
	} else {
		add("private", "warn", "cannot write to the private bucket to try it: %v", err)
	}

	code, got, err := anonymous(ctx, http.MethodGet, s.PublicURL(pub), nil, nil)
	switch {
	case err != nil:
		add("cdn", "bad", "cannot read the test file at %s: %v", s.PublicURL(pub), err)
	case code != http.StatusOK:
		add("cdn", "bad", "%s answers HTTP %d: is the domain connected to the bucket %s?", cfg.CDNBase, code, cfg.PublicBucket)
	case !bytes.Equal(got, body):
		add("cdn", "bad", "%s answers something else than the file in the bucket %s", cfg.CDNBase, cfg.PublicBucket)
	default:
		add("cdn", "ok", "%s", cfg.CDNBase)
	}
	if code, got, err := anonymous(ctx, http.MethodGet, cfg.CDNBase+"/", nil, nil); err == nil && code == http.StatusOK && bytes.Contains(got, []byte("<ListBucketResult")) {
		add("listing", "warn", "%s lists the files of the bucket; turn listing off at the provider", cfg.CDNBase)
	} else {
		add("listing", "ok", "")
	}
	return out
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
