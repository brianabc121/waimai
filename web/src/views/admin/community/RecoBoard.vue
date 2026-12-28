<script setup lang="ts">
// "总览" of "推荐和热度" (docs/PLAZA_RECO_DESIGN.md §12.1, 效果图 07): is
// "推荐" read, where does what it shows come from, which cities have too
// little of their own, do a few posts take all the readers. The last seven
// days beside the seven before; the server keeps what it worked out for an
// hour ("重新算" works it out now).
import { computed, onMounted, ref, watch } from 'vue'
import { countryName } from '../../../coupons'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDateTime } from '../util'
import './heat'
import { recoBoard, type RecoBoard, type RecoBoardCity } from './reco'

const country = ref('')
const b = ref<RecoBoard | null>(null)
const error = ref(''), busy = ref(false)
let seq = 0
async function load(fresh = false) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const got = await recoBoard(country.value, fresh)
    if (n === seq) b.value = got
  } catch (e) { if (n === seq) error.value = communityError(e) } finally { if (n === seq) busy.value = false }
}
onMounted(() => load())
// another country: the numbers of the one before are not its own, whether
// its come late or not at all (review bea0966 F30b-6)
const countries = ref<string[]>([])
watch(b, v => { if (v) countries.value = v.countries })
watch(country, () => { b.value = null; void load() })

// a share in a hundred, or nothing to divide by
const pct = (n: number, of: number) => of > 0 ? n / of * 100 : null
const one = (n: number) => (Math.round(n * 10) / 10).toFixed(1)
const whole = (n: number) => n.toLocaleString()

interface Tile { key: string; value: string; raw: number | null; delta: string; dir: 'up' | 'down' | 'same' | 'none'; tip?: string }
// more of it is worse (不感兴趣): the colours of up and down change places
const worse = new Set(['no'])
const tone = (x: Tile) => worse.has(x.key) && x.dir !== 'same' && x.dir !== 'none' ? (x.dir === 'up' ? 'down' : 'up') : x.dir
// count: against the period before in a hundred; avg: so many more or
// fewer; pct: so many points more or fewer
function tile(key: string, kind: 'count' | 'avg' | 'pct', now: number | null, was: number | null, days: number, tip?: string): Tile {
  const value = now === null ? '—' : kind === 'count' ? whole(now) : kind === 'avg' ? one(now) : one(now) + '%'
  if (now === null || was === null || (kind === 'count' && was === 0)) return { key, value, raw: now, delta: t('cy.rb.d.none', { n: days }), dir: 'none', tip }
  const diff = kind === 'count' ? (now - was) / was * 100 : now - was
  const shown = kind === 'count' ? String(Math.round(Math.abs(diff))) : one(Math.abs(diff))
  if (Number(shown) === 0) return { key, value, raw: now, delta: t('cy.rb.d.same', { n: days }), dir: 'same', tip }
  const words = t(kind === 'count' ? 'cy.rb.d.pct' : kind === 'avg' ? 'cy.rb.d.avg' : 'cy.rb.d.pt', { n: shown })
  return { key, value, raw: now, delta: (diff > 0 ? '↑ ' : '↓ ') + words, dir: diff > 0 ? 'up' : 'down', tip }
}
const tiles = computed<Tile[]>(() => {
  const v = b.value
  if (!v) return []
  const n = v.now, w = v.was, d = v.days
  const avg = (x: typeof n) => x.readers > 0 ? x.views / x.readers : null
  return [
    tile('readers', 'count', n.readers, w.readers, d),
    tile('avg', 'avg', avg(n), avg(w), d),
    tile('open', 'pct', pct(n.opens, n.views), pct(w.opens, w.views), d),
    tile('act', 'pct', pct(n.acts, n.views), pct(w.acts, w.views), d, t('cy.rb.t.act_tip')),
    tile('writers', 'count', n.writers, w.writers, d),
    tile('trial', 'pct', pct(n.trials_done, n.trials), pct(w.trials_done, w.trials), d, t('cy.rb.t.trial_tip', { n: v.trial_views, done: n.trials_done, all: n.trials })),
    // RC70's seventh: how often what "推荐" shows is turned down
    tile('no', 'pct', pct(n.no, n.views), pct(w.no, w.views), d, t('cy.rb.t.no_tip', { n: whole(n.no) })),
  ]
})

// where it comes from: each place's share, the longest bar filling the row
const srcTotal = computed(() => (b.value?.sources ?? []).reduce((s, x) => s + x.views, 0))
const srcMax = computed(() => Math.max(1, ...(b.value?.sources ?? []).map(x => x.views)))
const srcSub: Record<string, string> = { city: 'cy.rb.s.city_sub', trial: 'cy.rb.s.trial_sub', fresh: 'cy.rb.s.fresh_sub', alike: 'cy.rb.s.alike_sub' }
const share = (n: number, of: number) => of > 0 ? Math.round(n / of * 100) : 0

// a city's "推荐": its own and what came from outside, in a hundred
const own = (c: RecoBoardCity) => share(c.local, c.views)
const stateTag: Record<string, string> = { ok: 'ok', short: 'warn', few: 'bad' }

const seenPct = computed(() => b.value ? pct(b.value.even.seen, b.value.even.writers) : null)
const topPct = computed(() => b.value ? pct(b.value.even.top_views, b.value.even.views) : null)
</script>

<template>
  <div class="rb" data-testid="rb">
    <div class="row wrap top">
      <select v-model="country" data-testid="rb-country" :aria-label="t('cy.rb.k.country')">
        <option value="">{{ t('cy.rb.all') }}</option>
        <option v-for="cc in countries" :key="cc" :value="cc">{{ countryName(cc) }}</option>
      </select>
      <span v-if="b" class="small muted">{{ t('cy.rb.period', { n: b.days }) }}</span>
      <span class="grow"></span>
      <span v-if="b" class="small muted" data-testid="rb-at">{{ t('cy.rb.at', { when: fmtDateTime(b.at) }) }}</span>
      <button type="button" class="btn small" :disabled="busy" data-testid="rb-fresh" @click="load(true)">{{ t('cy.rb.fresh') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="rb-error">{{ error }}</div>
    <p v-if="!b && busy" class="small muted none" data-testid="rb-loading">{{ t('loading') }}</p>

    <template v-if="b">
      <div class="tiles">
        <div v-for="x in tiles" :key="x.key" class="tile" data-testid="rb-tile" :data-key="x.key" :data-value="x.raw ?? ''" :data-dir="x.dir" :title="x.tip">
          <b>{{ x.value }}</b>
          <span>{{ t('cy.rb.t.' + x.key) }}</span>
          <small :class="'d-' + tone(x)">{{ x.delta }}</small>
        </div>
      </div>
      <p class="small muted how">{{ t('cy.rb.how') }}</p>

      <div class="cols">
        <div class="side">
          <div class="card">
            <h3>{{ t('cy.rb.src') }} <small class="muted">{{ t('cy.rb.src_sub') }}</small></h3>
            <p v-if="!srcTotal" class="small muted none" data-testid="rb-src-none">{{ t('cy.rb.src_none') }}</p>
            <div v-else class="bars" data-testid="rb-sources">
              <div v-for="s in b.sources" :key="s.via" class="bar" data-testid="rb-src" :data-via="s.via" :data-views="s.views"
                :title="t('cy.rb.src_tip', { n: whole(s.views), pct: share(s.views, srcTotal) })">
                <span class="name">{{ t('cy.rb.s.' + s.via) }}<small v-if="srcSub[s.via]" class="muted">{{ t(srcSub[s.via]) }}</small></span>
                <span class="track"><i v-if="s.views" :style="{ width: s.views / srcMax * 100 + '%' }"></i></span>
                <span class="val">{{ share(s.views, srcTotal) }}%</span>
              </div>
            </div>
          </div>

          <div class="card">
            <h3>{{ t('cy.rb.even') }}</h3>
            <div class="two" data-testid="rb-even" :data-writers="b.even.writers" :data-seen="b.even.seen" :data-posts="b.even.posts" :data-views="b.even.views" :data-top="b.even.top_views">
              <div class="tile plain"><b>{{ seenPct === null ? '—' : Math.round(seenPct) + '%' }}</b>
                <span>{{ t('cy.rb.even_seen', { all: whole(b.even.writers), n: whole(b.even.seen) }) }}</span></div>
              <div class="tile plain" :class="{ warn: topPct !== null && topPct > 60 }" data-testid="rb-even-top" :data-warn="topPct !== null && topPct > 60 || undefined">
                <b>{{ topPct === null ? '—' : Math.round(topPct) + '%' }}</b>
                <span>{{ t('cy.rb.even_top', { n: whole(b.even.top_posts) }) }}</span></div>
            </div>
            <p class="small muted note">{{ t('cy.rb.even_note') }}</p>
          </div>
        </div>

        <div class="main">
          <div class="card">
            <div class="row wrap between">
              <h3>{{ t('cy.rb.city') }}</h3>
              <span class="legend small"><i class="own"></i>{{ t('cy.rb.own') }}<i class="out"></i>{{ t('cy.rb.out') }}</span>
            </div>
            <p v-if="!b.cities.length" class="small muted none" data-testid="rb-city-none">{{ t('cy.rb.city_none') }}</p>
            <div v-else class="scroll">
              <table class="tbl" data-testid="rb-cities">
                <thead><tr><th>{{ t('cy.rb.c.city') }}</th><th class="num">{{ t('cy.rb.c.readers') }}</th><th class="num">{{ t('cy.rb.c.posts') }}</th>
                  <th>{{ t('cy.rb.c.mix') }}</th><th>{{ t('cy.rb.c.state') }}</th></tr></thead>
                <tbody>
                  <tr v-for="c in b.cities" :key="c.id" data-testid="rb-city" :data-id="c.id" :data-state="c.state" :data-readers="c.readers" :data-posts="c.posts" :data-views="c.views" :data-local="c.local">
                    <td>{{ c.name }}<small v-if="!country" class="muted cc">{{ countryName(c.country) }}</small></td>
                    <td class="num">{{ whole(c.readers) }}</td><td class="num">{{ whole(c.posts) }}</td>
                    <td>
                      <span v-if="!c.views" class="muted small">{{ t('cy.rb.c.unread') }}</span>
                      <span v-else class="mix" :title="`${t('cy.rb.own')} ${whole(c.local)} · ${t('cy.rb.out')} ${whole(c.views - c.local)}`">
                        <span class="stack"><i v-if="c.local" class="own" :style="{ flexGrow: c.local }"></i><i v-if="c.views > c.local" class="out" :style="{ flexGrow: c.views - c.local }"></i></span>
                        <span class="val">{{ own(c) }}% · {{ 100 - own(c) }}%</span>
                      </span>
                    </td>
                    <td><span v-if="c.state" class="tag" :class="stateTag[c.state]">{{ t('cy.rb.st.' + c.state) }}</span><span v-else class="muted">—</span></td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-if="b.city_count > b.cities.length" class="small muted note">{{ t('cy.rb.city_more', { n: b.cities.length, all: b.city_count }) }}</p>
            <p class="small muted note">{{ t('cy.rb.city_note', { days: b.days, n: b.small_city }) }}</p>
          </div>

          <div class="card">
            <h3>{{ t('cy.rb.cuts') }} <small class="muted">{{ t('cy.rb.cuts_sub') }}<template v-if="b.cuts_day"> · {{ t('cy.rb.cuts_day', { day: b.cuts_day.slice(0, 10) }) }}</template></small></h3>
            <p v-if="!b.cuts.length" class="small muted none" data-testid="rb-cuts-none">{{ t('cy.rb.cuts_none') }}</p>
            <div v-else class="scroll">
              <table class="tbl" data-testid="rb-cuts">
                <thead><tr><th>{{ t('cy.rb.k.country') }}</th><th>{{ t('cy.rb.k.cuts') }}</th><th>{{ t('cy.rb.k.src') }}</th></tr></thead>
                <tbody>
                  <tr v-for="k in b.cuts" :key="k.country" :data-country="k.country">
                    <td>{{ countryName(k.country) }}</td><td class="cutn">{{ k.cuts.join(' · ') }}</td>
                    <td class="muted">{{ t('cy.ht.src.' + k.src) }}<template v-if="k.posts"> · {{ t('cy.rb.k.posts', { n: whole(k.posts) }) }}</template></td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.rb { display: grid; gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; }
.row.wrap { flex-wrap: wrap; }
.row.between { justify-content: space-between; }
.grow { flex: 1; }
.top select { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 5px 8px; background: #fff; width: auto; min-width: 140px; max-width: 260px; }
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; }
.tile { background: var(--card, #fff); border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; display: grid; gap: 2px; min-width: 0; align-content: start; }
.tile b { font-size: 24px; font-weight: 600; font-variant-numeric: tabular-nums; line-height: 1.2; }
.tile span { font-size: 13px; color: #4b5563; }
.tile small { font-size: 12px; color: var(--muted); margin-top: 4px; }
.tile small.d-up { color: var(--ok); }
.tile small.d-down { color: var(--bad); }
.tile.plain { background: #faf9f6; }
.tile.warn { background: var(--warn-soft); border-color: #f1d48a; }
.how { margin: 0; max-width: 1100px; }
.cols { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; align-items: start; }
.side, .main { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); min-width: 0; }
@media (min-width: 1100px) { .cols { grid-template-columns: minmax(0, 5fr) minmax(0, 8fr); } }
.card h3 { margin: 0 0 10px; font-size: 15px; }
.card h3 small { font-weight: 400; font-size: 12px; margin-inline-start: 6px; }
.none { margin: 0; padding: 16px 0; text-align: center; }
.note { margin: 10px 0 0; }
.bars { display: grid; gap: 10px; }
.bar { display: grid; grid-template-columns: minmax(96px, 150px) minmax(0, 1fr) 44px; gap: 10px; align-items: center; font-size: 13px; }
.bar .name { display: grid; min-width: 0; }
.bar .name small { font-size: 12px; }
.bar .track { display: block; height: 12px; }
.bar .track i { display: block; height: 100%; min-width: 2px; background: #b93a08; border-radius: 0 4px 4px 0; }
.bar .val, .mix .val { font-variant-numeric: tabular-nums; color: var(--ink); font-size: 13px; white-space: nowrap; }
.two { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.legend { display: inline-flex; align-items: center; gap: 6px; color: #4b5563; }
.legend i { width: 10px; height: 10px; border-radius: 3px; display: inline-block; }
.legend i.out { margin-inline-start: 8px; }
i.own { background: #b93a08; }
i.out { background: #257de0; }
.scroll { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; }
.tbl th, .tbl td { text-align: start; padding: 8px 10px; border-bottom: 1px solid var(--line); vertical-align: middle; }
.tbl th { font-size: 12px; color: var(--muted); font-weight: 600; white-space: nowrap; }
.tbl .num, .cutn { font-variant-numeric: tabular-nums; white-space: nowrap; }
.tbl .num { text-align: end; }
.tbl .cc { margin-inline-start: 6px; font-size: 12px; }
.mix { display: flex; align-items: center; gap: 10px; min-width: 220px; }
.stack { display: flex; gap: 2px; flex: 1; height: 12px; min-width: 120px; }
.stack i { display: block; height: 100%; min-width: 3px; flex-basis: 0; border-radius: 3px; }
</style>
