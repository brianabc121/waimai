<script setup lang="ts">
// The jobs channel (docs/SECONDHAND_JOBS_DESIGN.md §7.3, screen 06): the
// kinds of job in a row, nearest / newest / best paid, a filter, and the
// jobs of stores near the mall's place. No guessing what someone likes.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { FILTER_PERKS, catName, jobError, jobs, langName, myApplications, mySeekerCard, perkName, type JobCard } from '../../jobs'
import { mall, regionName, shortPlace, start } from '../../mall'
import CityLinks from '../mall/CityLinks.vue'
import MallLocation from '../mall/MallLocation.vue'
import MePage from '../me/MePage.vue'
import JobItem from './JobItem.vue'

const router = useRouter()
const FILTER_LANGS = ['zh', 'yue', 'nan', 'en', 'tl'] as const
const KMS = [3, 5, 10, 0] as const

const ask = reactive({ cat: '', q: '', sort: 'near', kind: '', perks: [] as string[], lang: '', minPay: '', minUnit: 'day', km: 10 as number })
const typed = ref('')
const list = ref<JobCard[] | null>(null)
const cats = ref<string[]>([])
const more = ref(false), busy = ref(false), error = ref(''), on = ref(true)
const showLoc = ref(false), showFilter = ref(false)
const applied = ref(new Set<number>())
const noCard = ref(false)

const spot = computed(() => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : null
})
const place = computed(() => mall.loc ? shortPlace(mall.loc.name || regionName(mall.loc.region)) : t('jb.choose_loc'))
const filters = computed(() => (ask.kind ? 1 : 0) + ask.perks.length + (ask.lang ? 1 : 0) + (Number(ask.minPay) > 0 ? 1 : 0))
const narrowed = computed(() => !!(ask.cat || ask.q || filters.value))

let seq = 0
async function load(reset = true) {
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const p = await jobs({
      lat: spot.value?.lat, lng: spot.value?.lng, cat: ask.cat, q: ask.q, sort: ask.sort, kind: ask.kind, perks: ask.perks, lang: ask.lang,
      min_pay: Number(ask.minPay) > 0 ? Math.round(Number(ask.minPay) * 100) : undefined, min_unit: Number(ask.minPay) > 0 ? ask.minUnit : undefined,
      km: spot.value ? ask.km : undefined, offset: reset ? 0 : list.value?.length ?? 0,
    })
    if (n !== seq) return
    list.value = reset ? p.jobs : [...(list.value ?? []), ...p.jobs]
    more.value = p.more; on.value = p.on; cats.value = p.cats
  } catch (e) { if (n === seq) error.value = jobError(e) }
  if (n === seq) busy.value = false
}
watch(() => [spot.value?.lat, spot.value?.lng, ask.cat, ask.q, ask.sort, ask.km].join('|'), () => void load())

function search() { ask.q = typed.value.trim() }
function toggle(list: string[], v: string) { const i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v) }
function resetFilter() { ask.kind = ''; ask.perks = []; ask.lang = ''; ask.minPay = '' }
function applyFilter() { showFilter.value = false; void load() }
const kmText = (k: number) => k ? `${k} km` : t('jb.city')

async function goCard() {
  if (!(await loadCustomer())) { void router.push(loginRoute('/me/jobs/card')); return }
  void router.push('/me/jobs/card')
}

onMounted(async () => {
  void load()
  void start()
  if (await loadCustomer()) {
    const [apps, card] = await Promise.all([myApplications().catch(() => null), mySeekerCard().catch(() => null)])
    applied.value = new Set((apps?.applications ?? []).filter(a => a.status !== 'withdrawn').map(a => a.job.id))
    noCard.value = !!card && !card.card
  } else noCard.value = true
})
</script>

<template>
  <MePage :title="t('jb.title')" open back="/plaza" active="plaza">
    <template #right><router-link :to="customer.verified ? '/me/jobs' : loginRoute('/me/jobs')" class="mine" :title="t('jb.mine')" :aria-label="t('jb.mine')" data-testid="jobs-mine">
      <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><rect x="3.5" y="7.5" width="17" height="12" rx="2" /><path d="M9 7.5V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v1.5M3.5 12.5h17" /></svg><span class="lbl">{{ t('jb.mine') }}</span></router-link></template>
    <div class="jhead">
      <button type="button" class="where" data-testid="jobs-loc" @click="showLoc = true">
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
        <span>{{ t('jb.near') }} · {{ place }}</span><span class="chev">▾</span>
      </button>
      <span v-if="spot" class="muted small">{{ ask.km ? t('jb.range', { km: ask.km }) : t('jb.city') }}</span>
    </div>
    <form class="jsearch" role="search" @submit.prevent="search">
      <input v-model="typed" type="search" enterkeyhint="search" :placeholder="t('jb.search_ph')" data-testid="jobs-search" />
      <button v-if="ask.q" type="button" class="btn link small" @click="typed = ''; ask.q = ''">✕</button>
    </form>
    <div class="jcats" data-testid="jobs-cats">
      <button type="button" :class="{ on: !ask.cat }" @click="ask.cat = ''">{{ t('jb.all') }}</button>
      <button v-for="c in cats" :key="c" type="button" :class="{ on: ask.cat === c }" :data-cat="c" @click="ask.cat = c">{{ catName(c) }}</button>
    </div>
    <div class="jsorts">
      <button v-for="s in ['near', 'new', 'pay']" :key="s" type="button" :class="{ on: ask.sort === s }" :data-sort="s" @click="ask.sort = s">{{ t('jb.sort.' + s) }}</button>
      <button type="button" class="filt" :class="{ on: filters }" data-testid="jobs-filter" @click="showFilter = true">{{ t('jb.filter') }}<template v-if="filters"> {{ filters }}</template> ▿</button>
    </div>

    <div v-if="noCard" class="cardtip" data-testid="jobs-card-tip">
      <span class="ic">🪪</span>
      <span class="grow"><b>{{ t('jb.card_prompt') }}</b><small>{{ t('jb.card_prompt_sub') }}</small></span>
      <button type="button" class="btn primary small" data-testid="jobs-card-go" @click="goCard">{{ t('jb.card_go') }}</button>
    </div>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!on" class="card empty">{{ t('jb.off') }}</div>
    <div v-else-if="!list" class="muted">{{ t('loading') }}</div>
    <template v-else>
      <div class="jlist" :class="{ dim: busy }" data-testid="jobs-list">
        <JobItem v-for="j in list" :key="j.id" :job="j" :applied="applied.has(j.id)" />
      </div>
      <div v-if="!list.length" class="card empty" data-testid="jobs-none">{{ narrowed ? t('jb.none_filtered') : t('jb.none') }}</div>
      <button v-if="more" type="button" class="btn block" :disabled="busy" data-testid="jobs-more" @click="load(false)">{{ t('jb.more') }}</button>
      <p v-else-if="spot && ask.km" class="end">{{ t('jb.end_near', { km: ask.km }) }} · <button type="button" class="linkish" data-testid="jobs-city" @click="ask.km = 0">{{ t('jb.see_city') }} ›</button></p>
    </template>

    <div v-if="showFilter" class="sheet-mask jfilt" @click.self="showFilter = false">
      <form class="sheet" data-testid="jobs-filter-sheet" @submit.prevent="applyFilter">
        <div class="sheet-head"><b>{{ t('jb.filter') }}</b></div>
        <div class="sheet-body">
          <h4>{{ t('jb.f.kind') }}</h4>
          <div class="chips"><button v-for="k in ['full', 'part']" :key="k" type="button" :class="{ on: ask.kind === k }" :data-fkind="k" @click="ask.kind = ask.kind === k ? '' : k">{{ t('jb.kind.' + k) }}</button></div>
          <h4>{{ t('jb.f.min_pay') }}</h4>
          <div class="pay"><input v-model="ask.minPay" type="number" min="0" inputmode="decimal" data-testid="jobs-min-pay" />
            <div class="seg"><button v-for="u in ['hour', 'day', 'month']" :key="u" type="button" :class="{ on: ask.minUnit === u }" @click="ask.minUnit = u">{{ t('jb.unit.' + u) }}</button></div></div>
          <small class="muted">{{ t('jb.f.pay_hint') }}</small>
          <h4>{{ t('jb.f.perks') }}</h4>
          <div class="chips"><button v-for="p in FILTER_PERKS" :key="p" type="button" :class="{ on: ask.perks.includes(p) }" :data-fperk="p" @click="toggle(ask.perks, p)">{{ perkName(p) }}</button></div>
          <h4>{{ t('jb.f.lang') }}</h4>
          <div class="chips"><button v-for="l in FILTER_LANGS" :key="l" type="button" :class="{ on: ask.lang === l }" @click="ask.lang = ask.lang === l ? '' : l">{{ langName(l) }}</button></div>
          <template v-if="spot"><h4>{{ t('jb.f.km') }}</h4>
            <div class="chips"><button v-for="k in KMS" :key="k" type="button" :class="{ on: ask.km === k }" @click="ask.km = k">{{ kmText(k) }}</button></div></template>
        </div>
        <div class="sheet-foot two">
          <button type="button" class="btn" @click="resetFilter">{{ t('jb.f.reset') }}</button>
          <button class="btn primary" data-testid="jobs-filter-go">{{ t('jb.f.show') }}</button>
        </div>
      </form>
    </div>
    <CityLinks kind="jobs" />
    <MallLocation v-if="showLoc" @close="showLoc = false" />
  </MePage>
</template>

<style scoped>
.jhead { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.where { display: flex; align-items: center; gap: 4px; border: 0; background: none; padding: 0; color: var(--ink); cursor: pointer; font-size: 14px; min-width: 0; }
.where span:first-of-type { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chev { color: var(--muted); }
/* the bar is 48px wide on a phone: the icon there, the words beside it from 768px */
.mine { display: flex; align-items: center; justify-content: center; gap: 4px; min-width: 40px; height: 40px; color: #fff; text-decoration: none; }
.mine .lbl { display: none; }
@media (min-width: 768px) { .mine { color: var(--red); } .mine .lbl { display: inline; font-size: 14px; } }
.jsearch { display: flex; align-items: center; gap: 6px; background: var(--paper); border: 1px solid #e8dcc8; border-radius: 12px; padding: 0 6px 0 12px; }
.jsearch input { flex: 1; min-width: 0; border: 0; background: none; height: 40px; font-size: 15px; outline: none; }
.jsearch input::-webkit-search-cancel-button { -webkit-appearance: none; appearance: none; }
.jcats { display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; padding-bottom: 2px; }
.jcats::-webkit-scrollbar { display: none; }
.jcats button { flex: none; border: 1px solid #e3d5c0; background: var(--paper); color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.jcats button.on { background: #3b2416; border-color: #3b2416; color: #fff; }
.jsorts { display: flex; align-items: center; gap: 18px; font-size: 15px; }
.jsorts button { border: 0; background: none; padding: 4px 0; color: var(--muted); cursor: pointer; font: inherit; }
.jsorts button.on { color: var(--ink); font-weight: 700; box-shadow: inset 0 -3px 0 var(--red, #9b1c1c); }
.jsorts .filt { margin-inline-start: auto; box-shadow: none !important; }
.jsorts .filt.on { color: var(--red, #9b1c1c); }
.cardtip { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border: 1px dashed #e5b98c; border-radius: 12px; background: #fff8ee; }
.cardtip .ic { font-size: 22px; }
.cardtip b { display: block; font-size: 14px; }
.cardtip small { display: block; color: var(--muted); font-size: 12px; }
.grow { flex: 1; min-width: 0; }
.jlist { display: grid; gap: 10px; }
.jlist.dim { opacity: .6; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.end { text-align: center; color: var(--muted); font-size: 13px; margin: 6px 0; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; font: inherit; padding: 0; }
.jfilt { z-index: 80; }
.jfilt h4 { margin: 12px 0 6px; font-size: 14px; }
.jfilt h4:first-child { margin-top: 0; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 14px; font-size: 14px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.pay { display: flex; gap: 8px; }
.pay input { flex: 1; min-width: 0; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.seg { display: flex; background: #f2ebe0; border-radius: 10px; padding: 3px; }
.seg button { border: 0; background: none; border-radius: 8px; padding: 4px 10px; cursor: pointer; font-size: 13px; color: #6b5a48; }
.seg button.on { background: #fff; color: var(--red, #9b1c1c); }
.sheet-foot.two { display: grid; grid-template-columns: 1fr 2fr; gap: 10px; }
</style>
