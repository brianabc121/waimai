package app

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"time"
)

// The platform's side of picture imports: doing one on a store's behalf,
// seeing what reading pictures costs, and trying the reading service out.

// AdminImportActor checks that the store exists and returns the actor an
// administrator imports as.
func (a *App) AdminImportActor(ctx context.Context, actor AdminActor, branchID int64) (Actor, error) {
	if err := a.liveBranch(ctx, branchID); err != nil {
		return Actor{}, err
	}
	return Actor{Type: "admin", ID: actor.ID}, nil
}

func (a *App) AdminApplyImageImport(ctx context.Context, actor AdminActor, branchID, id int64, publish bool) (*ImageImport, error) {
	act, err := a.AdminImportActor(ctx, actor, branchID)
	if err != nil {
		return nil, err
	}
	m, err := a.ApplyImageImport(ctx, branchID, id, publish, act)
	if err != nil {
		return m, err
	}
	return m, adminAudit(ctx, a.DB, actor, "menu.image_import", "branch", branchID, map[string]any{
		"import_id": id, "created": m.CreatedCount, "updated": m.UpdatedCount, "published": publish})
}

func (a *App) AdminUndoImageImport(ctx context.Context, actor AdminActor, branchID, id int64) (*ImageImport, error) {
	act, err := a.AdminImportActor(ctx, actor, branchID)
	if err != nil {
		return nil, err
	}
	m, err := a.UndoImageImport(ctx, branchID, id, act)
	if err != nil {
		return nil, err
	}
	return m, adminAudit(ctx, a.DB, actor, "menu.image_import_undo", "branch", branchID, map[string]any{"import_id": id})
}

// visionPrices is what a million tokens cost in US dollars (input, output).
// It is only used to estimate the bill on the usage page.
var visionPrices = map[string][2]float64{
	"claude-opus-5-5":   {4, 20},
	"claude-sonnet-5-5": {2, 10},
	"claude-haiku-5-5":  {0.10, 0.50},
}

func visionCost(model string, in, out int64) float64 {
	p, ok := visionPrices[model]
	if !ok {
		return 0
	}
	return (float64(in)*p[0] + float64(out)*p[1]) / 1e6
}

// VisionDay is one day of reading pictures.
type VisionDay struct {
	Day          string  `json:"day"`
	Images       int     `json:"images"`
	Cached       int     `json:"cached"`
	Failed       int     `json:"failed"`
	Items        int     `json:"items"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// VisionStore is one store's share of the last 30 days.
type VisionStore struct {
	BranchID int64   `json:"branch_id"`
	Name     string  `json:"name"`
	Images   int     `json:"images"`
	CostUSD  float64 `json:"cost_usd"`
}

// VisionUsage is the usage page of picture imports.
type VisionUsage struct {
	Enabled    bool          `json:"enabled"`
	Model      string        `json:"model"`
	PriceCheck bool          `json:"price_check"`
	DailyLimit int           `json:"daily_limit"`
	Days       []VisionDay   `json:"days"`
	Stores     []VisionStore `json:"stores"`
	Images     int           `json:"images"`
	CostUSD    float64       `json:"cost_usd"`
}

// GetVisionUsage sums the last 30 days of reading pictures, per day and per
// store. The cost is an estimate from the token counts.
func (a *App) GetVisionUsage(ctx context.Context) (*VisionUsage, error) {
	u := &VisionUsage{DailyLimit: a.visionDailyLimit(), PriceCheck: a.priceChecker() != nil, Days: []VisionDay{}, Stores: []VisionStore{}}
	if r := a.menuReader(); r != nil {
		u.Enabled, u.Model = true, r.Name()
	}
	rows, err := a.DB.Query(ctx, `SELECT to_char(g.created_at, 'YYYY-MM-DD'), g.branch_id, b.name, g.model,
			count(*), count(*) FILTER (WHERE g.cached), count(*) FILTER (WHERE g.status = 'failed'),
			COALESCE(sum(g.item_count), 0), COALESCE(sum(g.input_tokens), 0), COALESCE(sum(g.output_tokens), 0)
		FROM menu_import_images g JOIN branches b ON b.id = g.branch_id
		WHERE g.created_at > now() - interval '30 days'
		GROUP BY 1, 2, 3, 4 ORDER BY 1 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := map[string]*VisionDay{}
	stores := map[int64]*VisionStore{}
	var dayOrder []string
	var storeOrder []int64
	for rows.Next() {
		var day, name, model string
		var bid, in, out int64
		var n, cached, failed, items int
		if err := rows.Scan(&day, &bid, &name, &model, &n, &cached, &failed, &items, &in, &out); err != nil {
			return nil, err
		}
		cost := visionCost(model, in, out)
		d := days[day]
		if d == nil {
			d = &VisionDay{Day: day}
			days[day] = d
			dayOrder = append(dayOrder, day)
		}
		d.Images += n
		d.Cached += cached
		d.Failed += failed
		d.Items += items
		d.InputTokens += in
		d.OutputTokens += out
		d.CostUSD += cost
		s := stores[bid]
		if s == nil {
			s = &VisionStore{BranchID: bid, Name: name}
			stores[bid] = s
			storeOrder = append(storeOrder, bid)
		}
		s.Images += n
		s.CostUSD += cost
		u.Images += n
		u.CostUSD += cost
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, d := range dayOrder {
		u.Days = append(u.Days, *days[d])
	}
	for _, id := range storeOrder {
		u.Stores = append(u.Stores, *stores[id])
	}
	// the stores that read the most come first
	for i := 1; i < len(u.Stores); i++ {
		for j := i; j > 0 && u.Stores[j].Images > u.Stores[j-1].Images; j-- {
			u.Stores[j], u.Stores[j-1] = u.Stores[j-1], u.Stores[j]
		}
	}
	if len(u.Stores) > 20 {
		u.Stores = u.Stores[:20]
	}
	return u, nil
}

//go:embed assets/vision_sample.jpg
var visionSample []byte

// VisionTestResult is what the "try it" button of the settings page shows.
type VisionTestResult struct {
	OK           bool     `json:"ok"`
	Error        string   `json:"error"`
	Model        string   `json:"model"`
	Millis       int64    `json:"millis"`
	Items        []string `json:"items"`
	InputTokens  int      `json:"input_tokens"`
	OutputTokens int      `json:"output_tokens"`
	CostUSD      float64  `json:"cost_usd"`
	PriceCheck   string   `json:"price_check"` // "", ok, failed
}

// TryVision reads a built-in sample picture (three items) with the service
// as it is set up now, so that an administrator sees whether the key and the
// model work before a merchant finds out.
func (a *App) TryVision(ctx context.Context, actor AdminActor) (*VisionTestResult, error) {
	r := a.menuReader()
	if r == nil {
		return nil, Err(http.StatusServiceUnavailable, "VISION_OFF", "reading pictures is not set up")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	out := &VisionTestResult{Model: r.Name(), Items: []string{}}
	start := time.Now()
	res, err := r.Read(ctx, MenuReadInput{Image: visionSample, MediaType: "image/jpeg", Filename: "sample.jpg", Currency: "PHP", Lang: "zh"})
	out.Millis = time.Since(start).Milliseconds()
	if err != nil {
		out.Error = "service"
		var re *readError
		if errors.As(err, &re) {
			out.Error = re.Code
		}
	} else {
		out.OK = len(res.Items) > 0
		out.Model, out.InputTokens, out.OutputTokens = modelOf(res), res.InputTokens, res.OutputTokens
		out.CostUSD = visionCost(out.Model, int64(res.InputTokens), int64(res.OutputTokens))
		for _, it := range res.Items {
			out.Items = append(out.Items, firstRunes(it.Code+" "+it.Name+" "+it.PriceText, 80))
		}
		if !out.OK {
			out.Error = "nothing"
		}
	}
	if pc := a.priceChecker(); pc != nil {
		if _, err := pc.Text(ctx, visionSample); err != nil {
			out.PriceCheck = "failed"
		} else {
			out.PriceCheck = "ok"
		}
	}
	return out, adminAudit(ctx, a.DB, actor, "vision.test", "settings", 0, map[string]any{"ok": out.OK, "model": out.Model, "error": out.Error})
}
