<script setup lang="ts">
// "二手和招聘设置" (docs/SECONDHAND_JOBS_DESIGN.md §11, §12, mockup 13): the
// switches by country, the job numbers, the local minimum wages (a hint on
// the form, a block where the country says so) and the industries and kinds
// of job (docs/OPEN_HIRING_DESIGN.md §5.1) with who may post each and what a
// hire of each is offered on the staff page, and the second-hand market's
// numbers and kinds.
import { computed, onMounted, reactive, ref } from 'vue'
import { has, money, t } from '../../../i18n'
import { countryName } from '../../../coupons'
import { hireError, type HireCategory, type MinWage } from '../../../hiring'
import { perkName, PAY_UNITS, treeName, type HireIndustry } from '../../../jobs'
import { catName as listingCat } from '../../../market'
import { deleteMinWage, channelSettings, saveChannelCountry, saveChannelRules, saveHireTree, saveMinWage, type ChannelCountry, type ChannelSettings } from './channels'

const s = ref<ChannelSettings | null>(null), error = ref(''), busy = ref(false), saved = ref('')
async function load() {
  try {
    s.value = await channelSettings()
    if (!s.value.industries.some(i => i.code === ind.value)) ind.value = s.value.industries[0]?.code ?? ''
  } catch (e) { error.value = hireError(e) }
}
onMounted(load)
async function run(what: string, f: () => Promise<unknown>) {
  busy.value = true; error.value = ''; saved.value = ''
  try { await f(); saved.value = what } catch (e) { error.value = hireError(e) } finally { busy.value = false }
}

// countries
const newCode = ref('')
function addCountry() {
  const code = newCode.value.trim().toUpperCase()
  if (!s.value || !/^[A-Z]{2}$/.test(code) || s.value.countries.some(c => c.code === code)) return
  s.value.countries.push({ code, jobs_on: true, news_on: true, market: 'view', local_phone: false, market_age: 16, apply_age: 18, perks: [], saved: false, stores: 0,
    min_wage_block: code === 'AU', hire_only_signup: true, hire_person: true, hire_foreign_phone_hold: true })
  newCode.value = ''
}
function togglePerk(c: ChannelCountry, p: string) {
  c.perks = c.perks.includes(p) ? c.perks.filter(x => x !== p) : [...c.perks, p]
}
const saveCountry = (c: ChannelCountry) => run('country:' + c.code, async () => {
  const out = (await saveChannelCountry(c)).country
  Object.assign(c, out, { stores: c.stores })
})

// numbers
const saveRules = () => run('rules', async () => { if (s.value) s.value.rules = (await saveChannelRules(s.value.rules)).rules })
const saveMarket = () => run('market', async () => { if (s.value) s.value.rules = (await saveChannelRules(s.value.rules)).rules })
// the kinds of listing: those on, in their order, then those off
const MARKET_CATS = ['furniture', 'appliances', 'phones', 'computers', 'baby', 'clothes', 'books', 'kitchen', 'sports', 'home'] as const
const marketCats = computed(() => {
  const on = s.value?.rules.market_categories ?? []
  return [...on, ...MARKET_CATS.filter(c => !on.includes(c))]
})
function toggleMarketCat(c: string) {
  const r = s.value?.rules
  if (!r) return
  r.market_categories = r.market_categories.includes(c) ? r.market_categories.filter(x => x !== c) : [...r.market_categories, c]
}
function moveMarketCat(c: string, by: number) {
  const list = s.value?.rules.market_categories
  if (!list) return
  const i = list.indexOf(c)
  if (i < 0 || i + by < 0 || i + by >= list.length) return
  list.splice(i, 1)
  list.splice(i + by, 0, c)
}

// minimum wages: the amount is typed in the money's whole units
const w = reactive({ id: 0, country: 'PH', region: '', category: '', amount: '', unit: 'day', currency: '', since: '', source: '', note: '', open: false })
function editWage(m?: MinWage) {
  Object.assign(w, m
    ? { id: m.id, country: m.country, region: m.region, category: m.category ?? '', amount: String(m.amount / 100), unit: m.unit, currency: m.currency, since: m.since, source: m.source, note: m.note }
    : { id: 0, country: s.value?.countries[0]?.code ?? 'PH', region: '', category: '', amount: '', unit: 'day', currency: '', since: '', source: '', note: '' })
  w.open = true
}
const wageOk = computed(() => /^[A-Za-z]{2}$/.test(w.country.trim()) && Number(w.amount) > 0)
const saveWage = () => run('wage', async () => {
  await saveMinWage({
    id: w.id, country: w.country.trim().toUpperCase(), region: w.region.trim(), category: w.category, amount: Math.round(Number(w.amount) * 100), unit: w.unit,
    currency: w.currency.trim().toUpperCase(), since: w.since, source: w.source.trim(), note: w.note.trim(),
  })
  w.open = false
  await reload('wages')
})
const dropWage = (m: MinWage) => {
  if (!confirm(t('ad.ch.w.delete') + '？')) return
  void run('wage', async () => { await deleteMinWage(m.id); await reload('wages') })
}
// after a wage or the tree is saved, only that part is read again: countries
// added or changed, numbers and the other part written and not saved stay
// (review 5b80f72 F07b-7)
async function reload(part: 'wages' | 'tree') {
  const x = await channelSettings()
  if (!s.value) { s.value = x; return }
  if (part === 'wages') s.value.min_wages = x.min_wages
  else { s.value.industries = x.industries; s.value.hire_categories = x.hire_categories }
}

// industries and kinds of job (docs/OPEN_HIRING_DESIGN.md §5.1): the
// usual name is the pages' text; the platform may call one otherwise
const usual = (key: string) => has(key) ? t(key) : ''
// the name the platform gave first, as the pages show it (review 5b80f72 F07b-15)
const nameOf = (kind: 'ind' | 'cat', code: string, names: Record<string, string>) => treeName(`jb.${kind}.${code}`, names, code)
const ind = ref('food')
const indCats = computed(() => s.value?.hire_categories.filter(c => c.industry === ind.value) ?? [])
const indCount = (code: string) => s.value?.hire_categories.filter(c => c.industry === code).length ?? 0
function moveIn<T>(list: T[], x: T, by: number) {
  const i = list.indexOf(x)
  if (i < 0 || i + by < 0 || i + by >= list.length) return
  list.splice(i, 1)
  list.splice(i + by, 0, x)
}
const moveInd = (x: HireIndustry, by: number) => { if (s.value) moveIn(s.value.industries, x, by) }
// a kind of job moves among those of its industry
function moveCat(c: HireCategory, by: number) {
  const all = s.value?.hire_categories
  if (!all) return
  const mine = all.filter(x => x.industry === c.industry), i = mine.indexOf(c), other = mine[i + by]
  if (!other) return
  const a = all.indexOf(c), b = all.indexOf(other)
  all[a] = other; all[b] = c
}
// the last one ticked cannot go: its box ticks again (review 5b80f72 F07b-14)
function toggleWho(c: HireCategory, who: string, e?: Event) {
  const next = c.who.includes(who) ? c.who.filter(x => x !== who) : [...c.who, who]
  if (next.length) c.who = next
  else if (e) (e.target as HTMLInputElement).checked = true
}
// as the server takes it: a small letter first (review 5b80f72 F07b-16)
const CODE = /^[a-z][a-z_]{1,19}$/
const addInd = reactive({ code: '', zh: '', en: '' }), addCat = reactive({ code: '', zh: '', en: '' })
const indOk = computed(() => CODE.test(addInd.code) && !s.value?.industries.some(i => i.code === addInd.code) && !!(addInd.zh.trim() || addInd.en.trim()))
const catOk = computed(() => CODE.test(addCat.code) && !s.value?.hire_categories.some(c => c.code === addCat.code) && !!(addCat.zh.trim() || addCat.en.trim()))
const named = (x: { zh: string; en: string }) => Object.fromEntries(Object.entries({ zh: x.zh.trim(), en: x.en.trim() }).filter(([, v]) => v))
function newInd() {
  if (!s.value || !indOk.value) return
  s.value.industries.push({ code: addInd.code, sort: 0, active: true, icon: '', names: named(addInd) })
  ind.value = addInd.code
  Object.assign(addInd, { code: '', zh: '', en: '' })
}
function newCat() {
  if (!s.value || !catOk.value) return
  // after the last of its industry, so that the order by industry holds
  const all = s.value.hire_categories, last = all.map(c => c.industry).lastIndexOf(ind.value)
  all.splice(last + 1, 0, { code: addCat.code, sort: 0, active: true, role: 'staff', post_kind: '', industry: ind.value, who: ['merchant'], prereview: false, names: named(addCat) })
  Object.assign(addCat, { code: '', zh: '', en: '' })
}
const saveTree = () => run('tree', async () => {
  if (!s.value) return
  // the kinds of job in the industries' order, each industry's in its own
  const cats = s.value.industries.flatMap(i => s.value!.hire_categories.filter(c => c.industry === i.code))
  await saveHireTree({ industries: s.value.industries, cats })
  await reload('tree')
  if (!s.value.industries.some(i => i.code === ind.value)) ind.value = s.value.industries[0]?.code ?? ''
})
const wageCat = (code: string) => { const c = s.value?.hire_categories.find(x => x.code === code); return c ? nameOf('cat', c.code, c.names) : code }
const ROLES = ['staff', 'cashier', 'manager'] as const
const POSTS = ['', 'station', 'packing', 'rider'] as const
</script>

<template>
  <div class="page chs" data-testid="channel-settings">
    <h2>{{ t('ad.ch.nav') }}</h2>
    <p class="muted small">{{ t('ad.ch.intro') }}</p>
    <div v-if="error" class="banner bad" data-testid="chs-error">{{ error }}</div>
    <template v-if="s">
      <section class="card">
        <h3>{{ t('ad.ch.countries') }}</h3>
        <div class="tbl-wrap">
          <table class="tbl">
            <thead><tr>
              <th>{{ t('ad.ch.code') }}</th><th>{{ t('ad.ch.stores') }}</th><th>{{ t('ad.ch.jobs_on') }}</th><th>{{ t('ad.ch.apply_age') }}</th>
              <th>{{ t('ad.ch.perks') }}</th><th>{{ t('ad.ch.market') }}</th><th>{{ t('ad.ch.market_age') }}</th><th>{{ t('ad.ch.local_phone') }}</th><th>{{ t('ad.ch.news_on') }}</th>
              <th>{{ t('ad.ch.wage_block') }}</th><th>{{ t('ad.ch.hire_only') }}</th><th>{{ t('ad.ch.hire_person') }}</th><th>{{ t('ad.ch.foreign_hold') }}</th><th></th>
            </tr></thead>
            <tbody>
              <tr v-for="c in s.countries" :key="c.code" :data-testid="'chs-country-' + c.code">
                <td><b>{{ countryName(c.code) }}</b> <span class="muted small">{{ c.code }}</span>
                  <div v-if="!c.saved" class="muted small">{{ t('ad.ch.default') }}</div></td>
                <td>{{ c.stores ?? 0 }}</td>
                <td><input v-model="c.jobs_on" type="checkbox" :data-testid="'chs-jobs-' + c.code" /></td>
                <td><input v-model.number="c.apply_age" class="num" type="number" min="16" max="21" /></td>
                <td><label v-for="p in s.country_perks" :key="p" class="perk"><input type="checkbox" :checked="c.perks.includes(p)" @change="togglePerk(c, p)" /> {{ perkName(p) }}</label></td>
                <td><select v-model="c.market" :data-testid="'chs-market-' + c.code">
                  <option value="open">{{ t('ad.ch.m.open') }}</option><option value="view">{{ t('ad.ch.m.view') }}</option><option value="off">{{ t('ad.ch.m.off') }}</option>
                </select></td>
                <td><input v-model.number="c.market_age" class="num" type="number" min="13" max="21" /></td>
                <td><input v-model="c.local_phone" type="checkbox" /></td>
                <td><input v-model="c.news_on" type="checkbox" :data-testid="'chs-news-' + c.code" /></td>
                <td><input v-model="c.min_wage_block" type="checkbox" :data-testid="'chs-wage-block-' + c.code" /></td>
                <td><input v-model="c.hire_only_signup" type="checkbox" :data-testid="'chs-hire-only-' + c.code" /></td>
                <td><input v-model="c.hire_person" type="checkbox" :data-testid="'chs-hire-person-' + c.code" /></td>
                <td><input v-model="c.hire_foreign_phone_hold" type="checkbox" :data-testid="'chs-foreign-hold-' + c.code" /></td>
                <td><button class="btn sm" :disabled="busy" :data-testid="'chs-save-' + c.code" @click="saveCountry(c)">{{ t('ad.ch.save') }}</button>
                  <span v-if="saved === 'country:' + c.code" class="ok small">✓</span></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="row add"><input v-model="newCode" maxlength="2" placeholder="SG" class="code" @keyup.enter="addCountry" />
          <button class="btn sm" @click="addCountry">＋ {{ t('ad.ch.code') }}</button></div>
        <p class="muted small">{{ t('ad.ch.perks') }}: {{ s.perks.map(perkName).join(' · ') }}</p>
      </section>

      <form class="card grid" @submit.prevent="saveRules">
        <h3>{{ t('ad.ch.rules') }}</h3>
        <label class="fld"><span>{{ t('ad.ch.r.jobs_live') }}</span><input v-model.number="s.rules.jobs_live" type="number" min="1" max="100" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.jobs_day') }}</span><input v-model.number="s.rules.jobs_day" type="number" min="1" max="100" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_days') }}</span><input v-model.number="s.rules.job_days" type="number" min="1" max="90" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_fold_score') }}</span><input v-model.number="s.rules.job_fold_score" type="number" min="0.5" max="100" step="0.5" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_high_pay_x') }}</span><input v-model.number="s.rules.job_high_pay_x" type="number" min="1.1" max="20" step="0.1" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_new_days') }}</span><input v-model.number="s.rules.job_new_days" type="number" min="0" max="365" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_new_orders') }}</span><input v-model.number="s.rules.job_new_orders" type="number" min="0" max="10000" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_new_posts') }}</span><input v-model.number="s.rules.job_new_posts" type="number" min="0" max="50" data-testid="chs-job-new-posts" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.job_sample_pct') }}</span><input v-model.number="s.rules.job_sample_pct" type="number" min="0" max="100" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.person_jobs_live') }}</span><input v-model.number="s.rules.person_jobs_live" type="number" min="1" max="20" data-testid="chs-person-live" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.person_jobs_day') }}</span><input v-model.number="s.rules.person_jobs_day" type="number" min="1" max="20" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.person_jobs_held') }}</span><input v-model.number="s.rules.person_jobs_held" type="number" min="0" max="50" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.person_sample_pct') }}</span><input v-model.number="s.rules.person_sample_pct" type="number" min="0" max="100" /></label>
        <div class="fld trio"><span>{{ t('ad.ch.r.applies') }}</span>
          <input v-model.number="s.rules.applies_new" type="number" min="0" max="500" /><input v-model.number="s.rules.applies_normal" type="number" min="0" max="500" /><input v-model.number="s.rules.applies_limited" type="number" min="0" max="500" /></div>
        <div class="fld duo"><span>{{ t('ad.ch.r.msgs') }}</span>
          <input v-model.number="s.rules.msgs_minute" type="number" min="1" max="200" /><input v-model.number="s.rules.msgs_minute_limited" type="number" min="1" max="200" /></div>
        <label class="fld"><span>{{ t('ad.ch.r.deal_close_days') }}</span><input v-model.number="s.rules.deal_close_days" type="number" min="1" max="365" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.deal_keep_days') }}</span><input v-model.number="s.rules.deal_keep_days" type="number" min="30" max="3650" /></label>
        <div class="row"><button class="btn primary" :disabled="busy" data-testid="chs-rules-save">{{ t('ad.ch.save') }}</button>
          <span v-if="saved === 'rules'" class="ok small" data-testid="chs-rules-saved">✓ {{ t('ad.ch.saved') }}</span></div>
      </form>

      <form class="card grid" data-testid="chs-market" @submit.prevent="saveMarket">
        <h3>{{ t('ad.ch.mrules') }}</h3>
        <div class="fld trio"><span>{{ t('ad.ch.r.listings_live') }}</span>
          <input v-model.number="s.rules.listings_live.new" type="number" min="0" max="1000" /><input v-model.number="s.rules.listings_live.normal" type="number" min="0" max="1000" /><input v-model.number="s.rules.listings_live.limited" type="number" min="0" max="1000" /></div>
        <div class="fld trio"><span>{{ t('ad.ch.r.listings_day') }}</span>
          <input v-model.number="s.rules.listings_day.new" type="number" min="0" max="500" /><input v-model.number="s.rules.listings_day.normal" type="number" min="0" max="500" /><input v-model.number="s.rules.listings_day.limited" type="number" min="0" max="500" /></div>
        <div class="fld trio"><span>{{ t('ad.ch.r.deals_day') }}</span>
          <input v-model.number="s.rules.deals_day.new" type="number" min="0" max="1000" /><input v-model.number="s.rules.deals_day.normal" type="number" min="0" max="1000" /><input v-model.number="s.rules.deals_day.limited" type="number" min="0" max="1000" /></div>
        <label class="fld"><span>{{ t('ad.ch.r.deals_day_no_order') }}</span><input v-model.number="s.rules.deals_day_no_order" type="number" min="0" max="1000" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.listing_days') }}</span><input v-model.number="s.rules.listing_days" type="number" min="1" max="365" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.market_new_held') }}</span><input v-model.number="s.rules.market_new_held" type="number" min="0" max="50" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.market_high_usd') }}</span><input v-model.number="s.rules.market_high_usd" type="number" min="10" max="1000000" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.market_low_pct') }}</span><input v-model.number="s.rules.market_low_pct" type="number" min="0" max="100" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.market_fold_score') }}</span><input v-model.number="s.rules.market_fold_score" type="number" min="0.5" max="100" step="0.5" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.market_sample_pct') }}</span><input v-model.number="s.rules.market_sample_pct" type="number" min="0" max="100" /></label>
        <label class="fld"><span>{{ t('ad.ch.r.market_fill_day') }}</span><input v-model.number="s.rules.market_fill_day" type="number" min="0" max="100" data-testid="ch-market-fill" /></label>
        <div class="mcats"><span class="small">{{ t('ad.ch.r.market_cats') }}</span>
          <div v-for="c in marketCats" :key="c" class="mcat" :data-testid="'chs-mcat-' + c">
            <label><input type="checkbox" :checked="s.rules.market_categories.includes(c)" @change="toggleMarketCat(c)" /> {{ listingCat(c) }}</label>
            <template v-if="s.rules.market_categories.includes(c)"><button type="button" class="btn sm" @click="moveMarketCat(c, -1)">↑</button><button type="button" class="btn sm" @click="moveMarketCat(c, 1)">↓</button></template>
          </div></div>
        <div class="row"><button class="btn primary" :disabled="busy" data-testid="chs-market-save">{{ t('ad.ch.save') }}</button>
          <span v-if="saved === 'market'" class="ok small" data-testid="chs-market-saved">✓ {{ t('ad.ch.saved') }}</span></div>
      </form>

      <section class="card">
        <h3>{{ t('ad.ch.wages') }}</h3>
        <div class="tbl-wrap">
          <table class="tbl">
            <thead><tr><th>{{ t('ad.ch.code') }}</th><th>{{ t('ad.ch.w.region') }}</th><th>{{ t('ad.ch.w.cat') }}</th><th>{{ t('ad.ch.w.amount') }}</th><th>{{ t('ad.ch.w.since') }}</th><th>{{ t('ad.ch.w.source') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="m in s.min_wages" :key="m.id">
                <td>{{ countryName(m.country) }}</td><td>{{ m.region || '—' }}</td><td>{{ m.category ? wageCat(m.category) : t('ad.ch.w.all_cats') }}</td>
                <td>{{ money(m.amount, m.currency) }}{{ t('jb.per.' + m.unit) }}</td><td>{{ m.since || '—' }}</td>
                <td class="src"><a v-if="/^https?:\/\//.test(m.source)" :href="m.source" target="_blank" rel="noopener noreferrer">{{ m.source }}</a><template v-else>{{ m.source }}</template>
                  <div v-if="m.note" class="muted small">{{ m.note }}</div></td>
                <td class="ops"><button class="btn sm" @click="editWage(m)">{{ t('ad.ch.w.edit') }}</button><button class="btn sm" @click="dropWage(m)">{{ t('ad.ch.w.delete') }}</button></td>
              </tr>
              <tr v-if="!s.min_wages.length"><td colspan="7" class="muted">{{ t('ad.ch.w.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <form v-if="w.open" class="wage" data-testid="chs-wage-form" @submit.prevent="saveWage">
          <label><span>{{ t('ad.ch.code') }}</span><input v-model="w.country" maxlength="2" class="code" data-testid="chs-wage-country" /></label>
          <label><span>{{ t('ad.ch.w.region') }}</span><input v-model="w.region" maxlength="60" /></label>
          <label><span>{{ t('ad.ch.w.cat') }}</span><select v-model="w.category" data-testid="chs-wage-cat"><option value="">{{ t('ad.ch.w.all_cats') }}</option>
            <optgroup v-for="i in s.industries" :key="i.code" :label="nameOf('ind', i.code, i.names)">
              <option v-for="c in s.hire_categories.filter(x => x.industry === i.code)" :key="c.code" :value="c.code">{{ nameOf('cat', c.code, c.names) }}</option></optgroup></select></label>
          <label><span>{{ t('ad.ch.w.amount') }}</span><input v-model="w.amount" inputmode="decimal" data-testid="chs-wage-amount" /></label>
          <label><span>{{ t('ad.ch.w.unit') }}</span><select v-model="w.unit"><option v-for="u in PAY_UNITS" :key="u" :value="u">{{ t('jb.unit.' + u) }}</option></select></label>
          <label><span>{{ t('ad.ch.w.currency') }}</span><input v-model="w.currency" maxlength="3" class="code" placeholder="PHP" /></label>
          <label><span>{{ t('ad.ch.w.since') }}</span><input v-model="w.since" type="date" /></label>
          <label class="wide"><span>{{ t('ad.ch.w.source') }}</span><input v-model="w.source" maxlength="500" /></label>
          <label class="wide"><span>{{ t('ad.ch.w.note') }}</span><input v-model="w.note" maxlength="200" /></label>
          <div class="row wide"><button class="btn primary" :disabled="busy || !wageOk" data-testid="chs-wage-save">{{ t('ad.ch.save') }}</button>
            <button type="button" class="btn" @click="w.open = false">{{ t('ad.ch.cancel') }}</button></div>
        </form>
        <button v-else class="btn sm" data-testid="chs-wage-add" @click="editWage()">＋ {{ t('ad.ch.w.add') }}</button>
      </section>

      <section class="card" data-testid="chs-tree">
        <h3>{{ t('ad.ch.tree') }}</h3>
        <p class="muted small">{{ t('ad.ch.tree_hint') }}</p>
        <div class="tbl-wrap">
          <table class="tbl">
            <thead><tr><th>{{ t('ad.ch.t.ind') }}</th><th>{{ t('ad.ch.c.active') }}</th><th>{{ t('ad.ch.t.name_zh') }}</th><th>{{ t('ad.ch.t.name_en') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="(i, n) in s.industries" :key="i.code" :class="{ picked: ind === i.code }" :data-testid="'chs-ind-' + i.code">
                <td><button type="button" class="btn link" :data-testid="'chs-ind-pick-' + i.code" @click="ind = i.code">{{ nameOf('ind', i.code, i.names) }}</button>
                  <span class="muted small">{{ t('ad.ch.t.n', { n: indCount(i.code) }) }}</span></td>
                <td><input v-model="i.active" type="checkbox" :data-testid="'chs-ind-on-' + i.code" /></td>
                <td><input v-model="i.names.zh" maxlength="20" class="nm" :placeholder="usual('jb.ind.' + i.code)" /></td>
                <td><input v-model="i.names.en" maxlength="20" class="nm" /></td>
                <td class="ops"><button class="btn sm" :disabled="n === 0" :title="t('ad.ch.up')" @click="moveInd(i, -1)">↑</button>
                  <button class="btn sm" :disabled="n === s.industries.length - 1" :title="t('ad.ch.down')" @click="moveInd(i, 1)">↓</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="row add wrap"><input v-model.trim="addInd.code" maxlength="20" class="code2" :placeholder="t('ad.ch.t.code')" data-testid="chs-ind-code" />
          <input v-model="addInd.zh" maxlength="20" :placeholder="t('ad.ch.t.name_zh')" data-testid="chs-ind-zh" />
          <input v-model="addInd.en" maxlength="20" :placeholder="t('ad.ch.t.name_en')" />
          <button type="button" class="btn sm" :disabled="!indOk" data-testid="chs-ind-add" @click="newInd">＋ {{ t('ad.ch.t.add_ind') }}</button></div>

        <template v-if="ind">
          <h4>{{ t('ad.ch.t.cats_of', { ind: nameOf('ind', ind, s.industries.find(i => i.code === ind)?.names ?? {}) }) }}</h4>
          <div class="tbl-wrap">
            <table class="tbl">
              <thead><tr><th></th><th>{{ t('ad.ch.c.active') }}</th><th>{{ t('ad.ch.t.name_zh') }}</th><th>{{ t('ad.ch.t.name_en') }}</th>
                <th>{{ t('ad.ch.t.who_m') }}</th><th>{{ t('ad.ch.t.who_p') }}</th><th>{{ t('ad.ch.t.prereview') }}</th>
                <th>{{ t('ad.ch.c.role') }}</th><th>{{ t('ad.ch.c.post') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="(c, n) in indCats" :key="c.code" :data-testid="'chs-cat-' + c.code">
                  <td><b>{{ nameOf('cat', c.code, c.names) }}</b><div class="muted small">{{ c.code }}</div></td>
                  <td><input v-model="c.active" type="checkbox" :data-testid="'chs-cat-on-' + c.code" /></td>
                  <td><input v-model="c.names.zh" maxlength="20" class="nm" :placeholder="usual('jb.cat.' + c.code)" /></td>
                  <td><input v-model="c.names.en" maxlength="20" class="nm" /></td>
                  <td><input type="checkbox" :checked="c.who.includes('merchant')" :data-testid="'chs-cat-merchant-' + c.code" @change="toggleWho(c, 'merchant', $event)" /></td>
                  <td><input type="checkbox" :checked="c.who.includes('person')" :data-testid="'chs-cat-person-' + c.code" @change="toggleWho(c, 'person', $event)" /></td>
                  <td><input v-model="c.prereview" type="checkbox" :data-testid="'chs-cat-pre-' + c.code" /></td>
                  <td><select v-model="c.role"><option v-for="r in ROLES" :key="r" :value="r">{{ t('role.' + r) }}</option></select></td>
                  <td><select v-model="c.post_kind"><option v-for="p in POSTS" :key="p" :value="p">{{ t('ad.ch.c.' + (p || 'none')) }}</option></select></td>
                  <td class="ops"><button class="btn sm" :disabled="n === 0" :title="t('ad.ch.up')" @click="moveCat(c, -1)">↑</button>
                    <button class="btn sm" :disabled="n === indCats.length - 1" :title="t('ad.ch.down')" @click="moveCat(c, 1)">↓</button></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="row add wrap"><input v-model.trim="addCat.code" maxlength="20" class="code2" :placeholder="t('ad.ch.t.code')" data-testid="chs-cat-code" />
            <input v-model="addCat.zh" maxlength="20" :placeholder="t('ad.ch.t.name_zh')" data-testid="chs-cat-zh" />
            <input v-model="addCat.en" maxlength="20" :placeholder="t('ad.ch.t.name_en')" />
            <button type="button" class="btn sm" :disabled="!catOk" data-testid="chs-cat-add" @click="newCat">＋ {{ t('ad.ch.t.add_cat') }}</button></div>
        </template>
        <div class="row"><button class="btn primary" :disabled="busy" data-testid="chs-tree-save" @click="saveTree">{{ t('ad.ch.save') }}</button>
          <span v-if="saved === 'tree'" class="ok small" data-testid="chs-tree-saved">✓ {{ t('ad.ch.saved') }}</span></div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.chs { display: grid; gap: 12px; max-width: 1100px; }
.chs h2 { margin: 0; }
.card { display: grid; gap: 10px; }
.grid { max-width: 760px; }
h3 { margin: 0; font-size: 15px; }
.tbl-wrap { overflow-x: auto; }
.mcats { display: grid; gap: 6px; }
.mcat { display: flex; align-items: center; gap: 6px; }
.mcat label { min-width: 140px; }
.tbl td, .tbl th { vertical-align: top; }
.num { width: 64px; }
.code { width: 60px; text-transform: uppercase; }
.perk { display: inline-flex; gap: 4px; align-items: center; margin-right: 10px; white-space: nowrap; }
.row { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.ops { white-space: nowrap; }
.ops .btn + .btn { margin-left: 6px; }
.ok { color: var(--ok); }
.src { max-width: 260px; overflow-wrap: anywhere; }
.fld { display: grid; grid-template-columns: minmax(0, 1fr) 120px; gap: 10px; align-items: center; }
.fld.trio { grid-template-columns: minmax(0, 1fr) repeat(3, 80px); }
.fld.duo { grid-template-columns: minmax(0, 1fr) repeat(2, 80px); }
input, select { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; box-sizing: border-box; }
.fld input { width: 100%; }
input[type=checkbox] { padding: 0; }
.wage { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; padding: 10px; border: 1px dashed var(--line); border-radius: 8px; }
.wage label { display: grid; gap: 4px; }
.wage label input, .wage label select { width: 100%; }
.wage .wide { grid-column: 1 / -1; }
.nm { width: 9em; }
.code2 { width: 11em; }
tr.picked td { background: var(--soft, #f6f1e7); }
h4 { margin: 6px 0 0; }
@media (max-width: 600px) { .fld, .fld.trio, .fld.duo, .wage { grid-template-columns: 1fr; } }
</style>
