<script setup lang="ts">
// 汇率 (docs/EXCHANGE_RATE_DESIGN.md §6): /rates and /rates/cny-php.
// A phone: /rates is the red top with where you are and the data's day, the
// big card (人民币, or 美元 in China, HL4), the list (HL5), converting (HL6)
// and the foot (HL7); /rates/cny-php is one pair: the big number, the chart,
// the central bank's own rate, converting and the amounts (HL8). A computer
// or an iPad held sideways: the pair on the left and the lists on the right
// (HL9), /rates showing the big card's pair. Only shown: nothing to buy,
// change or send (HL39).
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { locale, t } from '../../i18n'
import { wide } from '../../wide'
import { shareUrl } from '../../share'
import { pageTitle } from '../../seo'
import '../../ratesTexts'
import CustomerNav from '../me/CustomerNav.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import { ccyName, changeClass, changeText, colon, countryFlag, dayText, flag, humanText, loadBoard, loadHistory, pairPath, parsePair, regionName, riseText, sig, unitText, yearDay, type RateBoard, type RateRow } from '../../rates'
import RateChart from './RateChart.vue'
import RateConvert from './RateConvert.vue'
import RateAmounts from './RateAmounts.vue'
import RateFoot from './RateFoot.vue'
import RateList from './RateList.vue'
import RateSpark from './RateSpark.vue'
import RateCountry from './RateCountry.vue'
import RateEdit from './RateEdit.vue'
import RateShare from './RateShare.vue'
import './rates.css'

const props = defineProps<{ pair?: string }>()
const route = useRoute(), router = useRouter()
const board = ref<RateBoard | null>(null)
const failed = ref(false)
let asked = 0
async function load() {
  const n = ++asked
  failed.value = false
  try {
    const b = await loadBoard()
    if (n === asked) board.value = b // Japan's, asked before Thailand's, may come after it
  } catch { if (n === asked) failed.value = true }
}
onMounted(load)
watch(locale, load)

// the pair in the address wins over where you are (HL11)
const parsed = computed(() => props.pair ? parsePair(props.pair) : null)
watch(() => props.pair, p => { if (p && !parsePair(p)) void router.replace('/rates') }, { immediate: true })
const sel = computed<[string, string] | null>(() => parsed.value ?? (board.value?.hero ? [board.value.hero.base, board.value.hero.quote] : null))
const detail = computed(() => !!parsed.value || wide.value)

// the pair's numbers: the board has the big card's and the list's, any
// other pair comes with its week (HL42)
const row = ref<RateRow | null>(null)
const noRow = ref(false)
const rowFailed = ref(false)
const pairNotes = ref<Record<string, string>>({})
const pairPushed = ref<Record<string, string>>({})
let rowAsked = 0
async function loadRow() {
  const n = ++rowAsked
  const s = sel.value, b = board.value
  noRow.value = rowFailed.value = false
  pairNotes.value = {}
  pairPushed.value = {}
  if (!s) { row.value = null; return }
  const mine = [b?.hero, ...(b?.rows ?? [])].find(r => r && r.base === s[0] && r.quote === s[1])
  row.value = mine ?? null
  // the board has the notes of the big card's two moneys, not the list's
  if (mine && !parsed.value) return
  try {
    const h = await loadHistory(s[0], s[1], '1w')
    if (n !== rowAsked) return
    pairNotes.value = h.notes ?? {}
    pairPushed.value = h.pushed ?? {}
    if (mine) return
    // over 15 days without a price is none (HL31): it still comes with the last
    noRow.value = !h.row || !!h.no_data
    row.value = noRow.value ? null : h.row
  } catch { if (n === rowAsked && !mine) rowFailed.value = true }
}
watch([sel, board], loadRow, { immediate: true })

const title = computed(() => sel.value && parsed.value ? `${ccyName(sel.value[0])} → ${ccyName(sel.value[1])}` : t('xr.title'))
// the server's title stays on the first page (seo.ts)
watch(title, v => { pageTitle(v) }, { immediate: true })

// the central bank's own rate for the pair, either way round (HL36)
const officials = computed(() => {
  const b = board.value, s = sel.value, r = row.value
  if (!b || !s || !r) return []
  return b.official.flatMap(o => {
    const v = o.base === s[0] && o.quote === s[1] ? o.v : o.base === s[1] && o.quote === s[0] ? 1 / o.v : 0
    return v ? [{ ...o, text: `${unitText(r.unit)} ${ccyName(s[0])} = ${sig(v * r.unit, 5)} ${ccyName(s[1])}`, blend: o.blend ? sig((o.base === s[0] ? o.blend : 1 / o.blend) * r.unit, 4) : '' }] : []
  })
})
const allOfficials = computed(() => (board.value?.official ?? []).map(o => {
  const u = o.v < 1 ? (o.v < 0.0001 ? 1000000 : o.v < 0.01 ? 10000 : 100) : 1
  return { ...o, text: `${unitText(u)} ${ccyName(o.base)} = ${sig(o.v * u, 5)} ${ccyName(o.quote)}`, blend: o.blend ? sig(o.blend * u, 4) : '' }
}))
const notes = computed(() => {
  const b = board.value, s = sel.value
  if (!b || !s) return []
  return [...new Set([...new Set(s)].map(c => b.notes?.[c] || pairNotes.value[c]))].filter((n): n is string => !!n)
})
// the currencies on view whose prices the platform pushes (OPS_API_DESIGN.md YY81)
const footPushed = computed(() => {
  const b = board.value, s = sel.value
  if (!b) return {}
  if (!s) return b.pushed ?? {}
  const all = { ...pairPushed.value, ...(b.pushed ?? {}) }
  return Object.fromEntries([...new Set(s)].filter(c => c in all).map(c => [c, all[c]]))
})
// no price of the pair is the central banks': the platform gives them all
const footOwn = computed(() => {
  const s = sel.value
  return !!s && Object.keys(footPushed.value).length > 0 && s.every(c => c === 'USD' || c in footPushed.value)
})
// the codes the converter offers
const codes = computed(() => {
  const b = board.value
  if (!b) return []
  return [...new Set([b.local, 'CNY', 'USD', ...(b.hero ? [b.hero.base] : []), ...b.rows.map(r => r.base)])]
})

// the number the page is about, for "数字不对？" (HL48)
const footLine = computed(() => {
  const r = detail.value ? row.value : board.value?.hero
  return r ? `${unitText(r.unit)} ${ccyName(r.base)} = ${sig(r.v * r.unit, 5)} ${ccyName(r.quote)}` : ''
})
const footDay = computed(() => (detail.value ? row.value : board.value?.hero)?.day ?? '')
const picking = ref(false), editing = ref(false)
async function picked() { picking.value = false; await load() }
async function saved() { editing.value = false; await load() }
const placeName = computed(() => board.value ? `${regionName(board.value.country)} · ${ccyName(board.value.local)}` : '')

function back() { if (window.history.state?.back) router.back(); else void router.replace(parsed.value ? '/rates' : '/') }
function swap() { if (sel.value) void router.push(pairPath(sel.value[1], sel.value[0])) }
// a computer gets the QR code and the link (RateShare); a phone its own share sheet
const sharing = ref(false)
// the page the number is on: /rates is another country's to who opens it there
const footPath = computed(() => {
  const r = detail.value ? row.value : board.value?.hero
  return r ? pairPath(r.base, r.quote) : route.path
})
const shareLink = computed(() => shareUrl(location.origin, footPath.value))
async function share() {
  const url = shareLink.value
  if (wide.value || typeof navigator.share !== 'function') { sharing.value = true; return }
  try {
    await navigator.share({ title: title.value, text: footLine.value || title.value, url })
  } catch { /* the customer closed the share sheet */ }
}
</script>

<template>
  <div class="phone xr warm" data-testid="rates-page" :data-ready="!!board || failed">
    <CustomerNav active="home" />
    <!-- a phone: the red top on /rates, the pair's bar on /rates/cny-php -->
    <header v-if="!parsed" class="xr-top">
      <div class="r1">
        <button class="xr-ib" :aria-label="t('back')" @click="back"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <b>{{ t('xr.title') }}</b>
        <span class="acts"><button class="xr-ib" :aria-label="t('xr.share')" @click="share"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="18" cy="5" r="2.5" /><circle cx="6" cy="12" r="2.5" /><circle cx="18" cy="19" r="2.5" /><path d="m8.2 10.8 7.6-4.4M8.2 13.2l7.6 4.4" /></svg></button></span>
      </div>
      <div class="r2">
        <button v-if="board" class="xr-place" data-testid="rate-place" @click="picking = true">
          <span v-if="board.from === 'default'" class="dot" :title="t('xr.guessed')"></span>
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 21s7-6.1 7-11.500A7 7 0 0 0 5 9.500C5 14.9 12 21 12 21z" /><circle cx="12" cy="9.5" r="2.5" /></svg>
          {{ regionName(board.country) }} · {{ ccyName(board.local) }} <small>{{ board.local }}</small>
          <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
        </button>
        <span v-if="board?.from === 'default'" class="xr-guess">{{ t('xr.guessed') }}</span>
        <span v-if="board?.day" class="dt">{{ t('xr.ref_of', { day: dayText(board.day) }) }}</span>
      </div>
    </header>
    <header v-else class="xr-bar">
      <button class="xr-ib" :aria-label="t('back')" data-testid="rate-back" @click="back"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <b>{{ title }}</b>
      <span class="acts">
        <button class="xr-ib" :aria-label="t('xr.swap')" :title="t('xr.swap')" data-testid="rate-swap" @click="swap"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9h15l-4-4M20 15H5l4 4" /></svg></button>
        <button class="xr-ib" :aria-label="t('xr.share')" @click="share"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="18" cy="5" r="2.5" /><circle cx="6" cy="12" r="2.5" /><circle cx="18" cy="19" r="2.5" /><path d="m8.2 10.8 7.6-4.4M8.2 13.2l7.6 4.4" /></svg></button>
      </span>
    </header>
    <!-- a computer: where you are in the crumbs, the place on the right -->
    <div class="xr-crumb">
      <router-link v-if="parsed" to="/rates">{{ t('xr.title') }}</router-link><b v-else>{{ t('xr.title') }}</b>
      <template v-if="parsed && sel"><span aria-hidden="true">›</span><b>{{ ccyName(sel[0]) }} → {{ ccyName(sel[1]) }}</b></template>
      <button v-if="board" class="xr-place" data-testid="rate-place-pc" @click="picking = true">
        <span v-if="board.from === 'default'" class="dot" :title="t('xr.guessed')"></span>
        {{ countryFlag(board.country) }} {{ placeName }} <small>{{ board.local }}</small>
        <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg>
      </button>
    </div>

    <div v-if="failed && !board" class="xr-body"><div class="xr-card xr-empty" data-testid="rates-failed">{{ t('xr.load_failed') }} <button class="xr-b" @click="load">{{ t('retry') }}</button></div></div>
    <div v-else-if="!board" class="xr-body"><div class="xr-empty">{{ t('loading') }}</div></div>
    <template v-else>
    <!-- another country or list that did not load: what is on view is the old one -->
    <div v-if="failed" class="xr-body"><div class="xr-card xr-empty" data-testid="rates-failed">{{ t('xr.load_failed') }} <button class="xr-b" @click="load">{{ t('retry') }}</button></div></div>
    <div class="xr-cols">
      <div class="xr-body">
        <!-- the phone's /rates: the big card, opening its pair -->
        <template v-if="!detail">
          <router-link v-if="board.hero" :to="pairPath(board.hero.base, board.hero.quote)" class="xr-card xr-hero lift" data-testid="rate-hero">
            <span class="xr-pr"><span class="fl" aria-hidden="true">{{ flag(board.hero.base) }}</span>{{ ccyName(board.hero.base) }} {{ board.hero.base }} → {{ ccyName(board.hero.quote) }} {{ board.hero.quote }}
              <span class="go">{{ t('xr.trend') }}<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m9 6 6 6-6 6" /></svg></span></span>
            <span class="xr-big" data-testid="rate-hero-big">{{ unitText(board.hero.unit) }} {{ ccyName(board.hero.base) }} = {{ sig(board.hero.v * board.hero.unit, 5) }} <small>{{ ccyName(board.hero.quote) }}</small></span>
            <span class="xr-line">
              <span class="inv">{{ unitText(board.hero.rev_unit) }} {{ ccyName(board.hero.quote) }} = {{ sig(board.hero.rev_unit / board.hero.v, 4) }} {{ ccyName(board.hero.base) }}</span>
              <span class="xr-chg pill" :class="changeClass(board.hero.change)">{{ changeText(board.hero.change) }}</span>
              <span v-if="board.hero.prev_day">{{ t('xr.vs_day', { day: dayText(board.hero.prev_day) }) }}</span>
              <span v-if="board.hero.stale" class="xr-old">{{ t('xr.stale', { day: yearDay(board.hero.day) }) }}</span>
            </span>
            <span v-if="humanText(board.hero)" class="xr-say"><b v-if="riseText(board.hero)">{{ riseText(board.hero) }}{{ colon() }}</b>{{ humanText(board.hero) }}</span>
            <span :class="changeClass(board.hero.change)"><RateSpark :values="board.hero.spark" :w="300" :h="44" :dot="false" /></span>
          </router-link>
          <div v-else class="xr-card xr-empty" data-testid="rate-no-hero">{{ t('xr.no_data') }}</div>
          <div v-for="n in notes" :key="n" class="xr-note">{{ n }}</div>
          <RateList :board="board" @edit="editing = true" />
          <RateConvert v-if="board.hero" :base="board.hero.base" :quote="board.hero.quote" :v="board.hero.v" :unit="1" :day="board.hero.day" :codes="codes" />
          <RateFoot :board="board" :line="footLine" :day="footDay" :path="footPath" :pushed="footPushed" :own="footOwn" />
        </template>

        <!-- one pair -->
        <template v-else-if="sel">
          <section class="xr-card xr-hero" data-testid="rate-detail">
            <span class="xr-pr"><span class="fl" aria-hidden="true">{{ flag(sel[0]) }}</span>{{ ccyName(sel[0]) }} {{ sel[0] }} → {{ ccyName(sel[1]) }} {{ sel[1] }}
              <span class="go xr-pcacts" style="gap: 6px">
                <button class="xr-b ln" data-testid="rate-swap-pc" @click="swap">{{ t('xr.swap') }}</button>
                <button class="xr-b ln" data-testid="rate-share" @click="share">{{ t('xr.share') }}</button>
              </span></span>
            <template v-if="row">
              <span class="xr-big" data-testid="rate-big">{{ unitText(row.unit) }} {{ ccyName(row.base) }} = {{ sig(row.v * row.unit, 5) }} <small>{{ ccyName(row.quote) }}</small></span>
              <span class="xr-line">
                <span class="inv">{{ unitText(row.rev_unit) }} {{ ccyName(row.quote) }} = {{ sig(row.rev_unit / row.v, 4) }} {{ ccyName(row.base) }}</span>
                <span class="xr-chg pill" :class="changeClass(row.change)">{{ changeText(row.change) }}</span>
                <span v-if="row.prev_day">{{ t('xr.vs_day', { day: dayText(row.prev_day) }) }}</span>
                <span>{{ t('xr.source_day', { day: dayText(row.day) }) }}</span>
                <span v-if="row.stale" class="xr-old" data-testid="rate-stale">{{ t('xr.stale', { day: yearDay(row.day) }) }}</span>
              </span>
              <span v-if="humanText(row)" class="xr-say"><b v-if="riseText(row)">{{ riseText(row) }}{{ colon() }}</b>{{ humanText(row) }}</span>
            </template>
            <span v-else-if="rowFailed" class="xr-empty" data-testid="rate-row-failed">{{ t('xr.load_failed') }} <button class="xr-b" @click="loadRow">{{ t('retry') }}</button></span>
            <span v-else-if="noRow" class="xr-empty" data-testid="rate-no-data">{{ t('xr.no_data') }}</span>
            <span v-else class="xr-empty">{{ t('loading') }}</span>
          </section>
          <div v-for="n in notes" :key="n" class="xr-note">{{ n }}</div>
          <RateChart v-if="!noRow" :base="sel[0]" :quote="sel[1]" />
          <div v-for="o in officials" :key="o.bank + o.base" class="xr-off" data-testid="rate-official">
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v6M12 7.5h.01" /></svg>
            {{ t('xr.official', { bank: o.bank_name }) }} · <b>{{ o.text }}</b><span class="r">{{ dayText(o.day) }}</span>
          </div>
          <div v-if="row" class="xr-tools">
            <RateConvert :base="row.base" :quote="row.quote" :v="row.v" :unit="row.unit" :day="row.day" :codes="codes" />
            <RateAmounts :base="row.base" :quote="row.quote" :v="row.v" :day="row.day" />
          </div>
          <!-- a phone ends the pair with its foot and a way to the others -->
          <template v-if="!wide">
            <RateFoot :board="board" :line="footLine" :day="footDay" :path="footPath" :pushed="footPushed" :own="footOwn" />
            <div class="xr-sech">{{ t('xr.others') }} <router-link to="/rates" class="xr-link r" data-testid="rate-all">{{ t('xr.all_rates') }} ›</router-link></div>
          </template>
        </template>
        <div v-else class="xr-card xr-empty" data-testid="rate-no-hero">{{ t('xr.no_data') }}</div>
      </div>
      <!-- the right column of a computer -->
      <aside v-if="wide" class="xr-body">
        <RateList :board="board" :on="sel ? sel[0] + '-' + sel[1] : ''" @edit="editing = true" />
        <section v-if="allOfficials.length" class="xr-card" data-testid="rate-officials">
          <h3>{{ t('xr.official_t') }}</h3>
          <div v-for="o in allOfficials" :key="o.bank + o.base + o.quote" class="xr-off">
            <span>{{ o.bank_name }} · <b>{{ o.text }}</b></span><span class="r">{{ o.blend ? t('xr.blend', { v: o.blend }) + ' · ' : '' }}{{ dayText(o.day) }}</span>
          </div>
        </section>
        <RateFoot :board="board" :line="footLine" :day="footDay" :path="footPath" :pushed="footPushed" :own="footOwn" />
      </aside>
    </div>
    </template>
    <CustomerTabs active="home" />
    <RateCountry v-if="picking && board" :country="board.country" @close="picking = false" @picked="picked" />
    <RateEdit v-if="editing && board" :board="board" @close="editing = false" @saved="saved" />
    <RateShare v-if="sharing" :url="shareLink" :line="footLine" @close="sharing = false" />
  </div>
</template>
