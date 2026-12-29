<script setup lang="ts">
// The platform's 房屋 (docs/HOMES_DESIGN.md §15): the homes by state, each
// with who listed it, how many looked and reported, and the way to its case
// in the queue (or to send it there); the numbers and words of the rules; each
// country's switch, its caps on months ahead and of deposit, and its note on
// homes for sale; the buildings, renamed and merged (FY76, CommunityHomeBuildings.vue).
import { computed, defineAsyncComponent, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../../i18n'
import { money } from '../../../moneyFmt'
import { ApiError } from '../../../api'
import { latest } from '../../../retry'
import {
  ADMIN_HOUSE_PAGE, ADMIN_HOUSE_TABS, HOUSE_COUNTRY_MODES, HOUSE_RULE_KEYS, HOUSE_WORD_KEYS, adminHouses, houseChecks, houseCountries, houseRules, houseToQueue,
  houseOffStore, houseOnStore, saveHouseCountry, saveHouseRules, type AdminHouse, type HouseCountry, type HouseRules,
} from './homesAdmin'
import { MUTE_DAYS, RULES } from './community'
const CommunityHomeBuildings = defineAsyncComponent(() => import('./CommunityHomeBuildings.vue'))
const CommunityHomeChecks = defineAsyncComponent(() => import('./CommunityHomeChecks.vue'))

type Tab = typeof ADMIN_HOUSE_TABS[number] | 'checks' | 'licenses' | 'buildings' | 'rules' | 'countries'
const TABS: Tab[] = [...ADMIN_HOUSE_TABS, 'checks', 'licenses', 'buildings', 'rules', 'countries']
const router = useRouter(), route = useRoute()
// one store's homes (?store=): all of them, and stopping it listing them (FY68)
const store = reactive({ id: Number(route.query.store) || 0, name: '', days: 7, rule: 0, note: '' })
// ?tab=checks or licenses: from the community's overview
const asked = String(route.query.tab ?? '') as Tab
const tab = ref<Tab>(store.id ? '' : asked === 'checks' || asked === 'licenses' ? asked : 'pending')
// the papers waiting to be checked (FY59): the tab's red number
const waiting = ref(0)
void houseChecks('pending').then(r => { waiting.value = r.waiting }).catch(() => null)
const list = ref<AdminHouse[]>([]), more = ref(false), error = ref(''), note = ref(''), busy = ref(false)
const f = reactive({ q: '', country: '' })
const listTab = computed(() => tab.value !== 'rules' && tab.value !== 'countries' && tab.value !== 'buildings' && tab.value !== 'checks' && tab.value !== 'licenses')
const say = (s: string) => { note.value = s; error.value = '' }
const fail = (e: unknown) => { error.value = e instanceof ApiError ? e.message : String(e) }

const turn = latest()
async function load(next = false) {
  const mine = turn.next()
  if (!listTab.value) return
  try {
    const got = await adminHouses({ status: tab.value, q: f.q.trim(), country: f.country.trim().toUpperCase(), store: store.id || undefined, offset: next ? list.value.length : 0 })
    if (!mine()) return
    list.value = next ? [...list.value, ...got] : got
    more.value = got.length >= ADMIN_HOUSE_PAGE
    if (store.id && !store.name) store.name = got.find(h => h.branch_id === store.id)?.store ?? ''
  } catch (e) { if (mine()) fail(e) }
}
let tm = 0
function pickStore(h: AdminHouse) { Object.assign(store, { id: h.branch_id ?? 0, name: h.store ?? '', rule: 0, note: '' }); void router.replace({ query: { store: store.id } }); void load() }
function allStores() { store.id = 0; store.name = ''; void router.replace({ query: {} }); void load() }
async function storeOff() {
  if (!store.id || !store.rule || !confirm(t('ad.fy.store_off_q'))) return
  busy.value = true
  try { await houseOffStore(store.id, store.days, store.rule, store.note.trim()); say(t('ad.fy.store_done')); await load() } catch (e) { fail(e) }
  busy.value = false
}
async function storeOn() {
  busy.value = true
  try { await houseOnStore(store.id); say(t('ad.fy.store_back')) } catch (e) { fail(e) }
  busy.value = false
}
watch(() => [f.q, f.country], () => { window.clearTimeout(tm); tm = window.setTimeout(() => void load(), 300) })
watch(tab, v => { error.value = ''; if (v === 'rules') void loadRules(); else if (v === 'countries') void loadCountries(); else if (listTab.value) void load() })
onMounted(() => { if (listTab.value) void load() })
const fmt = (iso?: string) => iso ? new Date(iso).toLocaleDateString() : ''
// a shop is let or handed over by the month as well
const price = (h: AdminHouse) => money(h.price, h.currency) + (h.deal === 'rent' || h.deal === 'biz' && h.biz_deal !== 'sale' ? t('ad.fy.per_month') : '')
const dealText = (h: AdminHouse) => t('ad.fy.' + h.deal + (h.deal === 'biz' && h.biz_deal ? '.' + h.biz_deal : ''))
async function toQueue(h: AdminHouse) {
  busy.value = true
  try { const id = await houseToQueue(h.id); say(t('ad.fy.queued')); void router.push({ path: '/admin/community', query: { case: id } }) } catch (e) { fail(e) }
  busy.value = false
}

// ---- the numbers ----
const rules = ref<HouseRules | null>(null)
const words = reactive<Record<string, string>>({})
async function loadRules() {
  try {
    rules.value = await houseRules()
    for (const k of HOUSE_WORD_KEYS) words[k] = (rules.value[k] ?? []).join('\n')
  } catch (e) { fail(e) }
}
async function saveRules() {
  if (!rules.value) return
  const r = { ...rules.value }
  for (const k of HOUSE_WORD_KEYS) r[k] = words[k].split(/\n|,|，/).map(w => w.trim()).filter(Boolean)
  busy.value = true
  try { rules.value = await saveHouseRules(r); say(t('ad.fy.saved')) } catch (e) { fail(e) }
  busy.value = false
}

// ---- the countries ----
type CountryRow = HouseCountry & { line: string; zh: string; en: string }
const countries = ref<CountryRow[]>([]), adding = ref('')
const row = (c: HouseCountry): CountryRow => ({ ...c, line: c.rent_line ? String(c.rent_line / 100) : '', zh: c.sale_note?.zh ?? '', en: c.sale_note?.en ?? '' })
async function loadCountries() {
  try { countries.value = (await houseCountries()).map(row) } catch (e) { fail(e) }
}
function addCountry() {
  const cc = adding.value.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(cc) || countries.value.some(c => c.code === cc)) return
  countries.value.push(row({ code: cc, mode: 'open', advance_max: 3, deposit_max: 3, rent_line: 0, line_advance: 1, line_deposit: 2, sale_note: {}, area_unit: 'sqm' }))
  adding.value = ''
}
async function saveCountry(c: CountryRow) {
  busy.value = true
  try {
    const { line, zh, en, ...rest } = c
    const out = await saveHouseCountry({ ...rest, rent_line: Math.round(Number(line || 0) * 100), sale_note: { ...c.sale_note, zh: zh.trim(), en: en.trim() } })
    Object.assign(c, row({ ...c, ...out }))
    say(t('ad.fy.saved'))
  } catch (e) { fail(e) }
  busy.value = false
}
</script>

<template>
  <div class="page cyh" data-testid="community-homes">
    <p class="muted small" style="margin:0">{{ t('ad.fy.intro') }}</p>
    <div class="seg">
      <button v-for="k in TABS" :key="k" type="button" :class="{ on: tab === k }" :data-testid="'cyh-t-' + (k || 'all')" @click="tab = k">{{ t('ad.fy.t.' + k) }}<i
        v-if="k === 'checks' && waiting" class="red-n" data-testid="cyh-checks-n">{{ waiting }}</i></button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyh-note" @click="note = ''">{{ note }}</div>

    <template v-if="listTab">
      <div class="cyh-bar">
        <input v-model="f.q" type="search" maxlength="60" :placeholder="t('ad.fy.q')" data-testid="cyh-q" />
        <input v-model="f.country" class="cc" maxlength="2" :placeholder="t('ad.fy.country')" data-testid="cyh-country" />
      </div>
      <form v-if="store.id" class="card cyh-store" data-testid="cyh-store" @submit.prevent="storeOff">
        <b>{{ t('ad.fy.store', { name: store.name || '#' + store.id }) }}</b>
        <button type="button" class="btn link small" @click="allStores">{{ t('ad.fy.store_all') }}</button>
        <span class="grow" />
        <select v-model.number="store.days" data-testid="cyh-store-days"><option v-for="n in MUTE_DAYS.filter(x => x)" :key="n" :value="n">{{ t('cy.mute_' + n) }}</option></select>
        <select v-model.number="store.rule" required data-testid="cyh-store-rule"><option :value="0" disabled>{{ t('cy.rule') }}</option><option v-for="r in RULES" :key="r" :value="r">{{ t('cy.rule.' + r) }}</option></select>
        <input v-model="store.note" maxlength="500" :placeholder="t('cy.note')" />
        <button class="btn primary small" :disabled="busy || !store.rule" data-testid="cyh-store-off">{{ t('ad.fy.store_off') }}</button>
        <button type="button" class="btn small" :disabled="busy" data-testid="cyh-store-on" @click="storeOn">{{ t('ad.fy.store_on') }}</button>
        <small class="muted hint">{{ t('ad.fy.store_hint') }}</small>
      </form>
      <div class="card cyh-list">
        <div v-if="!list.length" class="muted small none">{{ t('ad.fy.none') }}</div>
        <table v-else class="cyh-table">
          <thead><tr><th>{{ t('ad.fy.c_home') }}</th><th>{{ t('ad.fy.c_who') }}</th><th>{{ t('ad.fy.c_nums') }}</th><th>{{ t('ad.fy.c_state') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="h in list" :key="h.id" data-testid="cyh-row" :data-id="h.id" :data-code="h.code" :data-status="h.status">
              <td class="home"><img v-if="h.cover" :src="h.cover.url" alt="" />
                <span><b>{{ h.title }}</b>
                  <small>{{ dealText(h) }} · {{ price(h) }} · {{ [h.building, h.area].filter(Boolean).join(' · ') }} · {{ h.country }} · {{ h.code }}</small>
                  <small>{{ h.photos }} 📷<template v-if="h.videos"> · {{ h.videos }} 🎬</template> · {{ fmt(h.created_at) }}</small>
                  <small v-if="h.flags.length" class="hot">{{ h.flags.map(x => t('ad.fy.flag.' + x)).join('、') }}</small></span></td>
              <td v-if="h.branch_id"><button type="button" class="btn link small" data-testid="cyh-store-pick" @click="pickStore(h)">{{ h.store || '#' + h.branch_id }}</button>
                <small v-if="h.agent" class="muted blk">{{ t('ad.fy.agent', { name: h.agent }) }}</small></td>
              <td v-else><router-link :to="{ path: '/admin/community/people', query: { id: h.customer_id } }">{{ h.nickname || '#' + h.customer_id }}</router-link></td>
              <td><small :class="{ hot: h.reports > 0 }">{{ h.views }} · {{ h.chats }} · {{ h.reveals }} · {{ h.reports }}</small></td>
              <td><span class="tag" :class="{ bad: h.status === 'removed' || h.status === 'folded', warn: h.status === 'pending' }">{{ t('ad.fy.st.' + h.status) }}</span>
                <small v-if="h.held" class="muted">{{ t('ad.fy.held') }}</small>
                <small class="muted">{{ t('ad.fy.ph.' + h.phase) }}</small>
                <small v-if="h.status === 'published'" class="muted">{{ t('ad.fy.expires', { d: fmt(h.expires_at) }) }}</small></td>
              <td class="acts">
                <a class="btn small" :href="`/homes/${h.code}`" target="_blank" rel="noopener">{{ t('ad.fy.open') }}</a>
                <router-link v-if="h.case_id" class="btn small primary" :to="{ path: '/admin/community', query: { case: h.case_id } }" data-testid="cyh-case">{{ t('ad.fy.to_case') }} ›</router-link>
                <button v-else-if="h.status !== 'deleted'" type="button" class="btn small" :disabled="busy" data-testid="cyh-queue" @click="toQueue(h)">{{ t('ad.fy.queue') }}</button>
              </td>
            </tr>
          </tbody>
        </table>
        <button v-if="more" type="button" class="btn link small more" @click="load(true)">{{ t('ad.fy.more') }}</button>
      </div>
    </template>

    <CommunityHomeBuildings v-else-if="tab === 'buildings'" />
    <CommunityHomeChecks v-else-if="tab === 'checks' || tab === 'licenses'" :key="tab" :what="tab" @waiting="n => waiting = n" />

    <form v-else-if="tab === 'rules' && rules" class="card cyh-rules" data-testid="cyh-rules" @submit.prevent="saveRules">
      <label v-for="k in HOUSE_RULE_KEYS" :key="k" class="num"><span>{{ t('ad.fy.r.' + k) }}</span><input v-model.number="rules[k]" type="number" min="0" :data-rule="k" /></label>
      <label v-for="k in HOUSE_WORD_KEYS" :key="k" class="words"><span>{{ t('ad.fy.w.' + k) }} <small class="muted">{{ t('ad.fy.w.hint') }}</small></span><textarea v-model="words[k]" rows="4" :data-words="k"></textarea></label>
      <div><button class="btn primary" :disabled="busy" data-testid="cyh-rules-save">{{ t('ad.fy.save') }}</button></div>
    </form>

    <template v-else-if="tab === 'countries'">
      <div v-for="c in countries" :key="c.code" class="card cyh-country" data-testid="cyh-country-row" :data-cc="c.code">
        <div class="head"><b>{{ c.code }}</b><small class="muted">{{ t('ad.fy.cn.homes') }} {{ c.homes ?? 0 }}<template v-if="c.currency"> · {{ c.currency }}</template></small>
          <select v-model="c.mode" data-testid="cyh-country-mode"><option v-for="m in HOUSE_COUNTRY_MODES" :key="m" :value="m">{{ t('ad.fy.mode.' + m) }}</option></select></div>
        <div class="grid">
          <label><span>{{ t('ad.fy.cn.caps') }}</span><span class="pair"><input v-model.number="c.advance_max" type="number" min="0" max="24" /> / <input v-model.number="c.deposit_max" type="number" min="0" max="24" /></span></label>
          <label><span>{{ t('ad.fy.cn.line', { c: c.currency || '' }) }}</span><input v-model="c.line" type="number" min="0" step="any" /></label>
          <label><span>{{ t('ad.fy.cn.line_caps') }}</span><span class="pair"><input v-model.number="c.line_advance" type="number" min="0" max="24" /> / <input v-model.number="c.line_deposit" type="number" min="0" max="24" /></span></label>
          <label><span>{{ t('ad.fy.cn.unit') }}</span><select v-model="c.area_unit"><option value="sqm">m²</option><option value="sqft">ft²</option></select></label>
        </div>
        <label class="words"><span>{{ t('ad.fy.cn.note') }}</span><textarea v-model="c.zh" rows="2" maxlength="300"></textarea><textarea v-model="c.en" rows="2" maxlength="300"></textarea></label>
        <div><button type="button" class="btn small primary" :disabled="busy" data-testid="cyh-country-save" @click="saveCountry(c)">{{ t('ad.fy.save') }}</button></div>
      </div>
      <div class="cyh-bar"><input v-model="adding" class="cc" maxlength="2" :placeholder="t('ad.fy.cn.new')" data-testid="cyh-country-new" />
        <button type="button" class="btn small" @click="addCountry">{{ t('ad.fy.cn.add') }}</button></div>
    </template>
  </div>
</template>

<style scoped>
.cyh { display: grid; gap: 12px; }
.seg { display: inline-flex; flex-wrap: wrap; justify-self: start; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; padding: 0; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); border-radius: 0; background: none; color: var(--ink); padding: 6px 14px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; }
.seg button.on { background: var(--brand); color: #fff; }
.cyh-bar { display: flex; flex-wrap: wrap; gap: 8px; }
.cyh-store { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.cyh-store .grow { flex: 1; }
.cyh-store .hint { flex-basis: 100%; }
.blk { display: block; }
.cyh-bar input { flex: 1 1 220px; max-width: 360px; padding: 6px 8px; }
.cyh-bar input.cc { flex: 0 0 180px; text-transform: uppercase; }
.cyh-list { padding: 0; overflow-x: auto; }
.none { padding: 24px; text-align: center; }
.more { margin: 8px 10px; }
.cyh-table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
.cyh-table th, .cyh-table td { padding: 8px 10px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: top; }
.cyh-table th { font-weight: 600; color: var(--muted); white-space: nowrap; }
.cyh-table td small { display: block; color: var(--muted); }
.cyh-table td small.hot { color: #b42318; font-weight: 600; }
.home { display: flex; gap: 10px; min-width: 280px; }
.home img { width: 72px; height: 54px; object-fit: cover; border-radius: 6px; flex: none; }
.acts { display: flex; flex-wrap: wrap; gap: 6px; }
.cyh-rules { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 10px 16px; }
.num { display: grid; gap: 4px; font-size: 13px; }
.num input { width: 120px; padding: 5px 8px; }
.words { display: grid; gap: 4px; font-size: 13px; grid-column: 1 / -1; }
.words textarea { width: 100%; box-sizing: border-box; font: inherit; padding: 6px 8px; }
.cyh-country { display: grid; gap: 10px; }
.cyh-country .head { display: flex; gap: 10px; align-items: center; }
.cyh-country .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 8px 14px; font-size: 13px; }
.cyh-country label { display: grid; gap: 4px; }
.pair { display: flex; align-items: center; gap: 6px; }
.pair input { width: 64px; padding: 4px 6px; }
.red-n { display: inline-block; margin-left: 4px; min-width: 16px; padding: 0 5px; border-radius: 999px; background: #c62828; color: #fff; font-size: 11px; font-style: normal; line-height: 16px; text-align: center; }
</style>
