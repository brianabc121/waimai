<script setup lang="ts">
// 房源, /merchant/homes (docs/HOMES_DESIGN.md §11, FY53, FY56, FY57, 效果图
// 07): the store's homes by how they stand, a row each with who handles it,
// its state, how long it has been up, this week's views, saves, chats and
// numbers looked at, and what it misses; renewing or taking off several at
// once. Beside them the newest conversations, the license numbers the country
// asks for and the last 7 or 30 days. ?saved=<码> comes from the form, ?lic=1
// from the form's word that a number is missing.
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { locale, t } from '../../../i18n'
import { checkLabel, fedText, houseDay, housePrice, houseShape, phaseName } from '../../../homes'
import { ApiError } from '../../../api'
import type { ModAction } from '../../../posts'
import { latest } from '../../../retry'
import { session } from '../../../session'
import {
  STORE_HOUSE_TABS, bulkStoreHomes, noOrNone, offUntil, saveStoreHomeLicense, storeHomeActions, storeHomeAppeal, storeHomeLicenses,
  storeHomePhase, storeHomeStats, storeHomeTalks, storeHomeToFeed, storeHomes, storeHomesError,
  type StoreHouse, type StoreHouseLicenses, type StoreHouseList, type StoreHouseStats, type StoreHouseTalk,
} from '../../../storeHomes'
import { homesBadge } from '../../../officeNav'
import { dealLast } from '../../../market'
import { answerWant, keepHouse, moreError, wantBudget, wantShape, wantsForHome, type HouseWant } from '../../../homesMore'
import '../../../officeStrings'

const bid = session.branchId!
// Excel 批量导入 and the sheet out (§23.11): the import's page loads when opened
const HomesImport = defineAsyncComponent(() => import('./StoreHomesImport.vue'))
const importing = ref(false), imported = ref(false)
// shut while the homes go in, it says nothing more: what is out by now is read
function shutImport(going: boolean) {
  importing.value = false
  if (going || imported.value) void load()
  imported.value = false
}
const exportURL = computed(() => `/api/v1/merchant/branches/${bid}/homes/export?lang=${encodeURIComponent(locale.value)}`)
const route = useRoute(), router = useRouter()
type Tab = typeof STORE_HOUSE_TABS[number]
// a home just saved that waits for the platform is shown where it waits
const tab = ref<Tab>(route.query.held ? 'pending' : STORE_HOUSE_TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'live')
const agent = ref(0), q = ref('')
const list = ref<StoreHouseList | null>(null), rows = ref<StoreHouse[]>([])
const error = ref(''), note = ref(''), bad = ref(false), busy = ref('')
const picked = ref<string[]>([])

function say(s: string, wrong = false) { note.value = s; bad.value = wrong; window.setTimeout(() => { if (note.value === s) note.value = '' }, wrong ? 8000 : 4000) }
const turn = latest()
async function load(more = false) {
  const mine = turn.next()
  error.value = ''
  if (!more) { picked.value = [] }
  try {
    const r = await storeHomes(bid, { tab: tab.value, agent: agent.value || undefined, q: q.value.trim() || undefined, offset: more ? rows.value.length : 0 })
    if (!mine()) return
    list.value = r
    rows.value = more ? [...rows.value, ...r.homes] : r.homes
  } catch (e) { if (mine()) error.value = storeHomesError(e) }
}
watch(tab, v => { rows.value = []; list.value = null; void router.replace({ query: v === 'live' ? {} : { tab: v } }); void load() })
watch(agent, () => void load())
let typing = 0
watch(q, () => { window.clearTimeout(typing); typing = window.setTimeout(() => void load(), 350) })

// what the platform decided: a home taken down, or the store stopped (FY68)
const actions = ref<ModAction[]>([])
// stopped from listing homes (FY68): not once lifted or past its days
const storeOff = computed(() => actions.value.find(a => a.kind === 'house_off' && !a.lifted && (a.forever || !a.until || new Date(a.until) > new Date())))
// a home or a message taken down, within the days one may appeal
const decisions = computed(() => actions.value.filter(a => a.kind !== 'house_off' && !a.lifted).slice(0, 5))
const actName = (a: ModAction) => t(a.target_kind === 'house' ? 'fy.sm.act.house' : 'fy.sm.act.deal')
// (once each, and within its days)
const canAppeal = (a: ModAction) => !a.appeal && !!a.appeal_until && new Date(a.appeal_until).getTime() > Date.now()
const appeal = reactive({ id: 0, text: '' })
async function sendAppeal(a: ModAction) {
  try { await storeHomeAppeal(bid, a.id, appeal.text.trim()); appeal.id = 0; say(t('ps.appeal_sent')); actions.value = (await storeHomeActions(bid)).actions }
  catch (e) { say(storeHomesError(e), true) }
}

// the side: numbers, conversations, the last days
const lic = ref<StoreHouseLicenses | null>(null)
const licEdit = reactive({ key: '', number: '' })
async function loadLic() { try { lic.value = await storeHomeLicenses(bid) } catch { lic.value = null } }
async function saveLic() {
  const [k, id] = licEdit.key.split(':')
  busy.value = 'lic'
  try {
    await saveStoreHomeLicense(bid, k === 'b' ? { brand_id: Number(id), number: licEdit.number.trim() } : { user_id: Number(id), number: licEdit.number.trim() })
    licEdit.key = ''; say(t('fy.sm.lic_saved')); await loadLic()
  } catch (e) { say(storeHomesError(e), true) }
  busy.value = ''
}
const talks = ref<StoreHouseTalk[]>([])
const days = ref(30), stats = ref<StoreHouseStats | null>(null)
const statsTurn = latest()
async function loadStats() {
  const mine = statsTurn.next()
  const r = await storeHomeStats(bid, days.value).catch(() => null)
  if (mine()) stats.value = r
}
watch(days, () => void loadStats())

onMounted(async () => {
  const saved = typeof route.query.saved === 'string' ? route.query.saved : ''
  if (saved) {
    if (route.query.unfed) say(t('fy.sm.unfed'), true)
    else if (route.query.papers) say(t('fy.ck.moved'), true)
    else say(route.query.held ? t('fy.sm.f.saved_review') : t('fy.sm.f.saved'))
    void router.replace({ query: {} })
  }
  void load()
  void loadLic()
  void loadStats()
  storeHomeTalks(bid).then(r => { talks.value = r.slice(0, 4) }).catch(() => null)
  storeHomeActions(bid).then(r => { actions.value = r.actions }).catch(() => null)
  if (route.query.lic) window.setTimeout(() => document.querySelector('[data-testid=store-homes-lic]')?.scrollIntoView({ behavior: 'smooth' }), 400)
})

// ---- a row ----
const age = (h: StoreHouse) => { const n = Math.floor((Date.now() - new Date(h.first_at).getTime()) / 86400000); return n ? t('fy.sm.days', { n }) : t('fy.sm.today') }
const live = (h: StoreHouse) => h.status !== 'removed' && (h.phase === 'open' || h.phase === 'talking')
const soon = (h: StoreHouse) => h.phase === 'expired' || live(h) && new Date(h.expires_at).getTime() - Date.now() < 3 * 86400000
function statusOf(h: StoreHouse): { text: string; tone: string } {
  // folded: reported by several, and shown to nobody until the platform looks
  if (h.status === 'pending' || h.status === 'removed' || h.status === 'folded') return { text: t('fy.st.' + h.status), tone: h.status === 'pending' ? 'info' : h.status === 'folded' ? 'warn' : 'bad' }
  const tone = h.phase === 'open' ? 'ok' : h.phase === 'talking' ? 'warn' : ''
  return { text: phaseName(h), tone }
}
async function phase(h: StoreHouse, p: 'open' | 'talking' | 'done' | 'off' | 'renew') {
  if ((p === 'done' && !confirm(t('fy.done_confirm'))) || (p === 'off' && !confirm(t('fy.off_confirm')))) return
  busy.value = h.code
  try { await storeHomePhase(bid, h.code, p); await load(); if (p === 'renew') say(t('fy.f.saved')) } catch (e) { say(storeHomesError(e), true) }
  busy.value = ''
}
// 发到动态 (FY29): once a home, as the brand's post of the day
async function toFeed(h: StoreHouse) {
  if (!confirm(t('fy.sm.feed_q'))) return
  busy.value = h.code
  try { const r = await storeHomeToFeed(bid, h.code); h.post_id = r.post_id; say(fedText(r.status)) } catch (e) { say(storeHomesError(e), true) }
  busy.value = ''
}
const pick = (code: string) => { const i = picked.value.indexOf(code); if (i >= 0) picked.value.splice(i, 1); else picked.value.push(code) }
const allPicked = computed(() => rows.value.length > 0 && rows.value.every(h => picked.value.includes(h.code)))
const pickAll = () => { picked.value = allPicked.value ? [] : rows.value.map(h => h.code) }
async function bulk(action: 'renew' | 'off') {
  if (!picked.value.length || (action === 'off' && !confirm(t('fy.sm.off_q')))) return
  busy.value = 'bulk'
  try {
    // the server takes 100 at a time
    let done = 0
    const failed: string[] = []
    let cut: unknown = null
    for (let i = 0, codes = [...picked.value]; i < codes.length && !cut; i += 100) {
      try {
        const r = await bulkStoreHomes(bid, codes.slice(i, i + 100), action)
        done += r.done.length; failed.push(...Object.values(r.failed))
      } catch (e) { if (!done && !failed.length) throw e; cut = e }
    }
    const why = [...new Set(failed.map(c => storeHomesError(new ApiError(422, c, c))))]
    if (cut) why.push(storeHomesError(cut))
    say(!why.length ? t('fy.sm.bulk_done', { n: done }) : t('fy.sm.bulk_some', { done, n: picked.value.length - done, why: why.join(' ') }), why.length > 0)
    await load()
  } catch (e) { say(storeHomesError(e), true) }
  busy.value = ''
}
// rented or sold: a shop's as it is dealt
const dealOf = (h: StoreHouse) => h.deal === 'rent' || h.deal === 'biz' && h.biz_deal !== 'sale' ? 'rent' : 'sale'
const limits = computed(() => list.value?.limits)
const talkWho = (x: StoreHouseTalk) => x.customer.name || '—'
// 还在租 (FY50): people said it is gone; the store says it is not
async function keep(h: StoreHouse) {
  busy.value = h.code
  try { await keepHouse(h.code, '', bid); say(t('fy.g.kept')); await load() } catch (e) { say(moreError(e), true) }
  busy.value = ''
}
// the wants nearby a home fits (FY44), answered with it
const fit = ref<{ home: StoreHouse; wants: HouseWant[] } | null>(null), fitBody = ref('')
async function openFit(h: StoreHouse) {
  if (fit.value?.home.code === h.code) { fit.value = null; return }
  try { fit.value = { home: h, wants: await wantsForHome(h.code, bid) } } catch (e) { say(moreError(e), true) }
}
async function sendFit(w: HouseWant) {
  const h = fit.value?.home
  if (!h || busy.value === 'fit') return
  busy.value = 'fit'
  try { await answerWant(w.code, h.code, fitBody.value.trim() || t('fy.w.default_body'), bid); w.answered = [...(w.answered ?? []), h.code]; say(t('fy.w.sent')) }
  catch (e) { say(moreError(e), true) }
  busy.value = ''
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="store-homes-page">
    <div class="ox-head">
      <div><h1>{{ t('fy.sm.title') }}</h1>
        <p v-if="limits" class="ox-sub" data-testid="store-homes-limits">{{ t('fy.sm.limits', { live: limits.live, max: limits.live_max, today: limits.today, day: limits.today_max }) }}</p></div>
      <div class="ox-acts">
        <router-link to="/merchant/homes/talks" class="btn" data-testid="store-homes-talks">💬 {{ t('fy.sm.t.title') }}<span v-if="homesBadge.unread" class="nn">{{ homesBadge.unread }}</span></router-link>
        <router-link to="/merchant/homes/viewings" class="btn" data-testid="store-homes-viewings" data-help="store-home-viewings">🏠 {{ t('fy.sm.v.title') }}</router-link>
        <button v-if="!storeOff" type="button" class="btn" data-testid="store-homes-import" data-help="store-homes-import" @click="importing = true">📥 {{ t('fy.sm.import') }}</button>
        <a v-if="list?.tabs.all" class="btn" :href="exportURL" download data-testid="store-homes-export" data-help="store-homes-export">📤 {{ t('fy.sm.export') }}</a>
        <router-link v-if="!storeOff" to="/merchant/homes/new" class="btn primary" data-testid="store-home-new" data-help="store-home-new">＋ {{ t('fy.sm.new') }}</router-link>
      </div>
    </div>
    <div v-if="note" class="banner" :class="bad ? 'bad' : 'ok'" data-testid="store-homes-note">{{ note }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="storeOff" class="banner warn" data-testid="store-homes-off">{{ t('fy.sm.stopped') }} · {{ offUntil(storeOff.forever ? '9999-01-01' : storeOff.until) }}
      <template v-if="canAppeal(storeOff) && appeal.id !== storeOff.id"> <button class="btn small" data-testid="store-homes-appeal" @click="appeal.id = storeOff.id; appeal.text = ''">{{ t('ps.appeal') }}</button></template>
      <template v-else-if="storeOff.appeal"> <span class="ox-tag">{{ t('fd.ap.' + storeOff.appeal) }}</span></template>
      <div v-if="appeal.id === storeOff.id" class="apl">
        <textarea v-model="appeal.text" rows="2" maxlength="500" :placeholder="t('ps.appeal_ph')" data-testid="store-homes-appeal-text"></textarea>
        <button type="button" class="btn primary small" :disabled="!appeal.text.trim()" data-testid="store-homes-appeal-send" @click="sendAppeal(storeOff)">{{ t('fd.appeal_send') }}</button></div>
    </div>

    <div class="hm-grid">
      <section class="ox-panel hm-main">
        <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.list_h') }}</b><small class="muted">{{ t('fy.sm.list_hint') }}</small></div>
        <div class="ox-tabs" role="tablist">
          <button v-for="k in STORE_HOUSE_TABS" :key="k" type="button" role="tab" :class="{ on: tab === k }" :aria-selected="tab === k" :data-tab="k" data-testid="store-homes-tab" @click="tab = k">
            {{ t('fy.sm.tab.' + k) }}<span v-if="list?.tabs[k]" class="cnt">{{ list.tabs[k] }}</span></button>
        </div>
        <div class="ox-tools">
          <div class="ox-search"><input v-model="q" type="search" :placeholder="t('fy.sm.search')" data-testid="store-homes-q" /></div>
          <select v-if="(list?.agents.length ?? 0) > 1" v-model.number="agent" data-testid="store-homes-agent"><option :value="0">{{ t('fy.sm.all_agents') }}</option>
            <option v-for="a in list!.agents" :key="a.id" :value="a.id">{{ a.name }}</option></select>
          <template v-if="picked.length">
            <small class="muted" data-testid="store-homes-picked">{{ t('fy.sm.picked', { n: picked.length }) }}</small>
            <button type="button" class="btn small" :disabled="busy === 'bulk'" data-testid="store-homes-bulk-renew" @click="bulk('renew')">{{ t('fy.sm.bulk_renew') }}</button>
            <button type="button" class="btn small" :disabled="busy === 'bulk'" data-testid="store-homes-bulk-off" @click="bulk('off')">{{ t('fy.sm.bulk_off') }}</button>
          </template>
        </div>
        <div v-if="!list && !error" class="muted">{{ t('loading') }}</div>
        <div v-else-if="list && !rows.length" class="ox-empty" data-testid="store-homes-empty">{{ tab === 'live' && !list.tabs.all ? t('fy.sm.none') : t('fy.sm.none_tab') }}</div>
        <div v-else class="ox-scroll">
          <table class="data hm-table">
            <thead><tr>
              <th><input type="checkbox" :checked="allPicked" :aria-label="t('fy.sm.tab.all')" @change="pickAll" /></th>
              <th>{{ t('fy.sm.col.home') }}</th><th>{{ t('fy.sm.col.agent') }}</th><th>{{ t('fy.sm.col.status') }}</th><th class="num">{{ t('fy.sm.col.days') }}</th>
              <th class="num">{{ t('fy.sm.col.week') }}</th><th>{{ t('fy.sm.col.missing') }}</th><th></th>
            </tr></thead>
            <tbody>
              <tr v-for="h in rows" :key="h.code" :class="{ picked: picked.includes(h.code) }" data-testid="store-home" :data-code="h.code" :data-phase="h.phase" :data-status="h.status">
                <td><input type="checkbox" :checked="picked.includes(h.code)" :aria-label="h.title" @change="pick(h.code)" /></td>
                <td class="hm-home">
                  <span class="cv"><img v-if="h.cover" v-small="64" :src="h.cover.url" alt="" loading="lazy" /></span>
                  <span class="tx"><b>{{ h.title }}</b><small class="muted">{{ t('fy.tab.' + h.deal) }} · {{ housePrice(h) }} · {{ houseShape(h) }}</small>
                    <small v-if="h.unread" class="unr" data-testid="store-home-unread">{{ t('fy.sm.unread', { n: h.unread }) }}</small>
                    <small v-if="h.said_gone" class="gone" data-testid="store-home-said-gone">⚠ {{ t('fy.sm.said_gone') }}</small></span>
                </td>
                <td>{{ h.agent_name || '—' }}</td>
                <td><span class="ox-pill" :class="statusOf(h).tone" data-testid="store-home-status">{{ statusOf(h).text }}</span>
                  <small v-if="live(h)" class="muted blk">{{ t('fy.sm.ends', { d: houseDay(h.expires_at) }) }}</small></td>
                <td class="num">{{ age(h) }}</td>
                <td class="num nowrap" data-testid="store-home-week">{{ h.week.views }} / {{ h.week.favs }} / {{ h.week.chats }} / {{ h.week.reveals }}</td>
                <td><span v-for="m in h.missing" :key="m" class="ox-tag gold" :data-miss="m" data-testid="store-home-miss">{{ t('fy.sm.miss.' + m) }}</span>
                  <span v-if="!h.missing.length" class="ox-tag">{{ t('fy.sm.miss.none') }}</span></td>
                <td class="right"><span class="ox-ops">
                  <router-link v-if="live(h) && h.status !== 'folded'" :to="`/merchant/homes/${h.code}/edit`" class="op red" data-testid="store-home-edit">{{ t('fy.sm.edit') }}</router-link>
                  <router-link v-if="h.status === 'published' && live(h)" :to="`/homes/${h.code}`" class="op" target="_blank">{{ t('fy.sm.view') }}</router-link>
                  <router-link v-if="h.status !== 'removed' && !storeOff" :to="`/merchant/homes/new?copy=${h.code}`" class="op" data-testid="store-home-copy" data-help="store-home-copy">{{ t('fy.sm.copy') }}</router-link>
                  <router-link v-if="h.status !== 'removed' && (live(h) || h.status === 'pending' || h.check)" :to="`/merchant/homes/${h.code}/check`" class="op"
                    data-testid="store-home-check" :data-check="h.check || 'none'">{{ checkLabel(h.check, h.papers) }}</router-link>
                  <button v-if="h.said_gone" type="button" class="op red" :disabled="busy === h.code" data-testid="store-home-keep" @click="keep(h)">{{ t(dealOf(h) === 'rent' ? 'fy.g.keep_rent' : 'fy.g.keep_sale') }}</button>
                  <button v-if="h.status === 'published' && live(h) && h.deal !== 'biz'" type="button" class="op" data-testid="store-home-fits" @click="openFit(h)">{{ t('fy.sm.fits') }}</button>
                  <a v-if="h.post_id" :href="`/p/${h.post_id}`" class="op" target="_blank" data-testid="store-home-fed">{{ t('fy.feed.done') }}</a>
                  <button v-else-if="(h.status === 'published' || h.status === 'pending') && live(h)" type="button" class="op" :disabled="busy === h.code" data-testid="store-home-feed" @click="toFeed(h)">{{ t('fy.feed.send') }}</button>
                  <button v-if="h.status === 'published' && h.phase === 'open'" type="button" class="op" :disabled="busy === h.code" data-testid="store-home-talking" @click="phase(h, 'talking')">{{ t('fy.talking') }}</button>
                  <button v-if="h.status === 'published' && h.phase === 'talking'" type="button" class="op" :disabled="busy === h.code" data-testid="store-home-reopen" @click="phase(h, 'open')">{{ t('fy.reopen_' + dealOf(h)) }}</button>
                  <button v-if="h.status === 'published' && live(h)" type="button" class="op" :disabled="busy === h.code" data-testid="store-home-done" @click="phase(h, 'done')">{{ t('fy.done_' + dealOf(h)) }}</button>
                  <button v-if="h.status === 'published' && soon(h)" type="button" class="op" :disabled="busy === h.code" data-testid="store-home-renew" @click="phase(h, 'renew')">{{ h.phase === 'expired' ? t('fy.relist') : t('fy.renew') }}</button>
                  <button v-if="h.status !== 'removed' && (live(h) || h.status === 'pending')" type="button" class="op bad" :disabled="busy === h.code" data-testid="store-home-off" @click="phase(h, 'off')">{{ t('fy.take_off') }}</button>
                </span></td>
              </tr>
            </tbody>
          </table>
          <div v-if="list?.more" class="ox-foot"><button type="button" class="btn small" @click="load(true)">{{ t('fy.sm.more') }}</button></div>
        </div>
        <div v-if="fit" class="hm-fits" data-testid="store-home-fits-list">
          <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.fit.h') }} · {{ fit.home.title }}</b><button type="button" class="btn link small" @click="fit = null">✕</button></div>
          <p v-if="!fit.wants.length" class="muted small">{{ t('fy.sm.fits_none') }}</p>
          <template v-else>
            <input v-model="fitBody" maxlength="200" :placeholder="t('fy.w.body_ph')" data-testid="store-fit-body" />
            <div v-for="w in fit.wants" :key="w.code" class="fw" data-testid="store-fit" :data-code="w.code">
              <span class="grow"><b>{{ wantBudget(w) }}</b> · {{ w.places.join('、') }}<small class="muted">{{ wantShape(w) }}<template v-if="w.note"> · “{{ w.note }}”</template></small></span>
              <small v-if="w.answered?.includes(fit.home.code)" class="muted">{{ t('fy.w.sent') }}</small>
              <button v-else type="button" class="btn small primary" :disabled="busy === 'fit'" data-testid="store-fit-send" @click="sendFit(w)">{{ t('fy.fit.send') }}</button>
            </div>
          </template>
        </div>
      </section>

      <aside class="ox-stack hm-side">
        <section class="ox-panel" data-testid="store-homes-recent">
          <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.t.title') }}</b><router-link to="/merchant/homes/talks" class="more">{{ t('fy.sm.more') }} ›</router-link></div>
          <p v-if="!talks.length" class="muted small">{{ t('fy.sm.t.none') }}</p>
          <router-link v-for="x in talks" :key="x.id" :to="`/merchant/homes/talks?t=${x.id}`" class="tk" :class="{ un: x.unread }">
            <b>{{ talkWho(x) }} · {{ x.house.title }}</b><small class="muted">{{ dealLast(x.last_text) }}</small><i v-if="x.unread" class="nn">{{ x.unread }}</i></router-link>
        </section>

        <section v-if="decisions.length" class="ox-panel" data-testid="store-homes-acts">
          <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.act_h') }}</b></div>
          <div v-for="a in decisions" :key="a.id" class="act" data-testid="store-homes-act" :data-id="a.id">
            <b>{{ actName(a) }}</b><small class="muted">{{ t('fd.rule_' + a.rule) }}</small>
            <small v-if="a.excerpt" class="muted ex">“{{ a.excerpt }}”</small>
            <span v-if="a.appeal" class="ox-tag">{{ t('fd.ap.' + a.appeal) }}</span>
            <button v-else-if="canAppeal(a) && appeal.id !== a.id" type="button" class="btn small" data-testid="store-homes-act-appeal" @click="appeal.id = a.id; appeal.text = ''">{{ t('ps.appeal') }}</button>
            <div v-if="appeal.id === a.id" class="apl">
              <textarea v-model="appeal.text" rows="2" maxlength="500" :placeholder="t('ps.appeal_ph')"></textarea>
              <button type="button" class="btn primary small" :disabled="!appeal.text.trim()" @click="sendAppeal(a)">{{ t('fd.appeal_send') }}</button></div>
          </div>
        </section>

        <section class="ox-panel" data-testid="store-homes-lic">
          <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.lic_h') }}</b><small class="muted">{{ t('fy.sm.lic_hint') }}</small></div>
          <template v-if="lic">
            <div v-for="b in lic.brands" :key="'b' + b.id" class="lic" data-testid="store-lic-brand" :data-id="b.id">
              <span class="who">{{ lic.brands.length > 1 ? b.face.name : t('fy.sm.lic_store') }}</span>
              <template v-if="licEdit.key === 'b:' + b.id">
                <input v-model="licEdit.number" maxlength="40" :placeholder="t('fy.sm.lic_ph')" data-testid="store-lic-input" />
                <button type="button" class="btn small primary" :disabled="busy === 'lic'" data-testid="store-lic-save" @click="saveLic">{{ t('fy.sm.lic_save') }}</button>
              </template>
              <template v-else><span class="no">{{ lic.agent_no_name ? lic.agent_no_name + ' ' : '' }}{{ noOrNone(b.no) }}</span>
                <button type="button" class="op" data-testid="store-lic-edit" @click="licEdit.key = 'b:' + b.id; licEdit.number = b.no ?? ''">{{ t('fy.sm.lic_edit') }}</button></template>
            </div>
            <div v-for="a in lic.agents" :key="'a' + a.id" class="lic" data-testid="store-lic-agent" :data-id="a.id">
              <span class="who">{{ a.name }}</span>
              <template v-if="licEdit.key === 'a:' + a.id">
                <input v-model="licEdit.number" maxlength="40" :placeholder="t('fy.sm.lic_ph')" data-testid="store-lic-input" />
                <button type="button" class="btn small primary" :disabled="busy === 'lic'" data-testid="store-lic-save" @click="saveLic">{{ t('fy.sm.lic_save') }}</button>
              </template>
              <template v-else><span class="no">{{ lic.staff_no_name ? lic.staff_no_name + ' ' : '' }}{{ noOrNone(a.no) }}</span>
                <button type="button" class="op" data-testid="store-lic-edit" @click="licEdit.key = 'a:' + a.id; licEdit.number = a.no ?? ''">{{ t('fy.sm.lic_edit') }}</button></template>
            </div>
            <p class="muted small">{{ t('fy.sm.lic_note') }}<template v-if="lic.check_url"> <a :href="lic.check_url" target="_blank" rel="noopener">{{ t('fy.sm.lic_check') }} ›</a></template></p>
          </template>
        </section>

        <section class="ox-panel" data-testid="store-homes-stats">
          <div class="ox-panel-h"><b class="ox-strong">{{ t('fy.sm.stats_h', { n: days }) }}</b>
            <span class="ox-views"><button v-for="d in [7, 30]" :key="d" type="button" :class="{ on: days === d }" @click="days = d">{{ t('fy.sm.st.d' + d) }}</button></span></div>
          <div v-if="stats" class="st4">
            <div v-for="k in (['views', 'favs', 'chats', 'reveals'] as const)" :key="k"><b>{{ stats.total[k] }}</b><small>{{ t('fy.sm.st.' + k) }}</small></div>
          </div>
          <p class="muted small">{{ t('fy.sm.stats_hint') }} · <router-link to="/merchant/homes/stats" data-testid="store-homes-stats-more">{{ t('fy.sm.st.by_agent') }} ›</router-link></p>
        </section>
      </aside>
    </div>
  </div>
  <HomesImport v-if="importing" :bid="bid" @close="shutImport" @done="imported = true; load(); loadLic()" />
  </div>
</template>

<style scoped>
.hm-grid { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 14px; align-items: start; }
@media (max-width: 1100px) { .hm-grid { grid-template-columns: minmax(0, 1fr); } }
.cnt { margin-inline-start: 5px; background: var(--brand); color: #fff; border-radius: 999px; padding: 0 7px; font-size: 12px; }
.nn { margin-inline-start: 6px; background: var(--brand); color: #fff; border-radius: 999px; padding: 0 7px; font-size: 12px; font-style: normal; }
.hm-home { display: flex; gap: 10px; align-items: center; min-width: 240px; }
.hm-home .cv { flex: none; width: 64px; height: 48px; border-radius: 6px; overflow: hidden; background: #efe6d8; }
.hm-home .cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.hm-home .tx { display: grid; gap: 2px; min-width: 0; }
.hm-home b { font-weight: 600; overflow: hidden; text-overflow: ellipsis; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
.unr { color: var(--brand); font-weight: 600; }
.gone { color: #a15c07; font-weight: 600; }
.hm-fits { display: grid; gap: 8px; border-top: 1px solid var(--line); padding: 12px 14px; }
.hm-fits input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
.fw { display: flex; gap: 10px; align-items: center; border-top: 1px dashed var(--line); padding-top: 8px; }
.fw .grow { flex: 1; min-width: 0; display: grid; }
.blk { display: block; }
.apl { display: grid; gap: 6px; margin-top: 8px; }
.apl textarea { width: 100%; box-sizing: border-box; font: inherit; }
.more { margin-inline-start: auto; font-size: 13px; }
.tk { display: grid; gap: 2px; padding: 8px 0; border-top: 1px solid var(--line); text-decoration: none; color: inherit; position: relative; padding-inline-end: 30px; }
.tk:first-of-type { border-top: 0; }
.tk small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tk .nn { position: absolute; inset-inline-end: 0; top: 10px; }
.tk.un b { color: var(--brand); }
.lic { display: flex; align-items: center; gap: 8px; padding: 6px 0; font-size: 14px; flex-wrap: wrap; }
.lic .who { color: var(--muted); min-width: 70px; }
.lic .no { flex: 1; font-variant-numeric: tabular-nums; }
.lic input { flex: 1; min-width: 0; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; }
.lic .op { border: 0; background: none; color: var(--brand); cursor: pointer; font: inherit; font-weight: 600; }
.act { display: grid; gap: 3px; padding: 8px 0; border-top: 1px solid var(--line); justify-items: start; }
.act:first-of-type { border-top: 0; }
.act .ex { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
.st4 { display: grid; grid-template-columns: repeat(2, 1fr); gap: 8px; }
.st4 div { border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; display: grid; }
.st4 b { font-size: 20px; color: #2f1810; font-variant-numeric: tabular-nums; }
.st4 small { color: var(--muted); }
.small { font-size: 12.5px; }
</style>
