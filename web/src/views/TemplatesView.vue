<script setup lang="ts">
// The store page's templates (docs/STORE_THEME_DESIGN.md §7.1, mockup 06):
// "in use" has a card for each way in (delivery, the table's QR menu, the
// tablet) and for each brand's delivery page: the template and colour scheme
// guests see, when it was published, a draft not yet published, and the
// history of the last 20, each of which can be gone back to. "Design" opens
// the editor (themes/ThemeEditor.vue), "Change template" the market. The
// store's logo and cover are the store's own, in Settings (Q5).
// The market (§7.1, mockup 03) lists the templates made for what the store
// sells and the way in, by industry (the store's own first), suggested or by
// how many stores use them; a card opens the template's page
// (themes/ThemeDetail.vue), where it is seen with the store's own goods.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post, put } from '../api'
import { latest } from '../retry'
import { t, whenText } from '../i18n'
import { session } from '../session'
import type { Brand, Channel, ChannelTheme, ThemeDef, ThemeFit, ThemeHistoryEntry, ThemeLook, ThemeVolunteering } from '../types'
import { changesText, learnPresets, presetName, schemeName, themeErr, themeName, themeOfficial, themeShot, themeSummary, themeText } from './themes/catalog'
import { covers, industryOf, INDUSTRY_KEYS, marketList, offeredPresets, type Industry, type MarketSort } from './themes/market'
import { filledLook, lookChanges } from './themes/themeLook'
import './themes/editor.css' // the switch

interface Card { key: string; brand: Brand | null; ct: ChannelTheme }
const bid = session.branchId!
const route = useRoute()
const router = useRouter()
const cards = ref<Card[]>([])
const brands = ref<Brand[]>([])
const themes = ref<ThemeDef[]>([])
const versionOf = (l: ThemeLook) => l.version || themes.value.find(d => d.key === l.theme)?.version || ''
const error = ref('')
const notice = ref('')
const busy = ref(false)
// the card whose history is open, and its history
const open = ref<Card | null>(null)
const history = ref<ThemeHistoryEntry[]>([])

const brandQ = (b: Brand | null) => (b ? `?brand=${b.id}` : '')
async function load() {
  // a brand of the store has its own delivery page (Q6); the dine-in ways
  // in are the store's
  try { brands.value = (await get<{ brands: Brand[] }>(`/merchant/branches/${bid}/brands`)).brands } catch { /* none */ }
  const main = await get<{ channels: ChannelTheme[]; themes: ThemeDef[]; volunteer: ThemeVolunteering }>(`/merchant/branches/${bid}/themes`)
  themes.value = main.themes
  learnPresets(main.themes)
  volunteer.value = main.volunteer
  const list: Card[] = main.channels.map(ct => ({ key: `0-${ct.channel}`, brand: null, ct }))
  // The store's own cards are shown at once; a brand whose page could not be
  // read is left out and said, it does not empty the page (review 21f1e0c F04-8).
  cards.value = [...list]
  let failed: unknown = null
  for (const b of brands.value.filter(b => !b.is_main && b.status === 'active' && b.delivery)) {
    try {
      const r = await get<{ channels: ChannelTheme[] }>(`/merchant/branches/${bid}/themes${brandQ(b)}`)
      const ct = r.channels.find(c => c.channel === 'delivery')
      if (ct) list.push({ key: `${b.id}-delivery`, brand: b, ct })
    } catch (e) { failed = e }
  }
  cards.value = list
  if (failed) error.value = themeErr(failed)
  if (open.value) {
    open.value = list.find(c => c.key === open.value?.key) ?? null
    if (open.value) await loadHistory(open.value)
  }
}
onMounted(() => load().catch(e => { error.value = themeErr(e) }))

// ---- the two tabs ----
const tab = computed(() => route.query.tab === 'market' ? 'market' : 'mine')
function goTab(to: 'mine' | 'market', query: Record<string, string> = {}) {
  // what one tab said is not left over the other (review 21f1e0c F04-11)
  error.value = ''; notice.value = ''
  void router.replace({ query: to === 'market' ? { tab: 'market', ...query } : {} })
}
const changeTo = (c: Card) => goTab('market', { channel: c.ct.channel, ...(c.brand ? { brand: String(c.brand.id) } : {}) })

// ---- the market ----
// a brand of the store picks for its delivery page only (Q6)
const mBrand = computed(() => brands.value.find(b => b.id === Number(route.query.brand) && !b.is_main) ?? null)
const mChannels = computed<Channel[]>(() => mBrand.value ? ['delivery'] : ['delivery', 'qr', 'ipad'])
const mChannel = computed<Channel>(() => mChannels.value.find(c => c === route.query.channel) ?? 'delivery')
const setQuery = (q: Record<string, string | undefined>) => void router.replace({ query: { ...route.query, ...q } })
const fit = ref<ThemeFit | null>(null)
const mine = computed(() => industryOf(fit.value?.business_type ?? ''))
// 'mine': the store's own industry, suggested
const industry = ref<Industry | 'all' | 'mine'>('all')
const search = ref('')
const sort = ref<MarketSort>('rec')
let picked = false
// The fit is asked for the store first and again once the brand of the link
// is known: only the answer to the last question is used, or the store's
// could be shown under "picking for the brand" (review 21f1e0c F04-4).
const fitTurn = latest()
let fitFailed = false
watch([tab, () => mBrand.value?.id ?? 0], async ([tb, brand]) => {
  if (tb !== 'market') return
  const asked = fitTurn.next()
  try {
    const got = await get<ThemeFit>(`/merchant/branches/${bid}/theme-fit${brand ? `?brand=${brand}` : ''}`)
    if (!asked()) return
    fit.value = got
    if (!picked) industry.value = mine.value ? 'mine' : 'all'
    // the fit's own error goes once it is read (F04-11)
    if (fitFailed) { fitFailed = false; error.value = '' }
  } catch (e) { if (asked()) { fitFailed = true; error.value = themeErr(e) } }
}, { immediate: true })
function pickIndustry(i: Industry | 'all' | 'mine') { picked = true; industry.value = i }
const store = computed(() => ({ businessType: fit.value?.business_type ?? '', kinds: fit.value?.kinds ?? ['goods'] }))
const market = computed(() => marketList(themes.value, {
  industry: industry.value === 'mine' ? (mine.value || 'all') : industry.value, channel: mChannel.value, text: search.value, sort: sort.value,
}, store.value, d => themeText(d.key)))
const forStore = computed(() => themes.value.filter(d => covers(d, store.value.kinds) && d.channels.includes(mChannel.value)).length)
// the card of the way in being picked for (the store's, or the brand's)
const mCard = computed(() => cards.value.find(c => c.key === `${mBrand.value?.id ?? 0}-${mChannel.value}`) ?? null)
const inUse = (d: ThemeDef) => mCard.value?.ct.published.theme === d.key
const detailTo = (d: ThemeDef) => ({ path: `/merchant/templates/market/${d.key}`,
  query: { channel: mChannel.value, ...(mBrand.value ? { brand: String(mBrand.value.id) } : {}) } })
const dots = (d: ThemeDef) => offeredPresets(d.presets).slice(0, 4).map(p => String(p.tokens.brand ?? ''))
// 抢先用新模板 (§8.6, §17.14): the owner asks to be picked for the trials
const volunteer = ref<ThemeVolunteering | null>(null)
// A save that failed puts the switch back: the box the owner flipped stays
// flipped by itself, as the value it is drawn from did not change (review
// 21f1e0c F04-5).
async function setVolunteer(box: HTMLInputElement) {
  const on = box.checked
  error.value = ''; notice.value = ''
  try {
    await put(`/merchant/branches/${bid}/theme-volunteer`, { on })
    volunteer.value = { coming: volunteer.value?.coming ?? [], on }
    if (on) notice.value = t('tm.vol.done_on')
  } catch (e) { box.checked = !!volunteer.value?.on; error.value = themeErr(e) }
}

const title = (c: Card) => c.brand ? t('tm.card.brand', { name: c.brand.name, channel: t('ch.' + c.ct.channel) }) : t('ch.' + c.ct.channel)
const editTo = (c: Card) => ({ path: `/merchant/templates/edit/${c.ct.channel}`, query: c.brand ? { brand: String(c.brand.id) } : {} })
// what changed between two looks, each with the settings its template has by
// now: one put in the template since is not a change the owner made
const full = (l: ThemeLook, ch: Channel) => { const d = themes.value.find(x => x.key === l.theme); return d ? filledLook(d, l, ch) : l }
const draftText = (c: Card) => c.ct.draft ? changesText(lookChanges(full(c.ct.published, c.ct.channel), full(c.ct.draft, c.ct.channel)), c.ct.draft.theme) : ''

async function loadHistory(c: Card) {
  history.value = (await get<{ history: ThemeHistoryEntry[] }>(`/merchant/branches/${bid}/themes/${c.ct.channel}/history${brandQ(c.brand)}`)).history
}
async function toggleHistory(c: Card) {
  error.value = ''; notice.value = ''
  if (open.value?.key === c.key) { open.value = null; return }
  try { await loadHistory(c); open.value = c } catch (e) { error.value = themeErr(e) }
}
// what each published one changed from the one before it (the oldest kept
// one may have had one before it that is no longer kept)
const rows = computed(() => history.value.map((h, i) => {
  const prev = history.value[i + 1]?.look ?? null
  let what: string
  if (h.restored_from) {
    const from = history.value.find(x => x.id === h.restored_from)
    what = from ? t('tm.chg.restored', { when: whenText(from.published_at) }) : t('tm.chg.restored_old')
  } else if (!prev && history.value.length >= 20) what = presetName(h.look.theme, h.look.preset)
  else what = changesText(lookChanges(prev && full(prev, open.value!.ct.channel), full(h.look, open.value!.ct.channel)), h.look.theme)
  return { h, what, name: `${themeName(h.look.theme)} ${versionOf(h.look)}`.trim() }
}))
async function restore(h: ThemeHistoryEntry) {
  const c = open.value
  if (!c || !confirm(t('tm.hist.restore_q', { when: whenText(h.published_at) }))) return
  busy.value = true; error.value = ''; notice.value = ''
  try {
    await post(`/merchant/branches/${bid}/themes/${c.ct.channel}/history/${h.id}/restore${brandQ(c.brand)}`)
    await load()
    notice.value = t('tm.hist.restored')
  } catch (e) { error.value = e instanceof ApiError && e.code === 'THEME_PRESET_GONE' ? t('tm.hist.preset_gone') : themeErr(e) }
  busy.value = false
}
</script>

<template>
  <div class="page">
    <h1 style="margin-bottom:12px">{{ t('templates') }}</h1>
    <div class="ox-tabs" style="margin-bottom:14px">
      <button :class="{ on: tab === 'mine' }" data-tab="mine" @click="goTab('mine')">{{ t('tm.tab.mine') }}</button>
      <button :class="{ on: tab === 'market' }" data-tab="market" @click="goTab('market')">{{ t('tm.tab.market') }}</button>
    </div>
    <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin-bottom:12px" data-test="tpl-notice">{{ notice }}</div>

    <template v-if="tab === 'mine'">
    <div class="cards">
      <div v-for="c in cards" :key="c.key" class="card tcard" :data-card="c.key" :data-channel="c.brand ? undefined : c.ct.channel">
        <div class="row between" style="gap:8px">
          <h2 class="row" style="gap:8px;margin:0">{{ title(c) }}
            <span v-if="c.ct.draft" class="tag warn" data-test="has-draft">{{ t('tm.card.draft') }}</span>
            <span v-if="c.ct.hq" class="tag" :class="{ hq: c.ct.hq === 'lock' }" :data-hq="c.ct.hq">{{ t('tm.hq.' + c.ct.hq) }}</span></h2>
          <span class="small muted">{{ c.ct.published_at && (c.ct.own || !c.brand) ? t('tm.card.published', { when: whenText(c.ct.published_at) }) : t('tm.card.never') }}</span>
        </div>
        <div class="row" style="gap:14px;align-items:flex-start">
          <img v-if="themeShot(c.ct.published.theme)" :src="themeShot(c.ct.published.theme)" alt="" class="shot" :class="c.ct.channel" />
          <div class="stack" style="gap:4px;min-width:0">
            <div><b>{{ themeName(c.ct.published.theme) }}</b> <span class="muted small">{{ versionOf(c.ct.published) }}</span></div>
            <div data-test="scheme">{{ t('tm.card.scheme', { name: schemeName(c.ct.published.theme, c.ct.published.preset, c.ct.channel) }) }}</div>
            <div v-if="c.ct.published.tokens && Object.keys(c.ct.published.tokens).length" class="small muted">{{ changesText(lookChanges({ ...c.ct.published, tokens: {} }, c.ct.published), c.ct.published.theme) }}</div>
            <div v-if="c.brand && !c.ct.own" class="small muted">{{ t('tm.card.same') }}</div>
            <div v-if="c.ct.draft" class="small draft" data-test="draft-text">{{ t('tm.card.draft_is', { changes: draftText(c) }) }}</div>
          </div>
        </div>
        <p v-if="c.ct.closed" class="banner warn small" data-test="closed">{{ t('tm.card.closed') }}</p>
        <p v-if="c.ct.hq" class="small muted hq-note" data-test="hq-note">{{ t('tm.hq.' + c.ct.hq + '_card') }}</p>
        <div class="row wrap" style="gap:8px">
          <router-link class="btn primary" :to="editTo(c)" data-test="edit">{{ t('tm.card.edit') }}</router-link>
          <button data-help="tm-change" v-if="c.ct.hq !== 'lock'" class="btn" data-test="change" @click="changeTo(c)">{{ t('tm.card.change') }}</button>
          <button class="btn" data-test="history" @click="toggleHistory(c)">{{ open?.key === c.key ? t('tm.card.hide') : t('tm.card.history') }}</button>
        </div>
      </div>
    </div>

    <div v-if="open" class="card" style="margin-top:16px" data-test="history-list">
      <div class="row" style="gap:10px;align-items:baseline;margin-bottom:6px">
        <h2 style="margin:0">{{ t('tm.hist.title', { channel: title(open) }) }}</h2><span class="small muted">{{ t('tm.hist.kept') }}</span>
      </div>
      <p v-if="!rows.length" class="muted">{{ t('tm.hist.none') }}</p>
      <table v-else class="hist">
        <tr v-for="(r, i) in rows" :key="r.h.id" :data-hist="r.h.id">
          <td class="nowrap">{{ whenText(r.h.published_at) }}</td>
          <td class="nowrap">{{ r.h.by || t('tm.hist.someone') }}</td>
          <td>{{ r.name }} · {{ r.what }}</td>
          <td class="right nowrap">
            <span v-if="i === 0 && (open.ct.own || !open.brand)" class="tag ok">{{ t('tm.hist.now') }}</span>
            <button v-else-if="open.ct.hq !== 'lock'" class="btn small" :disabled="busy" data-test="restore" @click="restore(r.h)">{{ t('tm.hist.restore') }}</button>
          </td>
        </tr>
      </table>
    </div>

    <p class="small muted" style="margin-top:16px" data-test="pics-moved">{{ t('tm.ed.pics') }}
      <router-link :to="{ path: '/merchant/settings', hash: '#set-pictures' }">{{ t('tm.ed.pics_go') }} ›</router-link></p>
    </template>

    <div v-else class="stack" style="gap:12px" data-test="market">
      <div v-if="mCard?.ct.hq === 'lock'" class="banner warn" data-test="market-locked">{{ t('tm.hq.lock_market', { channel: t('ch.' + mChannel) }) }}</div>
      <div v-if="mBrand" class="banner" data-test="market-brand">{{ t('tm.mk.brand', { name: mBrand.name }) }}
        <button class="btn link small" @click="setQuery({ brand: undefined })">{{ t('tm.mk.brand_off') }}</button></div>
      <div class="filters">
        <span class="muted small lbl">{{ t('tm.mk.industry') }}</span>
        <div class="row wrap" style="gap:6px">
          <button v-if="mine" class="chip" :class="{ on: industry === 'mine' }" data-industry="mine" @click="pickIndustry('mine')">{{ t('tm.mk.for_you', { industry: t('tm.mk.ind.' + mine) }) }}</button>
          <button class="chip" :class="{ on: industry === 'all' }" data-industry="all" @click="pickIndustry('all')">{{ t('tm.mk.all', { n: forStore }) }}</button>
          <button v-for="i in INDUSTRY_KEYS" :key="i" class="chip" :class="{ on: industry === i }" :data-industry="i" @click="pickIndustry(i)">{{ t('tm.mk.ind.' + i) }}</button>
        </div>
        <input v-model="search" class="search" type="search" :placeholder="t('tm.mk.search')" data-test="market-search" />
      </div>
      <div class="filters">
        <span class="muted small lbl">{{ t('tm.mk.channel') }}</span>
        <div class="row wrap grow" style="gap:6px">
          <button v-for="c in mChannels" :key="c" class="chip" :class="{ on: mChannel === c }" :data-mchannel="c" @click="setQuery({ channel: c })">{{ t('ch.' + c) }}</button>
        </div>
        <div class="row sortbox" style="gap:8px">
          <span class="muted small">{{ t('tm.mk.sort') }}</span>
          <div class="seg">
            <button v-for="o in (['rec', 'used', 'new'] as MarketSort[])" :key="o" :class="{ on: sort === o }" :data-sort="o" @click="sort = o">{{ t('tm.mk.sort.' + o) }}</button>
          </div>
        </div>
      </div>
      <p class="mk-note small">{{ t('tm.mk.note') }}</p>
      <p v-if="!market.length" class="muted" data-test="market-none">{{ t('tm.mk.none') }}
        <button class="btn link" @click="pickIndustry('all')">{{ t('tm.mk.all', { n: forStore }) }}</button></p>
      <div class="mk-grid">
        <router-link v-for="d in market" :key="d.key" :to="detailTo(d)" class="mk-card" :class="{ used: inUse(d) }" :data-theme="d.key">
          <div class="mk-shot">
            <div class="mk-tags">
              <span v-if="inUse(d)" class="tag ok" data-test="in-use">✓ {{ t('tm.mk.in_use') }}</span>
              <span v-if="themeOfficial(d.key)" class="tag">{{ t('tm.mk.official') }}</span>
              <span v-if="d.dev" class="tag warn" data-test="dev">{{ t('tm.mk.dev') }}</span>
              <span v-if="d.trial" class="tag info" data-test="trial">{{ t('tm.mk.trial') }}</span>
              <span v-if="d.new" class="tag new" data-test="new">{{ t('tm.mk.new') }}</span>
            </div>
            <img v-if="themeShot(d.key)" :src="themeShot(d.key)" alt="" />
          </div>
          <div class="mk-body">
            <div><b class="mk-name">{{ themeName(d.key) }}</b> <span class="muted small">{{ d.key }} {{ d.version }}</span></div>
            <p class="small muted mk-sum">{{ themeSummary(d.key) }}</p>
            <div class="row between small">
              <span class="row" style="gap:4px"><i v-for="(c, i) in dots(d)" :key="i" class="mk-dot" :style="{ background: c }"></i></span>
              <span class="muted" data-test="stores">{{ t('tm.mk.stores', { n: d.stores ?? 0 }) }}</span>
            </div>
          </div>
        </router-link>
        <div v-if="volunteer && !mBrand" class="mk-card mk-vol" data-test="volunteer">
          <div class="mk-shot mk-vol-top"><div class="mk-vol-icon">🧪</div><b>{{ t('tm.vol.title') }}</b>
            <p class="small muted">{{ t('tm.vol.body') }}</p></div>
          <div class="mk-body">
            <label class="row small" style="gap:8px"><input class="tm-switch" type="checkbox" role="switch" :checked="volunteer.on" data-test="volunteer-on"
              @change="setVolunteer($event.target as HTMLInputElement)" />{{ t('tm.vol.on') }}</label>
            <p v-if="volunteer.coming.length" class="small muted" data-test="volunteer-next">{{ t('tm.vol.next', { n: volunteer.coming.map(themeName).join('、') }) }}</p>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(360px, 1fr)); gap: 16px; }
@media (max-width: 560px) { .cards { grid-template-columns: minmax(0, 1fr); } }
.tcard { display: flex; flex-direction: column; gap: 12px; }
.shot { width: 72px; height: 150px; object-fit: cover; object-position: top; border-radius: 10px; border: 3px solid #1f2328; flex: none; }
.shot.ipad { width: 150px; height: 100px; }
.draft { color: var(--warn-ink, #8a5a00); }
.tag.hq { background: #8b1e1e; color: #fff; }
.hq-note { margin: 0; background: #fdf6e3; border-radius: 8px; padding: 8px 10px; color: #6b4e16; }
.hist { width: 100%; border-collapse: collapse; }
.hist td { padding: 10px 6px; border-top: 1px solid var(--line); vertical-align: middle; }
.hist tr:first-child td { border-top: 0; }
.nowrap { white-space: nowrap; }
.filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.filters .lbl { min-width: 32px; }
.chip { border: 1px solid var(--line); background: #fff; color: var(--ink); border-radius: 999px; padding: 6px 14px; font: inherit; cursor: pointer; min-height: 0; }
.chip.on { background: #2b1d14; border-color: #2b1d14; color: #fff; }
.search { margin-inline-start: auto; width: 220px; max-width: 100%; }
.sortbox { margin-inline-start: auto; }
.tag.new { background: #c92a2a; color: #fff; }
.mk-vol { border-style: dashed; background: #fffaf2; }
.mk-vol-top { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; padding: 16px; text-align: center; background: #fbf3e6; }
.mk-vol-top p { margin: 0; max-width: 240px; line-height: 1.5; }
.mk-vol-icon { font-size: 36px; }
@media (max-width: 700px) {
  .filters .lbl { flex-basis: 100%; }
  .search { width: 100%; margin: 0; }
  .sortbox { margin: 0; }
}
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; }
.seg button { border: 0; background: #fff; color: var(--ink); padding: 6px 12px; font: inherit; cursor: pointer; border-inline-start: 1px solid var(--line); border-radius: 0; min-height: 0; }
.seg button:first-child { border-inline-start: 0; }
.seg button.on { background: #2b1d14; color: #fff; }
.mk-note { margin: 0; background: #fdf6e3; border-radius: 8px; padding: 10px 12px; color: #6b4e16; }
.mk-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 16px; }
.mk-card { display: flex; flex-direction: column; border: 1px solid var(--line); border-radius: 14px; overflow: hidden; background: #fff; color: inherit; text-decoration: none; }
.mk-card:hover { box-shadow: 0 4px 16px rgba(0, 0, 0, .08); }
.mk-card.used { border: 2px solid #1f7a4d; }
.mk-shot { position: relative; background: #f3ede4; aspect-ratio: 4 / 3; overflow: hidden; }
.mk-shot img { width: 100%; height: 100%; object-fit: cover; object-position: top; display: block; }
.mk-tags { position: absolute; inset: 10px auto auto 10px; display: flex; gap: 6px; }
.mk-body { padding: 12px 14px; display: flex; flex-direction: column; gap: 6px; flex: 1; }
.mk-name { font-size: 16px; }
.mk-sum { margin: 0; flex: 1; }
.mk-dot { width: 14px; height: 14px; border-radius: 50%; display: inline-block; border: 1px solid rgba(0, 0, 0, .08); }
</style>
