package app

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/keep"
)

// What every reading of the plaza asks for and hardly ever changes is
// answered from memory (docs/PLAZA_PERF_DESIGN.md PF15): the rules of the
// heat, of "推荐" and of the follows, the city with its stores, and the
// interest tags. A change made here is told at once (PlazaChanged), one the
// platform made in another process as its kept pages are (httpapi/kept.go);
// what the worker does, such as joining two cities, and a store that opened
// are known half a minute later at most, as with the community's
// rules (communityCacheFor). Whatever changes one of them reads it from the
// database itself, never from here.
const plazaKeep = 30 * time.Second

type plazaKept struct {
	heat   *keep.Store[HeatRules]
	reco   *keep.Store[RecoRules]
	follow *keep.Store[FollowRules]
	tags   *keep.Store[[]*RecoTag]
	cities *keep.Store[keptCity]
	// pools: what "推荐" found for those not signed in, shared by all who
	// read the same city in the same language from the same square (PF14)
	pools *keep.Store[*recoPool]
}

type keptCity struct {
	p      plazaInfo
	stores []int64
}

// KeepPlaza has it kept, or not (the server's PAGE_CACHE_SECONDS is 0: tests,
// and looking into a fault).
func (a *App) KeepPlaza(on bool) {
	d, shared := plazaKeep, time.Minute
	if !on {
		d, shared = 0, 0
	}
	a.plaza = &plazaKept{heat: keep.New[HeatRules](d, 1), reco: keep.New[RecoRules](d, 1), follow: keep.New[FollowRules](d, 1),
		tags: keep.New[[]*RecoTag](d, 1), cities: keep.New[keptCity](d, 2000), pools: keep.New[*recoPool](shared, 300)}
	a.channels = keepChannels(on)
	a.views.on.Store(on)
}

// PlazaChanged forgets it all. Deferred by what changes any of it, so that
// it comes after the change is written; called by the server too when the
// platform changed anything, here or in another process.
func (a *App) PlazaChanged() {
	a.plaza.heat.Forget(nil)
	a.plaza.reco.Forget(nil)
	a.plaza.follow.Forget(nil)
	a.plaza.tags.Forget(nil)
	a.plaza.cities.Forget(nil)
	a.plaza.pools.Forget(nil)
	a.channels.forget()
}

// heatRules, recoRules, followRules and recoTagsOn are read alone: their
// maps and lists are everybody's.
func (a *App) heatRules(ctx context.Context) (HeatRules, error) {
	r, _, err := a.plaza.heat.Get(ctx, "", func(ctx context.Context) (HeatRules, error) { return readHeatRules(ctx, a.DB) })
	return r, err
}

func (a *App) recoRules(ctx context.Context) (RecoRules, error) {
	r, _, err := a.plaza.reco.Get(ctx, "", func(ctx context.Context) (RecoRules, error) { return readRecoRules(ctx, a.DB) })
	return r, err
}

func (a *App) followRules(ctx context.Context) (FollowRules, error) {
	r, _, err := a.plaza.follow.Get(ctx, "", func(ctx context.Context) (FollowRules, error) { return readFollowRules(ctx, a.DB) })
	return r, err
}

func (a *App) recoTagsOn(ctx context.Context) ([]*RecoTag, error) {
	l, _, err := a.plaza.tags.Get(ctx, "", func(ctx context.Context) ([]*RecoTag, error) { return recoTags(ctx, a.DB, true) })
	return slices.Clone(l), err
}

// plazaCity is a city and the stores in it (loadPlaza, plazaStores).
func (a *App) plazaCity(ctx context.Context, id int64) (*plazaInfo, []int64, error) {
	c, _, err := a.plaza.cities.Get(ctx, strconv.FormatInt(id, 10), func(ctx context.Context) (keptCity, error) {
		p, err := loadPlaza(ctx, a.DB, id)
		if err != nil {
			return keptCity{}, err
		}
		stores, _, err := plazaStores(ctx, a.DB, id)
		return keptCity{p: *p, stores: stores}, err
	})
	if err != nil {
		return nil, nil, err
	}
	return &c.p, slices.Clip(c.stores), nil
}
