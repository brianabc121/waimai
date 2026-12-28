<script setup lang="ts">
// 竞价推广 → 推广计划 (docs/MALL_ADS_DESIGN.md §10, mockup 04): a delivery
// brand's campaign. Where it shows (stores nearby, the search with its
// words, in-store services), the most it pays for a click at each, a
// day's budget, the hours, and on the right what the customer sees, the
// quality in points with its three parts (TG24), what the plan as typed
// would have got a day in the last 7 days (TG30) and how a click's price
// comes about. Only the owner starts and changes it (TG14); anyone who
// reads the page may turn it off. The server decides the floors, whether
// a word may be bought, the estimate and every price: the page sends what
// the owner typed and writes what comes back.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post, put } from '../api'
import { exactMinor } from '../amountText'
import { money, t } from '../i18n'
import { latest } from '../retry'
import { type TgEstimate, type TgGuess, type TgKind, type TgPlanInput, type TgPlansPage, type TgWord, hundredths, tgError, tgPart } from '../tg'
import '../tgAd' // the customer's words for the preview (tg.ad.*)
import { clock, dayOf } from './staff/time'
import { useTgWhere } from '../tgWhere'

const props = defineProps<{ brand?: number }>()
const emit = defineEmits<{ (e: 'go', tab: string, brand?: number): void }>()
const where = useTgWhere()
const base = where.base
const page = ref<TgPlansPage | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const ideas = ref<string[]>([])
const reads = latest()
async function load() {
  const fresh = reads.next()
  error.value = ''
  try {
    const [p, i] = await Promise.all([get<TgPlansPage>(`${base}/plans`), get<{ ideas: string[] }>(`${base}/ideas`).catch(() => ({ ideas: [] }))])
    if (fresh()) { page.value = p; ideas.value = i.ideas; pick() }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(load)

const WORDS_MAX = 30
const cur = computed(() => page.value?.currency ?? '')
const m = (v: number) => money(v, cur.value)
const owner = computed(() => where.owner)
const brandID = ref(0)
const brand = computed(() => page.value?.brands.find(b => b.brand_id === brandID.value) ?? null)
const plan = computed(() => brand.value?.plan ?? null)
const floors = computed(() => page.value?.floors ?? { nearby: page.value?.floor ?? null, search: null, services: null })
const anyFloor = computed(() => !!(floors.value.nearby || floors.value.search || floors.value.services))
const saved = computed(() => new Map((plan.value?.words ?? []).map(w => [w.term, w])))
const major = (v: number) => (v / 100).toFixed(2)
const f = reactive({
  nearby: true, bid: '', search: false, words: [] as { term: string; bid: string }[], services: false, sbid: '',
  budget: '', active: true, own: false, spans: [] as { from: string; to: string }[], error: '',
})
// the brand asked for, else the first with a campaign, else the first that may have one
function pick() {
  const bs = page.value?.brands ?? []
  const b = bs.find(x => x.brand_id === (props.brand ?? brandID.value)) ?? bs.find(x => x.plan && !x.chain) ?? bs.find(x => !x.chain) ?? bs[0]
  brandID.value = b?.brand_id ?? 0
  fill()
}
function fill() {
  const p = plan.value, fl = floors.value
  Object.assign(f, {
    nearby: p ? p.nearby_bid > 0 : !!fl.nearby,
    bid: p && p.nearby_bid > 0 ? major(p.nearby_bid) : fl.nearby ? major(fl.nearby.floor) : '',
    search: p ? (p.words ?? []).length > 0 : false,
    words: (p?.words ?? []).map(w => ({ term: w.term, bid: major(w.bid) })),
    services: p ? (p.services_bid ?? 0) > 0 : false,
    sbid: p && p.services_bid > 0 ? major(p.services_bid) : fl.services ? major(fl.services.floor) : '',
    budget: p ? major(p.daily_budget) : fl.nearby ? major(fl.nearby.min_daily) : '',
    active: p ? p.active : true, own: !!p?.hours.length,
    spans: p?.hours.length ? p.hours.map(h => ({ from: h[0], to: h[1] })) : [{ from: '11:00', to: '14:00' }],
    error: '',
  })
}
watch(() => props.brand, b => { if (b && page.value) { brandID.value = b; fill() } })
function choose(id: number) { brandID.value = id; notice.value = ''; fill(); emit('go', 'plan', id) }

// a word as the server keeps it: small letters, one space between words
const term = (s: string) => s.trim().toLowerCase().split(/\s+/).filter(Boolean).join(' ')
function addWord(w = '') {
  if (f.words.length >= WORDS_MAX) return
  f.search = true
  f.words.push({ term: w, bid: floors.value.search ? major(floors.value.search.floor) : '' })
}
function searchTicked() { if (f.search && !f.words.length) addWord() }
const freeIdeas = computed(() => ideas.value.filter(i => !f.words.some(w => term(w.term) === i)).slice(0, 8))

// what the page sends: only the places ticked, the bids as the owner typed them
function input(): TgPlanInput | string {
  const budget = exactMinor(f.budget)
  const bid = f.nearby ? exactMinor(f.bid) : 0, sbid = f.services ? exactMinor(f.sbid) : 0
  const words = f.search ? f.words.filter(w => w.term.trim() || w.bid.trim()).map(w => ({ term: term(w.term), bid: exactMinor(w.bid) ?? 0 })) : []
  if (!budget || bid === null || sbid === null) return t('tg.pl.e_money')
  if (!bid && !sbid && !words.length) return t('tg.pl.e_none')
  const terms = words.map(w => w.term)
  if (words.some(w => !w.term || [...w.term].length > 40 || !w.bid) || new Set(terms).size !== terms.length) return t('tg.pl.e_words')
  if ([bid, sbid, ...words.map(w => w.bid)].some(v => v > budget)) return t('tg.pl.e_money')
  const hours = f.own ? f.spans.map(s => [s.from, s.to]) : []
  return { active: f.active, daily_budget: budget, nearby_bid: bid, services_bid: sbid, words, hours }
}

// the estimate and the points, as the owner types (TG24, TG30)
const guess = ref<TgEstimate | null>(null)
const guesses = latest()
let timer: ReturnType<typeof setTimeout> | undefined, guessed = 0
watch(() => [brandID.value, f.nearby, f.bid, f.search, f.services, f.sbid, f.budget, f.words.map(w => w.term + '=' + w.bid).join('|')], () => {
  clearTimeout(timer)
  // another brand's estimate says nothing about this one
  if (brandID.value !== guessed) { guessed = brandID.value; guesses.next(); guess.value = null }
  timer = setTimeout(async () => {
    const body = input(), b = brand.value
    // nothing to estimate while it is not filled in: not the last one either
    if (typeof body === 'string' || !b) { guesses.next(); guess.value = null; return }
    const fresh = guesses.next()
    try {
      const g = await post<TgEstimate>(`${base}/plans/${b.brand_id}/estimate`, body)
      if (fresh()) guess.value = g
    } catch { if (fresh()) guess.value = null }
  }, 350)
})
const placeOf = (kind: TgKind, w = '') => guess.value?.places.find(g => g.kind === kind && (g.term ?? '') === term(w)) ?? null
const qOf = ref<{ kind: TgKind; term: string }>({ kind: 'nearby', term: '' })
const qPlace = computed(() => placeOf(qOf.value.kind, qOf.value.term) ?? guess.value?.places[0] ?? null)
const qLabel = (g: TgGuess) => g.kind === 'search' ? `“${g.term}”` : t(g.kind === 'nearby' ? 'tg.pl.nearby' : 'tg.pl.services')
const pct = (c: number, s: number) => s > 0 ? `${(c / s * 100).toFixed(1)}%` : '—'
function line(g: TgGuess | null): string {
  if (!g) return ''
  if (g.short) return t('tg.g.short')
  const med = g.median != null ? t('tg.g.median', { v: m(g.median) }) : t('tg.g.no_median')
  return `${med} · ${t('tg.g.clicks', { lo: g.low, hi: g.high })}`
}
function wordState(w: { term: string }): { cls: string; text: string; why: string; alias: string } {
  const s: TgWord | undefined = saved.value.get(term(w.term))
  if (!s) return { cls: '', text: t('tg.w.s.new'), why: '', alias: '' }
  const why = s.status === 'review' ? t('tg.w.why.review', { w: s.term })
    : s.status === 'refused' ? (s.why === 'platform' ? t('tg.w.why.platform', { s: s.note }) : t('tg.w.why.' + s.why)) : ''
  return { cls: s.status, text: t('tg.w.s.' + s.status), why, alias: s.alias?.length ? t('tg.w.alias', { s: s.alias.join('、') }) : '' }
}

const clockRe = /^([01]\d|2[0-3]):[0-5]\d$/
async function save() {
  const b = brand.value
  if (!b || busy.value) return
  f.error = ''; notice.value = ''
  const body = input()
  if (typeof body === 'string') { f.error = body; return }
  if (body.hours.some(h => !clockRe.test(h[0]) || !clockRe.test(h[1]) || h[0] >= h[1])) { f.error = t('tg.pl.e_hours'); return }
  const most = Math.max(body.nearby_bid, body.services_bid, ...body.words.map(w => w.bid))
  if (!confirm(t('tg.pl.confirm', { b: m(body.daily_budget), v: m(most) }))) return
  busy.value = true
  try {
    page.value = await put<TgPlansPage>(`${base}/plans/${b.brand_id}`, body)
    fill(); notice.value = t('tg.pl.saved')
  } catch (e) {
    const d = e instanceof ApiError ? e.details : undefined
    f.error = tgError(e, () => m(Number(d?.floor ?? d?.least ?? 0)))
  } finally { busy.value = false }
}
async function stop() {
  const b = brand.value
  if (!b || busy.value || !confirm(t('tg.o.stop_ask', { b: b.brand_name }))) return
  busy.value = true; error.value = ''
  try { page.value = await post<TgPlansPage>(`${base}/plans/${b.brand_id}/stop`); fill() } catch (e) { error.value = tgError(e); await load() } finally { busy.value = false }
}
const last = computed(() => plan.value ? `${dayOf(plan.value.updated_at, page.value!.timezone)} ${clock(plan.value.updated_at, page.value!.timezone)}` : '')
const stateText = computed(() => !plan.value ? t('tg.s.none') : !plan.value.active ? t('tg.s.off') : plan.value.paused ? t('tg.s.paused') : t('tg.s.on'))
const leastDaily = computed(() => Math.max(0, ...[f.nearby && floors.value.nearby, f.search && floors.value.search, f.services && floors.value.services]
  .filter(x => !!x).map(x => (x as { min_daily: number }).min_daily)))
</script>

<template>
  <div class="cols" data-testid="tg-plan">
    <div class="stack">
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="page && !anyFloor" class="banner warn" data-testid="tg-plan-not-here">{{ t('tg.n.not_here') }}</div>
      <div v-else-if="page && !page.on" class="banner warn">{{ t('tg.n.country_off') }}</div>
      <div v-if="page?.blocked" class="banner bad" data-testid="tg-plan-blocked">{{ page.blocked.until
        ? t('tg.n.blocked_until', { d: dayOf(page.blocked.until, page.timezone), s: page.blocked.note }) : t('tg.n.blocked', { s: page.blocked.note }) }}</div>
      <div v-if="page && !owner" class="banner warn" data-testid="tg-plan-owner">{{ t('tg.pl.owner') }}</div>
      <form v-if="page && brand" class="ox-panel stack" @submit.prevent="save">
        <div class="ox-panel-h row between">
          <h2>{{ t('tg.pl.title', { b: brand.brand_name }) }} <span class="tag" :class="{ ok: plan?.active && !plan.paused, bad: plan?.paused }" data-testid="tg-plan-state">{{ stateText }}</span></h2>
          <small v-if="last" class="muted">{{ t('tg.pl.last', { d: last }) }}</small>
        </div>
        <div v-if="plan?.paused" class="banner bad">{{ t('tg.n.paused', { b: brand.brand_name, s: plan.pause_note }) }}</div>
        <fieldset :disabled="!owner || busy" class="steps">
          <section>
            <h3><i>1</i>{{ t('tg.pl.brand') }}</h3>
            <div class="row" style="gap:10px;flex-wrap:wrap">
              <select :value="brandID" data-testid="tg-plan-brand" @change="choose(Number(($event.target as HTMLSelectElement).value))">
                <option v-for="b in page.brands" :key="b.brand_id" :value="b.brand_id" :disabled="b.chain">{{ b.brand_name }}{{ b.chain ? ' · ' + t('tg.o.chain') : '' }}</option>
              </select>
              <span class="s">{{ t('tg.o.plans_hint') }}</span>
            </div>
          </section>
          <section>
            <h3><i>2</i>{{ t('tg.pl.where') }}</h3>
            <!-- stores nearby -->
            <label class="check"><input v-model="f.nearby" type="checkbox" :disabled="!floors.nearby" data-testid="tg-plan-nearby" /> <b>{{ t('tg.pl.nearby') }}</b> <span class="s">{{ t('tg.pl.nearby_hint') }}</span></label>
            <div v-if="f.nearby" class="row in" style="gap:10px;flex-wrap:wrap">
              <label class="money">{{ cur }}<input v-model="f.bid" inputmode="decimal" data-testid="tg-plan-bid" /></label>
              <span class="s" data-testid="tg-plan-guess-nearby"><template v-if="floors.nearby">{{ t('tg.pl.floor', { v: m(floors.nearby.floor) }) }}</template><template v-if="placeOf('nearby')"> · {{ line(placeOf('nearby')) }}</template></span>
            </div>
            <!-- the search, with its words -->
            <label class="check"><input v-model="f.search" type="checkbox" :disabled="!floors.search" data-testid="tg-plan-search" @change="searchTicked" />
              <b>{{ t('tg.pl.search') }}</b> <span class="s">{{ t('tg.pl.search_hint') }}</span></label>
            <div v-if="f.search" class="in stack" style="gap:8px">
              <div class="table-wrap">
                <table class="ox-table words" data-testid="tg-plan-words">
                  <thead><tr><th>{{ t('tg.w.c.term') }}</th><th>{{ t('tg.w.c.bid') }}</th><th>{{ t('tg.w.c.q') }}</th><th class="r">{{ t('tg.w.c.avg') }}</th>
                    <th class="r">{{ t('tg.w.c.clicks') }}</th><th>{{ t('tg.w.c.state') }}</th><th></th></tr></thead>
                  <tbody>
                    <tr v-for="(w, i) in f.words" :key="i" :class="{ gone: wordState(w).cls === 'refused' }" data-testid="tg-plan-word" :data-term="term(w.term)">
                      <td><input v-model="w.term" class="term" maxlength="40" :placeholder="t('tg.w.placeholder')" data-testid="tg-plan-word-term" /></td>
                      <td><label class="money sm">{{ cur }}<input v-model="w.bid" inputmode="decimal" data-testid="tg-plan-word-bid" /></label></td>
                      <td><span v-if="placeOf('search', w.term)?.points" class="pts" data-testid="tg-plan-word-points">
                        <i v-for="k in 10" :key="k" :class="{ on: k <= placeOf('search', w.term)!.points }"></i> {{ placeOf('search', w.term)!.points }}/10</span><span v-else class="s">—</span></td>
                      <td class="r">{{ placeOf('search', w.term)?.week_avg != null ? m(placeOf('search', w.term)!.week_avg!) : '—' }}</td>
                      <td class="r">{{ placeOf('search', w.term)?.week_clicks || '—' }}</td>
                      <td><span class="tag" :class="wordState(w).cls" data-testid="tg-plan-word-state">{{ wordState(w).text }}</span>
                        <span v-if="wordState(w).why" class="s why">{{ wordState(w).why }}</span>
                        <span v-if="wordState(w).alias" class="s why">{{ wordState(w).alias }}</span></td>
                      <td><button type="button" class="x" :aria-label="t('tg.w.remove')" @click="f.words.splice(i, 1)">×</button></td>
                    </tr>
                    <tr v-if="!f.words.length"><td colspan="7" class="s">{{ t('tg.w.none') }}</td></tr>
                  </tbody>
                </table>
              </div>
              <div class="row" style="gap:6px;flex-wrap:wrap;align-items:center">
                <button type="button" class="btn small" :disabled="f.words.length >= WORDS_MAX" data-testid="tg-plan-word-add" @click="addWord()">＋ {{ t('tg.w.add') }}</button>
                <template v-if="freeIdeas.length"><span class="s">{{ t('tg.w.ideas') }}</span>
                  <button v-for="i in freeIdeas" :key="i" type="button" class="idea" data-testid="tg-plan-idea" @click="addWord(i)">{{ i }}</button></template>
                <span class="s">· <template v-if="floors.search">{{ t('tg.w.floor', { v: m(floors.search.floor) }) }} · </template>{{ t('tg.w.max', { n: WORDS_MAX }) }}</span>
              </div>
              <p class="s" style="margin:0">{{ t('tg.w.rules') }}</p>
            </div>
            <!-- in-store services -->
            <label class="check"><input v-model="f.services" type="checkbox" :disabled="!floors.services" data-testid="tg-plan-services" /> <b>{{ t('tg.pl.services') }}</b> <span class="s">{{ t('tg.pl.services_hint') }}</span></label>
            <div v-if="f.services" class="row in" style="gap:10px;flex-wrap:wrap">
              <label class="money">{{ cur }}<input v-model="f.sbid" inputmode="decimal" data-testid="tg-plan-sbid" /></label>
              <span class="s" data-testid="tg-plan-guess-services"><template v-if="floors.services">{{ t('tg.pl.floor', { v: m(floors.services.floor) }) }}</template><template v-if="placeOf('services')"> · {{ line(placeOf('services')) }}</template></span>
            </div>
          </section>
          <section>
            <h3><i>3</i>{{ t('tg.pl.budget') }}</h3>
            <div class="row" style="gap:10px;flex-wrap:wrap">
              <label class="money">{{ cur }}<input v-model="f.budget" inputmode="decimal" data-testid="tg-plan-budget" /></label>
              <span v-if="leastDaily" class="s">{{ t('tg.pl.budget_hint', { v: m(leastDaily) }) }}</span>
            </div>
          </section>
          <section>
            <h3><i>4</i>{{ t('tg.pl.when') }}</h3>
            <div class="row" style="gap:14px;flex-wrap:wrap;align-items:center">
              <label class="check"><input v-model="f.own" type="radio" :value="false" data-testid="tg-plan-open-hours" /> {{ t('tg.pl.all_hours') }}</label>
              <label class="check"><input v-model="f.own" type="radio" :value="true" data-testid="tg-plan-own-hours" /> {{ t('tg.pl.own_hours') }}</label>
              <template v-if="f.own">
                <span v-for="(s, i) in f.spans" :key="i" class="span" data-testid="tg-plan-span">
                  <input v-model="s.from" type="time" step="60" /> – <input v-model="s.to" type="time" step="60" />
                  <button v-if="f.spans.length > 1" type="button" class="x" @click="f.spans.splice(i, 1)">×</button>
                </span>
                <button v-if="f.spans.length < 3" type="button" class="btn small" @click="f.spans.push({ from: '17:00', to: '21:00' })">+ {{ t('tg.pl.add_span') }}</button>
              </template>
            </div>
            <p class="s">{{ t('tg.pl.hours_hint') }}</p>
          </section>
          <section>
            <h3><i>5</i>{{ t('tg.pl.save') }}</h3>
            <label class="check"><input v-model="f.active" type="checkbox" data-testid="tg-plan-active" /> {{ t('tg.pl.active') }}</label>
          </section>
        </fieldset>
        <div v-if="f.error" class="banner bad" data-testid="tg-plan-error">{{ f.error }}</div>
        <div v-if="notice" class="banner ok" data-testid="tg-plan-notice">{{ notice }}</div>
        <div class="row" style="gap:8px">
          <button class="btn primary" :disabled="!owner || busy || !anyFloor" data-testid="tg-plan-save">{{ t('tg.pl.save') }}</button>
          <button v-if="plan?.active" type="button" class="btn" :disabled="busy" data-testid="tg-plan-stop" @click="stop">{{ t('tg.o.stop') }}</button>
        </div>
      </form>
    </div>

    <aside v-if="page && brand" class="stack">
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.pl.preview') }}</h2></div>
        <div class="preview" data-testid="tg-plan-preview">
          <div class="ph"></div>
          <div><b><span class="ad">{{ t('tg.ad.label') }}<i>i</i></span>{{ brand.brand_name }}</b>
            <div class="s"><span v-if="brand.rating != null && !brand.rating_made" class="rate">★ {{ brand.rating.toFixed(1) }}</span></div></div>
        </div>
        <p class="s" style="margin:0">{{ t('tg.pl.preview_hint') }}</p>
      </div>
      <div class="ox-panel stack" data-testid="tg-plan-quality">
        <div class="ox-panel-h"><h2>{{ t('tg.q.title', { p: qPlace?.points ?? '—' }) }}</h2></div>
        <div v-if="(guess?.places.length ?? 0) > 1" class="row" style="gap:6px;flex-wrap:wrap">
          <span class="s">{{ t('tg.q.of') }}</span>
          <button v-for="g in guess!.places" :key="g.kind + (g.term ?? '')" type="button" class="idea" :class="{ on: qPlace === g }"
            @click="qOf = { kind: g.kind, term: g.term ?? '' }">{{ qLabel(g) }}</button>
        </div>
        <dl v-if="qPlace" class="q">
          <dt>{{ t('tg.pl.q_e') }}</dt><dd><span class="tag" :class="tgPart(qPlace.e)">{{ t('tg.q.' + tgPart(qPlace.e)) }}</span>
            <span class="s">{{ brand.rating_made ? t('tg.pl.q_e_made') : qPlace.e ? t('tg.pl.q_e_hint', { v: brand.rating?.toFixed(1) ?? '—', e: hundredths(qPlace.e) }) : t('tg.pl.q_e_low') }}</span>
            <small v-if="qPlace.e <= 100" class="tip">{{ t('tg.q.tip_e') }}</small></dd>
          <dt>{{ t('tg.pl.q_c') }}</dt><dd><span class="tag" :class="tgPart(qPlace.c)">{{ t('tg.q.' + tgPart(qPlace.c)) }}</span>
            <span class="s">{{ qPlace.rate ? t('tg.q.c_hint', { v: pct(qPlace.rate.clicks, qPlace.rate.shows), a: pct(qPlace.rate.city_clicks, qPlace.rate.city_shows), c: hundredths(qPlace.c) }) : t('tg.q.c_new') }}</span>
            <small v-if="qPlace.c < 100" class="tip">{{ t('tg.q.tip_c') }}</small></dd>
          <dt>{{ t('tg.q.r') }}</dt><dd><span class="tag" :class="tgPart(qPlace.r)">{{ t('tg.q.' + tgPart(qPlace.r)) }}</span>
            <span class="s">{{ qPlace.kind !== 'search' ? t('tg.q.r_near') : qPlace.r > 100 ? t('tg.q.r_goods', { w: qPlace.term ?? '' }) : t('tg.q.r_word') }}</span>
            <small v-if="qPlace.kind === 'search' && qPlace.r <= 100" class="tip">{{ t('tg.q.tip_r') }}</small></dd>
        </dl>
        <p v-if="qPlace && qPlace.q" class="sum">{{ t('tg.q.sum', { e: hundredths(qPlace.e), c: hundredths(qPlace.c), r: hundredths(qPlace.r), q: hundredths(qPlace.q) }) }}</p>
      </div>
      <div class="ox-panel stack" data-testid="tg-plan-estimate">
        <div class="ox-panel-h"><h2>{{ t('tg.g.title') }}</h2></div>
        <dl v-if="guess" class="est">
          <dt>{{ t('tg.g.c') }}</dt><dd data-testid="tg-plan-estimate-clicks">{{ t('tg.g.n', { lo: guess.low, hi: guess.high }) }}</dd>
          <dt>{{ t('tg.g.s') }}</dt><dd>{{ m(guess.spend_low) }}–{{ m(guess.spend_high) }}</dd>
        </dl>
        <p class="s" style="margin:0">{{ t('tg.g.foot', { n: guess?.days ?? 7 }) }}</p>
      </div>
      <div class="ox-panel stack">
        <div class="ox-panel-h"><h2>{{ t('tg.pl.how') }}</h2></div>
        <p class="how">{{ t('tg.pl.how_1') }}</p>
        <p class="how">{{ t('tg.pl.how_2') }}</p>
        <p class="s" style="margin:0">{{ t('tg.pl.how_3') }}</p>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 16px; align-items: start; }
@media (max-width: 1000px) { .cols { grid-template-columns: 1fr; } }
.steps { border: 0; padding: 0; margin: 0; display: grid; gap: 0; min-width: 0; }
.steps section { padding: 12px 0; border-top: 1px dashed var(--line); display: grid; gap: 8px; }
.steps section:first-child { border-top: 0; padding-top: 0; }
.steps h3 { font-size: 15.5px; margin: 0; display: flex; align-items: center; gap: 8px; }
.steps h3 i { font-style: normal; width: 22px; height: 22px; border-radius: 50%; background: #9a2a1c; color: #fff; font-size: 12.5px; display: inline-grid; place-items: center; }
.in { padding-inline-start: 26px; }
.s { color: var(--muted); font-size: 12.5px; }
.check { display: inline-flex; gap: 6px; align-items: center; font-size: 14px; flex-wrap: wrap; }
.money { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 8px; padding: 0 0 0 10px; font-size: 13px; color: var(--muted); background: #fff; }
.money input { border: 0; width: 110px; height: 36px; font-size: 15px; outline: none; background: transparent; }
.money.sm input { width: 70px; height: 30px; font-size: 14px; }
.table-wrap { overflow-x: auto; }
.words { min-width: 640px; }
.words td { vertical-align: middle; }
.words .term { width: 120px; height: 30px; border: 1px solid var(--line); border-radius: 6px; padding: 0 8px; font: inherit; }
.words tr.gone .term { text-decoration: line-through; color: var(--muted); }
.words .why { display: block; margin-top: 2px; max-width: 220px; }
.words .r, th.r { text-align: end; }
.pts { display: inline-flex; align-items: center; gap: 1px; font-size: 12.5px; white-space: nowrap; }
.pts i { width: 6px; height: 12px; border-radius: 1px; background: #e6dccd; }
.pts i.on { background: #2f7d4f; }
.tag.ok, .tag.above { background: #e5f3e9; color: #22663d; }
.tag.review, .tag.below { background: #fbefd8; color: #8a5a12; }
.tag.refused { background: #fbe4df; color: #8a1f17; }
.tag.avg { background: #efe9df; color: #5b4636; }
.x { border: 0; background: none; cursor: pointer; color: #8a1f17; font-size: 16px; }
.idea { border: 1px solid #e3b4a4; background: #fdf1ec; color: #7a2a1c; border-radius: 16px; padding: 2px 10px; font: inherit; font-size: 12.5px; cursor: pointer; }
.idea.on { background: #9a2a1c; border-color: #9a2a1c; color: #fff; }
.span { display: inline-flex; align-items: center; gap: 4px; padding: 2px 6px; border: 1px solid #e3b4a4; border-radius: 16px; background: #fdf1ec; }
.span input { border: 0; background: transparent; font: inherit; }
.span .x { font-size: 15px; }
.preview { display: grid; grid-template-columns: 64px 1fr; gap: 10px; align-items: center; border: 1px solid var(--line); border-radius: 12px; padding: 10px; box-shadow: inset 4px 0 0 #9a2a1c; }
.preview .ph { width: 64px; height: 64px; border-radius: 10px; background: #efe5d6; }
.preview .ad { display: inline-flex; align-items: center; gap: 3px; font-size: 11px; font-weight: 600; padding: 0 4px 0 6px; margin-inline-end: 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; vertical-align: 2px; }
.preview .ad i { font-style: normal; font-size: 9px; width: 11px; height: 11px; line-height: 9px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.preview .rate { color: #9a2a1c; font-weight: 700; }
.q { display: grid; grid-template-columns: auto 1fr; gap: 8px 12px; margin: 0; font-size: 13.5px; }
.q dt { color: #5b4636; } .q dd { margin: 0; display: flex; flex-wrap: wrap; gap: 4px 6px; align-items: center; }
.q .tip { flex-basis: 100%; color: #8a5a12; font-size: 12px; }
.sum { margin: 0; font-family: ui-monospace, monospace; font-size: 12.5px; color: #5b4636; }
.est { display: grid; grid-template-columns: 1fr auto; gap: 6px; margin: 0; font-size: 14px; }
.est dd { margin: 0; font-weight: 700; text-align: end; }
.how { margin: 0; font-size: 13.5px; line-height: 1.55; }
</style>
