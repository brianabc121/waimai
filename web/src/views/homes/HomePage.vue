<script setup lang="ts">
// A home's page, /homes/<8 位码> (docs/HOMES_DESIGN.md §6, FY11–FY19, 效果图
// 02): its videos first, then the photos (floor plans apart); the title, the
// price and what one pays on moving in line by line; what to know before
// signing, with "没写" for what was left out; what is in the home and the
// building; the words; where (a building's name and tower, never the unit; a
// house only as a 500 m circle); who listed it and how; 聊一聊 and 看电话
// (signed in, so many a day); the record of prices; the advice against
// scams. No comments (FY36). One rented, sold, run out or taken off still
// opens and says so, with its first photo only (FY19). The lister sees more:
// its state, how many looked, and the buttons to change it.
// 第二批② (§23.6): 约看房 beside 聊一聊, 看过的人说, the yellow bar of 有人说
// 已经租出了 ("还在租" for the lister, with a code), and for the lister the
// wants nearby the home fits (FY44).
// 第二批③ (§23.7): 分享 (link, QR, poster, its card) and 发到动态 once (FY18, FY29).
// 第三批① (§23.8): its building's page, what the same kind asks there (FY77),
// how far it is from the places the reader often goes (FY78).
import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { prettyPhone, telHref, waHref } from '../../dial'
import { t } from '../../i18n'
import { personPath } from '../../plaza'
import { avatarOf, type PostMedia } from '../../posts'
import { clientId } from '../../riderChat'
import { copyText } from '../../voids'
import { wide } from '../../wide'
import {
  HOUSE_MESSENGERS, HOUSE_REPORTS, chatHouse, deleteHouse, favHouse, fedText, feeText, homesError, houseDate, houseDay, houseMoney,
  houseToFeed, housePage, housePerUnit, housePrice, houseShape, houseWhere, langLabel, licenseChecked, licenseText, monthly, moveText, papersText, phaseName, renewHouse, reportHouse, revealHouse,
  roleName, setHousePhase, type HouseDetail, type HouseLicense, type HouseNumber,
} from '../../homes'
import { storePath } from '../../site'
import { answerWant, keepCode, keepHouse, moreError, saidText, sayGone, wantBudget, wantShape, wantsForHome, whenText, type HouseWant } from '../../homesMore'
import HouseViewingSheet from './HouseViewingSheet.vue'
import HomeShare from './HomeShare.vue'
import VideoPlayer from '../../video/VideoPlayer.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import { fromText, rangeText } from '../../homesMap'
const HousePlaces = defineAsyncComponent(() => import('./HousePlaces.vue'))

const props = defineProps<{ code: string }>()
const route = useRoute(), router = useRouter()
const h = ref<HouseDetail | null>(null), error = ref(''), note = ref(''), busy = ref(false)
const shown = ref<'media' | 'plans' | 'renders'>('media'), at = ref(0)
const nums = ref<HouseNumber | null>(null), copied = ref('')
const ask = ref(''), asking = ref(false)
const menu = ref(false), reporting = ref(false), rp = ref({ reason: '', note: '' }), reported = ref(false)

async function load() {
  try { h.value = await housePage(props.code); error.value = '' } catch (e) { error.value = homesError(e) }
}
onMounted(async () => {
  await load()
  if (route.query.ask && h.value) document.getElementById('h-ask')?.focus()
})
const say = (s: string) => { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 3500) }
const mine = computed(() => h.value?.mine)
const ended = computed(() => h.value?.ended ?? '')
const endedText = computed(() => {
  const e = ended.value, d = h.value
  if (!e || !d) return ''
  return e === 'done' ? t('fy.ended.done_' + (monthly(d) ? 'rent' : 'sale')) : t('fy.ended.' + e)
})
// the videos first, then the photos (FY11)
type Slide = { kind: 'video'; m: PostMedia } | { kind: 'photo'; url: string }
const slides = computed<Slide[]>(() => {
  const d = h.value
  if (!d) return []
  if (shown.value === 'plans') return d.plans_list.map(p => ({ kind: 'photo' as const, url: p.url }))
  if (shown.value === 'renders') return d.renders.map(p => ({ kind: 'photo' as const, url: p.url }))
  return [...d.videos.map(m => ({ kind: 'video' as const, m })), ...d.photos_list.map(p => ({ kind: 'photo' as const, url: p.url }))]
})
const slide = computed(() => slides.value[Math.min(at.value, slides.value.length - 1)])
const face = computed(() => h.value?.lister.face)
// a store's home (FY54, FY56): its brand's page, who handles it and the numbers
const store = computed(() => h.value?.lister.kind === 'store')
const faceTo = computed(() => face.value?.kind === 'brand' ? (face.value.slug ? storePath(face.value.slug) : '') : face.value?.handle ? personPath(face.value.handle) : '')
const yn = (b?: boolean) => b == null ? '' : t(b ? 'fy.yn.yes' : 'fy.yn.no')
const pic = computed(() => face.value ? avatarOf(face.value) : '')
const cur = computed(() => h.value?.currency ?? '')
const m$ = (n: number) => houseMoney(n, cur.value)
const showPlaces = ref(false)
async function openPlaces() {
  if (!customer.verified && !(await loadCustomer())) { void router.push(loginRoute(route.fullPath)); return }
  showPlaces.value = true
}
const months = (n?: number) => n == null ? '' : t('fy.months', { n })
// what to know before signing (FY12, FY16): [label, value or '' for 没写, test id]
const needs = computed<[string, string, string][]>(() => {
  const d = h.value
  if (!d) return []
  const fee = (k: 'assoc' | 'utilities' | 'internet' | 'parking') => feeText(k, d.fees[k], cur.value, !monthly(d))
  const a = d.fees.agent_fee
  const agent = a.how === 'none' ? t(store.value ? 'fy.agent_free' : 'fy.agent_none') : a.how === 'months' ? t('fy.agent_months', { n: (a.tenths ?? 0) / 10 })
    : a.how === 'amount' ? m$(a.amount ?? 0) : a.how === 'other' ? a.note ?? '' : ''
  // a shop's or an office's (FY17), one not built yet's (FY16, FY58)
  const biz: [string, string, string][] = d.deal !== 'biz' ? [] : [['fy.n.biz', d.biz_deal ? t('fy.biz.' + d.biz_deal) : '', 'biz'],
    ...(d.biz_deal === 'transfer' ? [['fy.n.transfer', d.transfer_fee ? m$(d.transfer_fee) : '', 'transfer'] as [string, string, string]] : []),
    ['fy.n.frontage', yn(d.frontage), 'frontage'], ['fy.n.food', yn(d.food_ok), 'food']]
  const presale: [string, string, string][] = d.kind !== 'presale' ? [] : [['fy.n.handover', d.handover ?? '', 'handover'],
    ['fy.n.presale_no', d.presale_no ? licenseText(d.presale_no) : '', 'presale_no']]
  if (!monthly(d)) return [...biz, ...presale,
    ['fy.n.price', m$(d.price), 'price'], [d.area_unit === 'sqft' ? 'fy.n.per_sqft' : 'fy.n.per_sqm', housePerUnit(d), 'per_sqm'],
    ['fy.n.title', d.title_type ? t('fy.title.' + d.title_type) : '', 'title'], ['fy.n.foreign', d.foreign_ok ? t('fy.foreign.' + d.foreign_ok) : '', 'foreign'],
    ['fy.n.loan', d.loan ? t('fy.loan.' + d.loan) : '', 'loan'], ['fy.n.finish', d.finish ? t('fy.finish.' + d.finish) : '', 'finish'],
    ['fy.n.built', d.built_year ? String(d.built_year) : '', 'built'], ['fy.n.assoc', fee('assoc'), 'assoc'], ['fy.n.parking', fee('parking'), 'parking'],
    ['fy.n.tax', d.tax_note ?? '', 'tax'], ['fy.n.furnish', d.furnish ? t('fy.furnish.' + d.furnish) : '', 'furnish'],
    ...(store.value ? [['fy.n.agent', agent, 'agent'] as [string, string, string]] : []),
  ]
  const rows: [string, string, string][] = [...biz,
    ['fy.n.rent', housePrice(d), 'rent'], ['fy.n.deposit', months(d.deposit_months), 'deposit'], ['fy.n.advance', months(d.advance_months), 'advance'],
    ['fy.n.assoc', fee('assoc'), 'assoc'], ['fy.n.utilities', fee('utilities'), 'utilities'], ['fy.n.internet', fee('internet'), 'internet'],
    ['fy.n.parking', fee('parking'), 'parking'], ['fy.n.agent', agent, 'agent'],
    ['fy.n.min', months(d.min_months), 'min'], ['fy.n.move', moveText(d.move_in), 'move'],
    ...(d.deal === 'biz' ? [] : [['fy.n.furnish', t('fy.furnish.' + d.furnish), 'furnish'], ['fy.n.pets', d.pets ? t('fy.pets.' + d.pets) : '', 'pets'],
      ['fy.n.cook', d.cook ? t('fy.cook.' + d.cook) : '', 'cook']] as [string, string, string][]),
  ]
  if (d.roommates) rows.push(['fy.n.mates', `${t('fy.mates', { n: d.roommates.people })} · ${t('fy.gender.' + d.roommates.gender)}`, 'mates'],
    ['fy.n.bath', t('fy.bath.' + d.roommates.bath), 'bath'])
  return rows
})
const up = computed(() => h.value?.upfront_of)
const where = computed(() => {
  const d = h.value
  if (!d) return ''
  return [[d.building, d.tower].filter(Boolean).join(' · '), d.floor != null && d.building ? t('fy.floor', { n: d.floor }) : '', d.street, d.area].filter(Boolean).join(' · ')
})
const quick = computed(() => h.value && !monthly(h.value) ? ['fy.q.sale_1', 'fy.q.sale_2', 'fy.q.2'] : ['fy.q.1', 'fy.q.2', 'fy.q.3', 'fy.q.4'])
// the numbers a store's home shows, each with where to look it up (FY56)
const numbers = computed<{ who: string; no: HouseLicense; id: string }[]>(() => {
  const l = h.value?.lister
  if (!l || l.kind !== 'store') return []
  return [...(l.store_no ? [{ who: face.value?.name ?? '', no: l.store_no, id: 'store' }] : []),
    ...(l.agent?.no ? [{ who: l.agent.name, no: l.agent.no, id: 'agent' }] : [])]
})
// the marks (FY59–FY61), each with what it says was checked
const marks = computed(() => {
  const x = h.value
  if (!x) return []
  const out: { id: string; name: string; what: string }[] = []
  if (x.papers) out.push({ id: 'papers', name: papersText(x.papers), what: t('fy.pp.' + x.papers.kind + '_d') })
  if (numbers.value.some(n => licenseChecked(n.no))) out.push({ id: 'license', name: t('fy.pp.license'), what: t('fy.pp.license_d') })
  if (x.tags.includes('seen_same')) out.push({ id: 'seen', name: t('fy.tag.seen_same'), what: t('fy.pp.seen_d') })
  return out
})

async function signedIn() {
  if (customer.verified || await loadCustomer()) return true
  void router.push(loginRoute(route.fullPath))
  return false
}
async function reveal() {
  if (!(await signedIn())) return
  busy.value = true
  try { nums.value = await revealHouse(props.code) } catch (e) { say(homesError(e)) }
  busy.value = false
}
async function copy(s: string) { await copyText(s); copied.value = s; window.setTimeout(() => { if (copied.value === s) copied.value = '' }, 1500) }
async function sendAsk(text = ask.value) {
  const body = text.trim()
  if (!body || asking.value || !(await signedIn())) return
  asking.value = true
  try {
    const r = await chatHouse(props.code, body, clientId())
    void router.push(`/me/deals/${r.id}`)
  } catch (e) { say(homesError(e)) }
  asking.value = false
}
async function toggleFav() {
  const d = h.value
  if (!d || !(await signedIn())) return
  const on = !d.fav
  d.fav = on
  try { await favHouse(d.code, on) } catch (e) { d.fav = !on; say(homesError(e)) }
}
// 分享 (FY18) and 发到动态 once (FY29), with a line or none
const sharing = ref(false)
function share() { menu.value = false; sharing.value = true }
const feeding = ref(false), feedWords = ref('')
const canFeed = computed(() => !!mine.value && (h.value?.phase === 'open' || h.value?.phase === 'talking')
  && (mine.value.status === 'published' || mine.value.status === 'pending'))
async function toFeed() {
  if (busy.value) return
  busy.value = true
  try {
    const r = await houseToFeed(props.code, feedWords.value.trim())
    feeding.value = false; feedWords.value = ''
    await load()
    say(fedText(r.status))
  } catch (e) { say(homesError(e)) }
  busy.value = false
}
async function sendReport() {
  if (!rp.value.reason) return
  try { await reportHouse(props.code, rp.value.reason, rp.value.note.trim()); reported.value = true; reporting.value = false; say(t('fy.rp.done')) } catch (e) { say(homesError(e)) }
}
async function openReport() { menu.value = false; if (await signedIn()) reporting.value = true }
// the lister's buttons (FY18, FY46, FY47)
async function act(f: () => Promise<unknown>, ok = '') {
  busy.value = true
  try { await f(); await load(); if (ok) say(ok) } catch (e) { say(homesError(e)) }
  busy.value = false
}
const phase = (p: 'open' | 'talking' | 'done' | 'off') => {
  if ((p === 'done' && !confirm(t('fy.done_confirm'))) || (p === 'off' && !confirm(t('fy.off_confirm')))) return
  void act(() => setHousePhase(props.code, p))
}
const renew = () => act(() => renewHouse(props.code), t('fy.f.saved'))
async function remove() {
  if (!confirm(t('fy.del_confirm'))) return
  try { await deleteHouse(props.code); void router.replace('/me/homes') } catch (e) { say(homesError(e)) }
}
// 约看房 (FY35) and the reader's visit
const viewing = ref(false)
async function openViewing() { if (await signedIn()) viewing.value = true }
function viewed(thread: number) { viewing.value = false; void router.push(`/me/deals/${thread}`) }
const mv = computed(() => h.value?.my_viewing)
const mvPast = computed(() => !!mv.value && mv.value.state === 'confirmed' && new Date(mv.value.at).getTime() < Date.now())
// 看过的人说 (FY40)
const seen = computed(() => h.value?.seen)
// 有人说已经租出了 (FY50): anyone but the lister says it; the lister says
// "还在租" with the code of their phone
const going = ref(false)
async function openGone() { menu.value = false; if (await signedIn()) going.value = true }
async function sendGone(what: 'done' | 'gone') {
  try { await sayGone(props.code, what); going.value = false; say(t('fy.g.thanks')); await load() } catch (e) { say(moreError(e)) }
}
const keeping = ref(false), keepOtp = ref(''), keepSent = ref(false)
async function sendKeepCode() {
  try { const r = await keepCode(props.code); keepSent.value = true; if (r.dev_code) keepOtp.value = r.dev_code } catch (e) { say(moreError(e)) }
}
async function keep() {
  if (!keepOtp.value.trim()) return
  try {
    await keepHouse(props.code, keepOtp.value.trim())
    keeping.value = false; keepOtp.value = ''; keepSent.value = false
    say(t('fy.g.kept')); await load()
  } catch (e) { say(moreError(e)) }
}
// the wants nearby this home fits (FY44), for its lister
const fits = ref<HouseWant[]>([]), fitsOpen = ref(false), fitBody = ref('')
watch(() => [h.value?.code, !!mine.value, h.value?.phase] as const, ([c, own, p]) => {
  if (!c || !own || h.value?.deal === 'biz' || (p !== 'open' && p !== 'talking') || mine.value?.status !== 'published') { fits.value = []; return }
  wantsForHome(c).then(l => { fits.value = l }).catch(() => { fits.value = [] })
})
const fitting = ref('')
async function sendFit(w: HouseWant) {
  if (fitting.value) return
  fitting.value = w.code
  try { await answerWant(w.code, props.code, fitBody.value.trim()); w.answered = [...(w.answered ?? []), props.code]; say(t('fy.w.sent')) } catch (e) { say(moreError(e)) }
  fitting.value = ''
}
const canRenew = computed(() => {
  const d = h.value, m = mine.value
  if (!d || !m || (d.phase !== 'open' && d.phase !== 'talking' && d.phase !== 'expired')) return false
  return d.phase === 'expired' || new Date(m.expires_at).getTime() - Date.now() < 3 * 86400000
})
</script>

<template>
  <PlazaPage channel="homes" :title="h?.title ?? t('fy.page')" back="/homes" backed>
    <template #right>
      <button v-if="h" type="button" class="btn link small hp-menu-b" :aria-label="t('fy.menu')" data-testid="home-menu" @click="menu = !menu">⋯</button>
    </template>
    <div v-if="error" class="banner bad" data-testid="home-error">{{ error }}</div>
    <div v-else-if="!h" class="muted">{{ t('loading') }}</div>
    <article v-else class="hp" :class="{ pc: wide }" data-testid="home-page" :data-code="h.code" :data-phase="h.phase" :data-ended="ended">
      <div v-if="endedText" class="banner hp-ended" data-testid="home-ended">{{ endedText }}
        <router-link to="/homes" class="lnk">{{ t('fy.see_like') }} ›</router-link></div>
      <div v-if="h.said_gone_at && !endedText" class="banner hp-gone" data-testid="home-said-gone">
        <template v-if="mine">{{ t('fy.g.bar_mine', { k: t(monthly(h) ? 'fy.g.keep_rent' : 'fy.g.keep_sale') }) }}
          <button type="button" class="btn small primary" data-testid="home-keep" @click="keeping = true">{{ t(monthly(h) ? 'fy.g.keep_rent' : 'fy.g.keep_sale') }}</button></template>
        <template v-else>⚠ {{ t('fy.g.bar') }}</template>
      </div>
      <div v-if="mine" class="card hp-mine" data-testid="home-mine" :data-status="mine.status">
        <div class="st"><b :class="mine.status">{{ t('fy.st.' + mine.status) }}</b>
          <span>{{ phaseName(h) }}</span>
          <span v-if="h.phase === 'talking' && mine.talking_until" class="muted">{{ t('fy.talking_until', { d: houseDay(mine.talking_until) }) }}</span>
          <span v-else-if="!ended" class="muted">{{ t('fy.ends_on', { d: houseDay(mine.expires_at) }) }}</span></div>
        <small class="muted" data-testid="home-mine-stats">{{ t('fy.mine_stats', { v: mine.views, f: mine.favs, c: mine.chats, r: mine.reveals }) }}</small>
        <!-- one the platform took down has nothing left to do but delete it; one put away waits for it -->
        <div class="ops">
          <template v-if="mine.status !== 'removed'">
          <router-link v-if="(h.phase === 'open' || h.phase === 'talking') && mine.status !== 'folded'" :to="`/homes/${h.code}/edit`" class="btn small" data-testid="home-edit">{{ t('fy.edit') }}</router-link>
          <button v-if="h.phase === 'open' && mine.status === 'published'" type="button" class="btn small" :disabled="busy" data-testid="home-talking" @click="phase('talking')">{{ t('fy.talking') }}</button>
          <button v-if="h.phase === 'talking' && mine.status !== 'folded'" type="button" class="btn small" :disabled="busy" data-testid="home-reopen" @click="phase('open')">{{ t('fy.reopen_' + h.deal) }}</button>
          <button v-if="h.phase === 'open' || h.phase === 'talking'" type="button" class="btn small" :disabled="busy" data-testid="home-done" @click="phase('done')">{{ t('fy.done_' + h.deal) }}</button>
          <button v-if="canRenew" type="button" class="btn small primary" :disabled="busy" data-testid="home-renew" @click="renew">{{ h.phase === 'expired' ? t('fy.relist') : t('fy.renew') }}</button>
          <button v-if="h.phase === 'open' || h.phase === 'talking'" type="button" class="btn small" :disabled="busy" data-testid="home-off" @click="phase('off')">{{ t('fy.take_off') }}</button>
          </template>
          <button type="button" class="btn small link bad" data-testid="home-delete" @click="remove">{{ t('fy.delete') }}</button>
        </div>
        <div v-if="mine.post_id" class="feed-row"><router-link :to="`/p/${mine.post_id}`" class="lnk" data-testid="home-fed">📣 {{ t('fy.feed.see') }}</router-link></div>
        <template v-else-if="canFeed">
          <div v-if="route.query.unfed" class="banner small" data-testid="home-unfed">{{ t('fy.feed.failed') }}</div>
          <div v-if="mine && route.query.papers" class="banner small" data-testid="home-papers-gone">{{ t('fy.ck.moved') }}
            <router-link :to="`/me/homes/${h.code}/check`" class="lnk">{{ t('fy.ck.btn') }} ›</router-link></div>
          <button v-if="!feeding" type="button" class="btn small feed-b" data-testid="home-feed" @click="feeding = true">📣 {{ t('fy.feed.send') }}</button>
          <div v-else class="feed-row"><input v-model="feedWords" maxlength="200" :placeholder="t('fy.feed.words_ph')" data-testid="home-feed-words" />
            <button type="button" class="btn small primary" :disabled="busy" data-testid="home-feed-go" @click="toFeed">{{ t('fy.feed.go') }}</button></div>
        </template>
        <template v-if="fits.length">
          <button type="button" class="btn link small fit-b" data-testid="home-fits" @click="fitsOpen = !fitsOpen">🔎 {{ t('fy.fit.n', { n: fits.length }) }} {{ fitsOpen ? '▴' : '▾' }}</button>
          <div v-if="fitsOpen" class="fits" data-testid="home-fits-list">
            <input v-model="fitBody" maxlength="200" :placeholder="t('fy.w.body_ph')" data-testid="home-fit-body" />
            <div v-for="w in fits" :key="w.code" class="fit" data-testid="home-fit" :data-code="w.code">
              <router-link :to="`/homes/wanted/${w.code}`" class="grow"><b>{{ wantBudget(w) }}</b><small>{{ wantShape(w) }}</small>
                <small v-if="w.note" class="muted">“{{ w.note }}”</small></router-link>
              <small v-if="w.answered?.includes(h.code)" class="muted">{{ t('fy.w.sent') }}</small>
              <button v-else type="button" class="btn small primary" :disabled="!!fitting" data-testid="home-fit-send" @click="sendFit(w)">{{ t('fy.fit.send') }}</button>
            </div>
          </div>
        </template>
      </div>

      <section class="hp-media" data-testid="home-media">
        <div class="hp-big">
          <VideoPlayer v-if="slide?.kind === 'video'" :key="slide.m.url" :m="slide.m" />
          <img v-else-if="slide" :key="slide.url" :src="slide.url" alt="" />
          <span v-if="slides.length > 1" class="count">{{ at + 1 }} / {{ slides.length }}</span>
        </div>
        <div v-if="h.plans_list.length || h.renders.length" class="hp-kinds">
          <button type="button" :class="{ on: shown === 'media' }" @click="shown = 'media'; at = 0">{{ t('fy.photos') }}</button>
          <button v-if="h.plans_list.length" type="button" :class="{ on: shown === 'plans' }" data-testid="home-plans" @click="shown = 'plans'; at = 0">{{ t('fy.plans') }}</button>
          <button v-if="h.renders.length" type="button" :class="{ on: shown === 'renders' }" data-testid="home-renders" @click="shown = 'renders'; at = 0">{{ t('fy.renders') }}</button>
        </div>
        <div v-if="slides.length > 1" class="hp-thumbs">
          <button v-for="(s, i) in slides" :key="i" type="button" :class="{ on: i === at }" :aria-label="`${i + 1} / ${slides.length}`" data-testid="home-thumb" @click="at = i">
            <img v-if="s.kind === 'photo'" v-small="72" :src="s.url" alt="" loading="lazy" />
            <template v-else><img v-if="s.m.poster" v-small="72" :src="s.m.poster" alt="" loading="lazy" /><i>▶</i></template>
          </button>
        </div>
      </section>

      <div class="hp-cols">
        <div class="hp-main">
          <section class="card hp-head">
            <h1 data-testid="home-title">{{ h.title }}</h1>
            <p class="price"><b data-testid="home-price">{{ housePrice(h) }}</b>
              <small v-if="!monthly(h) && h.per_sqm">{{ housePerUnit(h) }}</small>
              <span v-if="h.was_price && h.was_price > h.price" class="cut">{{ t('fy.cut', { p: m$(h.was_price - h.price) }) }}</span></p>
            <p class="shape"><span v-if="h.deal === 'biz' && h.biz_deal" class="bizd" data-testid="home-biz">{{ t('fy.biz.' + h.biz_deal) }}</span>{{ houseShape(h) }}<template v-if="h.deal === 'rent'"> · {{ moveText(h.move_in) }}</template>
              <template v-if="h.kind === 'presale' && h.handover"> · {{ t('fy.handover_on', { d: h.handover }) }}</template></p>
            <p class="where">📍 {{ houseWhere(h) }}</p>
            <div v-if="up && up.total" class="up" data-testid="home-upfront">
              <b>{{ t('fy.upfront_h') }} {{ m$(up.total) }}</b>
              <span v-if="up.advance">{{ t('fy.upfront_adv', { n: h.advance_months ?? 0 }) }} {{ m$(up.advance) }}</span>
              <span v-if="up.deposit">+ {{ t('fy.upfront_dep', { n: h.deposit_months ?? 0 }) }} {{ m$(up.deposit) }}</span>
              <span v-if="up.agent_fee">+ {{ t('fy.upfront_agent') }} {{ m$(up.agent_fee) }}</span>
              <small>{{ t('fy.upfront_note') }}</small>
            </div>
            <p v-if="h.sale_note" class="sale-note" data-testid="home-sale-note">{{ h.sale_note }}</p>
            <div v-if="h.same" class="same" data-testid="home-same">
              <span>{{ t(monthly(h) ? 'fy.same.rent' : 'fy.same.sale', { n: h.same.n, range: rangeText(h.same.min, h.same.max, h.currency), median: m$(h.same.median) }) }}</span>
              <small>{{ t('fy.b.ask_note') }}<template v-if="h.building_code"> · <router-link :to="`/homes/b/${h.building_code}`" class="lnk">{{ t('fy.b.see') }} ›</router-link></template></small>
            </div>
          </section>

          <section class="card" data-testid="home-marks">
            <h3>{{ t('fy.pp.h') }}</h3>
            <p v-for="m in marks" :key="m.id" class="mark" :data-mark="m.id"><b>✓ {{ m.name }}</b><small>{{ m.what }}</small></p>
            <p v-if="!marks.length" class="mark none" data-mark="none"><b>{{ t('fy.unchecked') }}</b><small>{{ t('fy.pp.none_d') }}</small></p>
            <p class="small muted mk-not">{{ t('fy.pp.not') }}</p>
            <router-link v-if="mine && !h.papers" :to="`/me/homes/${h.code}/check`" class="lnk small" data-testid="home-check-link">{{ t('fy.ck.btn') }} ›</router-link>
          </section>

          <section class="card" data-testid="home-needs">
            <h3>{{ t('fy.need_h') }}</h3>
            <dl class="needs">
              <template v-for="[k, v, id] in needs" :key="id">
                <dt>{{ t(k) }}</dt><dd :class="{ unsaid: !v }" :data-need="id">{{ v || t('fy.not_said') }}
                  <template v-if="id === 'presale_no' && h.presale_no">
                    <span v-if="h.presale_no.checked_at" class="lts-ok" data-testid="home-presale-checked">✓ {{ t('fy.lts_checked', { d: houseDay(h.presale_no.checked_at) }) }}</span>
                    <a v-if="h.presale_no.url" :href="h.presale_no.url" target="_blank" rel="noopener nofollow" class="small lts-go">{{ t('fy.no_check') }}</a>
                    <small v-if="!h.presale_no.checked_at" class="lts-note">{{ t('fy.lts_note') }}</small>
                  </template></dd>
              </template>
            </dl>
          </section>

          <section v-if="seen && seen.total" class="card seen" data-testid="home-seen">
            <h3>{{ t('fy.seen.h') }}</h3>
            <p class="sum" data-testid="home-seen-sum">{{ t('fy.seen.sum', { t: seen.total, s: seen.same }) }}</p>
            <div v-for="(s, i) in seen.said.slice(0, 5)" :key="i" class="said" data-testid="home-seen-said" :data-answer="s.answer">
              <span class="who">{{ s.who || '·' }}</span>
              <span class="grow"><b :class="s.answer">{{ saidText(s) }}</b><small v-if="s.note">{{ s.note }}</small>
                <small v-if="s.reply" class="reply">{{ t('fy.seen.reply', { r: s.reply }) }}</small></span>
              <small class="muted">{{ houseDay(s.at) }}</small>
            </div>
            <small class="muted">{{ t('fy.seen.note') }}</small>
          </section>

          <section v-if="h.items.length || h.amenities.length" class="card">
            <template v-if="h.items.length"><h3>{{ t('fy.items_h') }}</h3>
              <p class="icons"><span v-for="x in h.items" :key="x">{{ t('fy.item.' + x) }}</span></p></template>
            <template v-if="h.amenities.length"><h3>{{ t('fy.amen_h') }}</h3>
              <p class="icons"><span v-for="x in h.amenities" :key="x">{{ t('fy.item.' + x) }}</span></p></template>
          </section>

          <section v-if="h.intro || h.view_times || h.langs.length" class="card">
            <h3>{{ t('fy.intro_h') }}</h3>
            <p v-if="h.intro" class="intro" data-testid="home-intro">{{ h.intro }}</p>
            <p v-if="h.view_times" class="small"><b>{{ t('fy.view_times') }}</b>：{{ h.view_times }}</p>
            <p v-if="h.langs.length" class="small"><b>{{ t('fy.langs') }}</b>：{{ h.langs.map(langLabel).join('、') }}</p>
          </section>

          <section class="card" data-testid="home-where">
            <h3>{{ t('fy.where_h') }}</h3>
            <p>{{ where }}<template v-if="h.distance_km != null"> · {{ houseWhere({ distance_km: h.distance_km }) }}</template></p>
            <p class="small muted">{{ h.point.circle_m ? t('fy.where_circle') : t('fy.where_building') }}</p>
            <p v-if="h.building_code"><router-link :to="`/homes/b/${h.building_code}`" class="lnk" data-testid="home-building">🏢 {{ t('fy.b.see') }}：{{ h.building }} ›</router-link></p>
            <p v-if="h.places?.length" class="places" data-testid="home-places">
              <span v-for="p in h.places" :key="p.slot" :data-slot="p.slot">{{ fromText(p) }}</span>
              <small class="muted">{{ t('fy.pl.straight') }} · <button type="button" class="lnk" @click="openPlaces">{{ t('fy.pl.change') }}</button></small>
            </p>
            <p v-else-if="!ended"><button type="button" class="lnk" data-testid="home-places-set" @click="openPlaces">📍 {{ t('fy.pl.set_long') }}</button></p>
          </section>

          <section v-if="h.prices.length > 1" class="card">
            <h3>{{ t('fy.prices_h') }}</h3>
            <p v-for="p in h.prices" :key="p.at" class="small">{{ houseDay(p.at) }} · {{ m$(p.price) }}</p>
          </section>
        </div>

        <aside class="hp-side">
          <section class="card hp-who" data-testid="home-lister">
            <h3>{{ t('fy.lister_h') }}</h3>
            <div class="who-row">
              <router-link v-if="faceTo" :to="faceTo"><img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...(face?.name || '?')][0] }}</span></router-link>
              <span class="grow"><b>{{ face?.name }}</b>
                <small><span class="role">{{ roleName(h.role) }}</span> <template v-if="!store && !marks.length">{{ t('fy.unchecked') }}</template></small>
                <small v-if="h.lister.agent" data-testid="home-agent">{{ t('fy.agent_h') }}：{{ h.lister.agent.name }}</small>
                <small v-if="h.lister.joined" class="muted">{{ t('fy.joined', { d: houseDate(h.lister.joined) }) }}<template v-if="h.lister.listed"> · {{ t('fy.listed_n', { n: h.lister.listed }) }}</template></small></span>
            </div>
            <div v-if="numbers.length" class="nos" data-testid="home-license">
              <p v-for="x in numbers" :key="x.id" :data-no="x.id"><small class="muted">{{ x.who }}</small> {{ licenseText(x.no) }}
                <span v-if="licenseChecked(x.no)" class="okno">✓ {{ t('fy.no_checked') }}</span>
                <a v-else-if="x.no.url" :href="x.no.url" target="_blank" rel="noopener nofollow" class="small">{{ t('fy.no_check') }}</a></p>
            </div>
            <router-link v-if="store && faceTo" :to="faceTo" class="small more-homes" data-testid="home-store-link">{{ t('fy.store_homes') }} ›</router-link>
            <p v-if="h.lister_missed" class="small missed" data-testid="home-lister-missed">⚠ {{ t('fy.missed') }}</p>
            <template v-if="!mine && !ended">
              <router-link v-if="h.my_thread" :to="`/me/deals/${h.my_thread}`" class="btn primary block" data-testid="home-chat-open">{{ t('fy.chat_open') }}</router-link>
              <form v-else class="ask" data-testid="home-ask" @submit.prevent="sendAsk()">
                <div class="qs"><button v-for="k in quick" :key="k" type="button" :disabled="asking" data-testid="home-quick" @click="sendAsk(t(k))">{{ t(k) }}</button></div>
                <textarea id="h-ask" v-model="ask" rows="2" maxlength="500" :placeholder="t('fy.chat_ph')" data-testid="home-ask-text"></textarea>
                <button class="btn primary block" :disabled="!ask.trim() || asking" data-testid="home-chat">{{ t('fy.chat') }}</button>
              </form>
              <div v-if="mv" class="mv" data-testid="home-my-viewing" :data-state="mv.state">
                <template v-if="mvPast">{{ t('fy.v.mine.how') }} <router-link :to="`/me/viewings?said=${mv.id}`" data-testid="home-my-viewing-say">{{ t('fy.mv.say') }} ›</router-link></template>
                <template v-else>{{ t('fy.v.mine.' + mv.state, { d: whenText(mv.at) }) }} <router-link :to="`/me/deals/${mv.thread_id}`">{{ t('fy.v.go_chat') }} ›</router-link></template>
              </div>
              <button v-else-if="h.phase === 'open' || h.phase === 'talking'" type="button" class="btn block" data-testid="home-viewing" @click="openViewing">🏠 {{ t('fy.v.ask') }}</button>
              <template v-if="h.phone">
                <div v-if="nums" class="nums" data-testid="home-numbers">
                  <p><b>{{ prettyPhone(nums.phone) }}</b> <a :href="telHref(nums.phone)" class="btn small">{{ t('fy.call') }}</a>
                    <button type="button" class="btn small" @click="copy(nums.phone)">{{ copied === nums.phone ? t('fy.copied') : t('fy.copy') }}</button></p>
                  <p v-for="k in HOUSE_MESSENGERS.filter(k => nums?.messengers[k])" :key="k" class="small">{{ t('fy.msg.' + k) }}：
                    <a v-if="k === 'whatsapp'" :href="waHref(nums.messengers[k])" target="_blank" rel="noopener">{{ nums.messengers[k] }}</a><template v-else>{{ nums.messengers[k] }}</template></p>
                  <small v-if="nums.left != null" class="muted">{{ t('fy.left', { n: nums.left }) }}</small>
                </div>
                <button v-else type="button" class="btn block" :disabled="busy" data-testid="home-reveal" @click="reveal">{{ customer.verified ? t('fy.reveal') : t('fy.reveal_login') }}</button>
              </template>
              <p v-else class="small muted">{{ t('fy.no_phone') }}</p>
              <button type="button" class="btn block fav" :class="{ on: h.fav }" data-testid="home-fav" @click="toggleFav">{{ h.fav ? '♥ ' + t('fy.faved') : '♡ ' + t('fy.fav') }}</button>
            </template>
            <p class="no-pay">🛡 {{ t('fy.no_pay') }}</p>
          </section>
          <section class="card hp-safe"><h4>🛡 {{ t('fy.safety_h') }}</h4><p>{{ t('fy.safety') }}</p></section>
          <p class="small muted foot">
            <template v-if="h.published_at">{{ t('fy.posted_on', { d: houseDate(h.published_at) }) }} · </template>{{ t('fy.code', { c: h.code }) }}</p>
        </aside>
      </div>
    </article>

    <div v-if="menu && h" class="sheet-mask" @click.self="menu = false">
      <div class="sheet hp-sheet" data-testid="home-menu-sheet">
        <button type="button" class="it" data-testid="home-share" @click="share">{{ t('fy.sh.menu') }}</button>
        <template v-if="!mine && !ended">
          <span v-if="h.my_gone" class="it muted" data-testid="home-gone-said">{{ t('fy.g.said') }}</span>
          <button v-else type="button" class="it" data-testid="home-gone" @click="openGone">{{ t(monthly(h) ? 'fy.g.say' : 'fy.g.say_sale') }}</button>
        </template>
        <button v-if="!mine && !reported" type="button" class="it" data-testid="home-report" @click="openReport">{{ t('fy.report') }}</button>
        <button type="button" class="it muted" @click="menu = false">{{ t('close') }}</button>
      </div>
    </div>
    <div v-if="reporting" class="sheet-mask" @click.self="reporting = false">
      <form class="sheet" data-testid="home-report-sheet" @submit.prevent="sendReport">
        <div class="sheet-head"><b>{{ t('fy.rp.h') }}</b></div>
        <div class="sheet-body rps">
          <label v-for="r in HOUSE_REPORTS" :key="r" class="rp"><input v-model="rp.reason" type="radio" :value="r" :data-reason="r" /> {{ t('fy.rp.' + r) }}</label>
          <textarea v-model="rp.note" rows="2" maxlength="300" :placeholder="t('fy.rp.note')"></textarea>
          <small class="muted">{{ t('fy.rp.rule') }}</small>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!rp.reason" data-testid="home-report-send">{{ t('fy.rp.go') }}</button></div>
      </form>
    </div>
    <HomeShare v-if="sharing && h" :h="h" @close="sharing = false" />
    <HouseViewingSheet v-if="viewing && h" :code="h.code" :view-times="h.view_times" @close="viewing = false" @done="viewed" />
    <div v-if="going && h" class="sheet-mask" @click.self="going = false">
      <div class="sheet hp-sheet" data-testid="home-gone-sheet">
        <div class="sheet-head"><b>{{ t('fy.g.h') }}</b></div>
        <button type="button" class="it" data-testid="home-gone-done" @click="sendGone('done')">{{ t('fy.g.done') }}</button>
        <button type="button" class="it" data-testid="home-gone-gone" @click="sendGone('gone')">{{ t('fy.g.gone') }}</button>
        <button type="button" class="it muted" @click="going = false">{{ t('close') }}</button>
      </div>
    </div>
    <div v-if="keeping && h" class="sheet-mask" @click.self="keeping = false">
      <form class="sheet" data-testid="home-keep-sheet" @submit.prevent="keep">
        <div class="sheet-head"><b>{{ t('fy.g.code_h') }}</b></div>
        <div class="sheet-body rps">
          <p v-if="keepSent" class="small muted">{{ t('fy.g.code_sent') }}</p>
          <div class="kc"><input v-model="keepOtp" inputmode="numeric" maxlength="8" :placeholder="t('fy.g.code_ph')" data-testid="home-keep-code" />
            <button type="button" class="btn small" data-testid="home-keep-send-code" @click="sendKeepCode">{{ t('fy.g.send_code') }}</button></div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!keepOtp.trim()" data-testid="home-keep-ok">{{ t('fy.g.ok') }}</button></div>
      </form>
    </div>
    <HousePlaces v-if="showPlaces" @close="showPlaces = false" @saved="void load()" />
    <div v-if="note" class="hp-note" role="status" data-testid="home-note">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
.hp { display: grid; gap: 12px; }
.hp-ended { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; background: #f3ebe0; color: #6b5444; font-weight: 600; }
.lnk { color: var(--red); font-weight: 400; }
button.lnk { border: 0; background: none; padding: 0; font: inherit; cursor: pointer; min-height: 0; color: var(--red); }
.hp-mine { display: grid; gap: 6px; border: 1.5px dashed #e3c9a3; }
.hp-mine .feed-b { width: fit-content; }
.hp-mine .feed-row { display: flex; gap: 8px; align-items: center; }
.hp-mine .feed-row input { flex: 1; min-width: 0; font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; background: #fffaf2; }
.hp-mine .st { display: flex; flex-wrap: wrap; gap: 8px; align-items: baseline; font-size: 14px; }
.hp-mine .st b { color: #23784b; } .hp-mine .st b.pending { color: #a15c07; } .hp-mine .st b.folded, .hp-mine .st b.removed { color: var(--red); }
.ops { display: flex; flex-wrap: wrap; gap: 8px; }
.bad { color: var(--red); }
.hp-media { display: grid; gap: 8px; }
.hp-big { position: relative; background: #1e1611; border-radius: 12px; overflow: hidden; aspect-ratio: 16 / 10; display: grid; place-items: center; }
.hp-big > img { width: 100%; height: 100%; object-fit: contain; display: block; }
.hp-big :deep(.vp), .hp-big :deep(video) { width: 100%; height: 100%; }
.count { position: absolute; right: 10px; bottom: 10px; font-size: 12px; color: #fff; background: rgba(0, 0, 0, .55); border-radius: 6px; padding: 1px 7px; }
.hp-kinds { display: flex; gap: 6px; }
.hp-kinds button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 3px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.hp-kinds button.on { border-color: var(--red); color: var(--red); background: #fbeee9; }
.hp-thumbs { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.hp-thumbs button { position: relative; flex: none; width: 72px; height: 54px; padding: 0; border: 2px solid transparent; border-radius: 8px; overflow: hidden; background: #2a201a; cursor: pointer; opacity: .75; }
.hp-thumbs button.on { border-color: var(--red); opacity: 1; }
.hp-thumbs img { width: 100%; height: 100%; object-fit: cover; display: block; }
.hp-thumbs i { position: absolute; inset: 0; display: grid; place-items: center; color: #fff; font-style: normal; font-size: 18px; text-shadow: 0 1px 3px rgba(0, 0, 0, .6); }
.hp-cols { display: grid; gap: 12px; }
.hp.pc .hp-cols { grid-template-columns: minmax(0, 1fr) 340px; align-items: start; gap: 18px; }
.hp-main, .hp-side { display: grid; gap: 12px; min-width: 0; align-content: start; }
.hp.pc .hp-side { position: sticky; top: 12px; }
/* a computer: who has it beside the pictures, not under them, and the pictures
   no taller than leaves the price in sight (docs/PAGE_WIDTH.md) */
@media (min-width: 1280px) {
  .hp.pc { grid-template-columns: minmax(0, 1fr) 360px; column-gap: 20px; grid-auto-flow: row dense; align-items: start; }
  .hp.pc > * { grid-column: 1 / -1; }
  .hp.pc > .hp-media { grid-column: 1; }
  .hp.pc .hp-cols { display: contents; }
  .hp.pc .hp-main { grid-column: 1; }
  .hp.pc .hp-side { grid-column: 2; grid-row: span 2; }
  .hp-big { aspect-ratio: auto; height: clamp(360px, 56vh, 620px); }
}
@media (min-width: 1600px) {
  .hp.pc { grid-template-columns: minmax(0, 1fr) 420px; column-gap: 24px; }
}
.card h3 { margin: 0 0 8px; font-size: 16px; }
.hp-head h1 { margin: 0 0 6px; font-size: 19px; line-height: 1.35; }
.price { margin: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; }
.price b { font-size: 24px; color: var(--red); }
.price small { color: var(--muted); }
.cut { font-size: 12px; color: var(--red); background: #fbe6e1; border-radius: 4px; padding: 0 6px; }
.shape, .where { margin: 4px 0 0; font-size: 14px; color: #6b5444; }
.up { margin-top: 10px; display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: baseline; background: #fff3d8; border: 1px solid #f2d79c; border-radius: 10px; padding: 8px 12px; font-size: 13.5px; color: #8a4b0f; }
.up b { width: 100%; font-size: 15px; }
.up small { width: 100%; color: #a07a4a; font-size: 12px; }
.sale-note { margin: 10px 0 0; font-size: 13px; color: #6b5444; background: #f3ebe0; border-radius: 8px; padding: 6px 10px; }
.same { margin: 10px 0 0; display: grid; gap: 2px; font-size: 13.5px; background: #f6f0e6; border-radius: 8px; padding: 8px 10px; }
.same small { font-size: 12px; color: var(--muted); }
.places { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: baseline; }
.places span { font-weight: 600; }
.needs { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 6px 14px; margin: 0; font-size: 14px; }
.needs dt { color: var(--muted); }
.needs dd { margin: 0; }
.needs dd.unsaid { color: #b3a08d; }
.icons { display: flex; flex-wrap: wrap; gap: 6px; margin: 0 0 10px; }
.icons span { font-size: 13px; background: #f3ebe0; border-radius: 6px; padding: 2px 9px; }
.intro { white-space: pre-wrap; margin: 0 0 8px; line-height: 1.7; font-size: 14.5px; }
.hp-who { display: grid; gap: 10px; }
.hp-who h3 { margin: 0; }
.hp-who .who-row { display: flex; gap: 10px; align-items: center; }
.ava { width: 44px; height: 44px; border-radius: 50%; object-fit: cover; display: block; }
.ava.ph { display: grid; place-items: center; background: #a3412f; color: #fff; font-size: 18px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.role { font-size: 12px; border: 1px solid #d9c6ae; border-radius: 4px; padding: 0 5px; color: #6b5444; }
.nos { display: grid; gap: 4px; background: #faf5ec; border-radius: 8px; padding: 8px 10px; }
.mark { display: grid; gap: 2px; margin: 0 0 8px; }
.mark b { color: #23784b; font-size: 14px; }
.mark.none b { color: var(--muted); }
.mark small { color: var(--muted); font-size: 12.5px; line-height: 1.5; }
.mk-not { margin: 0 0 6px; font-size: 12.5px; }
.nos p { margin: 0; font-size: 13px; line-height: 1.5; }
.nos .okno { color: #2f7d3a; font-size: 12px; }
.lts-ok { color: #2f7d3a; font-size: 12px; margin-left: 6px; }
.lts-go { margin-left: 6px; }
.lts-note { display: block; color: var(--muted); font-size: 12px; }
.more-homes { color: var(--red); text-decoration: none; }
.bizd { display: inline-block; font-size: 12px; color: #fff; background: #a5532a; border-radius: 4px; padding: 0 6px; margin-inline-end: 6px; }
.ask { display: grid; gap: 8px; }
.qs { display: flex; flex-wrap: wrap; gap: 6px; }
.qs button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 4px 10px; font: inherit; font-size: 13px; cursor: pointer; }
.ask textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: none; }
.nums { display: grid; gap: 4px; }
.nums p { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.nums b { font-size: 17px; }
.fav.on { color: var(--red); border-color: var(--red); }
.no-pay { margin: 0; font-size: 13px; color: #8a5a24; text-align: center; }
.hp-safe { background: #fff8e6; }
.hp-safe h4 { margin: 0 0 6px; font-size: 15px; }
.hp-safe p { margin: 0; font-size: 13px; line-height: 1.7; color: #8a5a24; }
.foot { text-align: center; }
.hp-menu-b { font-size: 22px; line-height: 1; color: inherit; }
.hp-sheet { display: grid; padding: 8px 0; }
.hp-sheet .it { border: 0; background: none; padding: 14px 18px; font: inherit; font-size: 15px; text-align: start; cursor: pointer; }
.rps { display: grid; gap: 8px; }
.rp { display: flex; gap: 8px; align-items: center; font-size: 14px; }
.rps textarea { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; resize: none; }
.hp-gone { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; background: #fff3d0; color: #7a5208; border: 1px solid #f0d58c; }
.fit-b { justify-self: start; color: var(--red); }
.fits { display: grid; gap: 8px; }
.fits input { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
.fit { display: flex; gap: 10px; align-items: center; border-top: 1px solid var(--line); padding-top: 8px; }
.fit a { text-decoration: none; color: var(--ink); }
.fit small { display: block; font-size: 12.5px; }
.seen .sum { margin: 0 0 8px; font-size: 14px; color: #23784b; font-weight: 600; }
.said { display: flex; gap: 10px; align-items: flex-start; padding: 6px 0; border-top: 1px solid var(--line); font-size: 13.5px; }
.said .who { flex: none; width: 26px; height: 26px; border-radius: 50%; background: #efe3d1; display: grid; place-items: center; font-size: 12px; color: #6b5444; }
.said b { font-weight: 600; } .said b.same { color: #23784b; } .said b.differs { color: #a15c07; }
.said small { display: block; color: #6b5444; }
.said .reply { color: var(--muted); }
.missed { margin: 0; color: #a15c07; }
.mv { font-size: 13.5px; background: #f1f8f3; border: 1px solid #cfe6d6; border-radius: 10px; padding: 8px 10px; color: #23583a; }
.mv a { color: var(--red); }
.hp-sheet .sheet-head { padding: 6px 18px 10px; }
.kc { display: flex; gap: 8px; }
.kc input { flex: 1; min-width: 0; font: inherit; font-size: 16px; letter-spacing: 2px; border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
.hp-note { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
