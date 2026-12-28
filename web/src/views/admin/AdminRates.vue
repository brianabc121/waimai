<script setup lang="ts">
// 系统 → 汇率 (docs/EXCHANGE_RATE_DESIGN.md §10): where the rates come from
// and how the last reads went, the jumps held back for a look (HL43), every
// read, the currencies (short names, units, common amounts, notes, on/off)
// and the countries (entry, list, central bank, consular line). Platform
// admins only; nothing here reaches an amount anywhere (HL45). A currency
// can be set to 接口推送: its prices then come from the operations API
// (docs/OPS_API_DESIGN.md YY80–YY88), whose jumps and fixes wait here too.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../../api'
import { has, intlTag, t } from '../../i18n'
import { fmtDateTime, fmtTime, ms } from './util'
import './fxStrings'

interface FxOfficial { bank: string; bank_name: string; base: string; quote: string; v: number; day: string; blend?: number }
interface FxStatus {
  source: string; source_url?: string; last_ok_at: string | null; last_try_at: string | null; next_at: string; fail_since: string | null; tries: number
  pending: number; day: string; currencies: number; stale: string[]; stale_majors: string[]; backfill_done: boolean; backfill_from?: string; mismatch: FxOfficial[]; webhook: boolean
  stale_pushed: string[] | null
}
interface Provider { key: string; day: string; per_usd: number }
interface FxHeld { id: number; ccy: string; day: string; per_usd: number; prev_day: string; prev_per_usd: number; jump: number; status: string; created_at: string; decided_at?: string; decided_by?: string; providers?: Provider[]
  kind: 'jump' | 'push' | 'fix'; key?: string; reason?: string }
interface FxFetch { id: number; at: string; kind: string; source: string; ok: boolean; rows: number; held: number; note: string; error: string; took_ms: number; key?: string }
interface FxCurrencySet { code: string; name: string; shown: boolean; major: boolean; unit: number; short: Record<string, string>; note: Record<string, string>; amounts: number[] | null; day?: string; per_usd?: number; stale?: boolean
  feed: 'auto' | 'push'; push_note: Record<string, string> | null }
interface FxCountryRow { country: string; local: string; mall: boolean; entry_on: boolean; codes: string[]; custom: boolean; bank: string; bank_set: boolean; bank_default: string; consular: string; consular_checked: string }
interface Bank { key: string; name: string }

type Tab = 'status' | 'held' | 'fetches' | 'currencies' | 'countries'
const tab = ref<Tab>('status')
const error = ref(''), notice = ref('')
const status = ref<FxStatus | null>(null)
const held = ref<FxHeld[]>([])
const fetches = ref<FxFetch[]>([])
const fetchMore = ref(true)
const currencies = ref<FxCurrencySet[]>([])
const countries = ref<FxCountryRow[]>([])
const banks = ref<Bank[]>([])
const busy = ref(false)

// a currency's flag from its first two letters, a country's name in the page's language
const flag = (c: string) => /^[A-WYZ][A-Z]/.test(c) ? String.fromCodePoint(...[...c.slice(0, 2)].map(x => 0x1F1E6 + x.charCodeAt(0) - 65)) : ''
const regionName = (cc: string) => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }).of(cc) ?? cc } catch { return cc } }
const kindText = (k: string) => has('ad.fx.kind.' + k) ? t('ad.fx.kind.' + k) : k
const fail = (e: unknown) => { error.value = (e as Error).message }
async function loadStatus() { status.value = await get<FxStatus>('/admin/fx/status') }
async function loadHeld() { held.value = (await get<{ held: FxHeld[] }>('/admin/fx/held')).held }
async function loadFetches(more = false) {
  const r = (await get<{ fetches: FxFetch[] }>(`/admin/fx/fetches?limit=50&offset=${more ? fetches.value.length : 0}`)).fetches
  // a read since the last page moves the rest down one: not twice
  const had = new Set(fetches.value.map(f => f.id))
  fetches.value = more ? [...fetches.value, ...r.filter(f => !had.has(f.id))] : r
  fetchMore.value = r.length === 50
}
const moreBusy = ref(false)
async function moreFetches() {
  if (moreBusy.value) return
  moreBusy.value = true
  try { await loadFetches(true) } catch (e) { fail(e) } finally { moreBusy.value = false }
}
async function loadCurrencies() { currencies.value = (await get<{ currencies: FxCurrencySet[] }>('/admin/fx/currencies')).currencies }
async function loadCountries() {
  const r = await get<{ countries: FxCountryRow[]; banks: Bank[] }>('/admin/fx/countries')
  countries.value = r.countries; banks.value = r.banks
}
onMounted(() => { Promise.all([loadStatus(), loadHeld(), loadFetches()]).catch(fail) })
function open(t0: Tab) {
  tab.value = t0; error.value = ''; notice.value = ''
  if (t0 === 'currencies') loadCurrencies().catch(fail)
  if (t0 === 'countries') loadCountries().catch(fail)
  // what the API pushed or reported shows up without a reload (OPS_API_DESIGN.md YY83, YY86)
  if (t0 === 'status') Promise.all([loadStatus(), loadFetches()]).catch(fail)
  if (t0 === 'held') loadHeld().catch(fail)
  if (t0 === 'fetches') loadFetches().catch(fail)
}

async function fetchNow() {
  if (busy.value) return
  busy.value = true; error.value = ''; notice.value = ''
  try {
    const f = await post<FxFetch>('/admin/fx/fetch')
    if (f.ok) notice.value = t('ad.fx.fetched', { n: f.rows })
    else error.value = f.error
    await Promise.all([loadStatus(), loadHeld(), loadFetches()])
  } catch (e) { fail(e) } finally { busy.value = false }
}

// the jumps held back (HL43)
const pending = computed(() => held.value.filter(h => h.status === 'pending'))
async function banksOf(h: FxHeld) {
  try { h.providers = (await get<{ providers: Provider[] }>(`/admin/fx/held/${h.id}/providers`)).providers } catch (e) { fail(e) }
}
const deciding = ref(0)
async function decide(h: FxHeld, confirm: boolean) {
  if (deciding.value) return
  deciding.value = h.id; error.value = ''
  try { await post(`/admin/fx/held/${h.id}/${confirm ? 'confirm' : 'discard'}`); await Promise.all([loadHeld(), loadStatus()]) }
  catch (e) { fail(e) } finally { deciding.value = 0 }
}
// who put a held one there: the hourly read, or a key's push or fix (YY83, YY84)
const heldBy = (h: FxHeld) => h.kind === 'jump' ? t('ad.fx.h.jump') : t('ad.fx.h.' + h.kind, { key: h.key || '—' })
const num = (v: number) => v >= 100 ? v.toLocaleString('en-US', { maximumFractionDigits: 2 }) : v.toPrecision(5)

// the currencies
const cq = ref('')
const shownCurrencies = computed(() => {
  const s = cq.value.trim().toLowerCase()
  return s ? currencies.value.filter(c => c.code.toLowerCase().includes(s) || c.name.toLowerCase().includes(s) || Object.values(c.short ?? {}).some(x => x.toLowerCase().includes(s))) : currencies.value
})
const UNITS = [0, 1, 100, 10000, 1000000]
const cEdit = ref('')
const cForm = reactive({ shown: true, unit: 0, zh: '', hant: '', en: '', note_zh: '', note_hant: '', note_en: '', amounts: '',
  feed: 'auto' as 'auto' | 'push', push_zh: '', push_hant: '', push_en: '' })
function editCurrency(c: FxCurrencySet) {
  cEdit.value = c.code
  Object.assign(cForm, { shown: c.shown, unit: c.unit, zh: c.short?.zh ?? '', hant: c.short?.['zh-Hant'] ?? '', en: c.short?.en ?? '',
    note_zh: c.note?.zh ?? '', note_hant: c.note?.['zh-Hant'] ?? '', note_en: c.note?.en ?? '', amounts: (c.amounts ?? []).join(', '),
    feed: c.feed || 'auto', push_zh: c.push_note?.zh ?? '', push_hant: c.push_note?.['zh-Hant'] ?? '', push_en: c.push_note?.en ?? '' })
}
const texts = (m: Record<string, string>) => Object.fromEntries(Object.entries(m).filter(([, v]) => v.trim()))
async function saveCurrency(c: FxCurrencySet) {
  error.value = ''
  const amounts = cForm.amounts.split(/[,，\s]+/).filter(Boolean).map(Number)
  try {
    await put(`/admin/fx/currencies/${c.code}`, { shown: cForm.shown, unit: Number(cForm.unit),
      short: texts({ zh: cForm.zh, 'zh-Hant': cForm.hant, en: cForm.en }), note: texts({ zh: cForm.note_zh, 'zh-Hant': cForm.note_hant, en: cForm.note_en }), amounts,
      feed: cForm.feed, push_note: texts({ zh: cForm.push_zh, 'zh-Hant': cForm.push_hant, en: cForm.push_en }) })
    cEdit.value = ''
    await loadCurrencies()
  } catch (e) { fail(e) }
}
const unitText = (u: number) => u ? u.toLocaleString('en-US') : t('ad.fx.c.auto')

// the countries
const nEdit = ref('')
const nForm = reactive({ entry_on: true, codes: '', custom: false, bank: '__default', consular: '', checked: '' })
function editCountry(r: FxCountryRow) {
  nEdit.value = r.country
  Object.assign(nForm, { entry_on: r.entry_on, codes: r.custom ? r.codes.join(', ') : '', custom: r.custom,
    bank: !r.bank_set ? '__default' : r.bank, consular: r.consular, checked: r.consular_checked })
}
async function saveCountry(r: FxCountryRow) {
  error.value = ''
  const codes = nForm.codes.split(/[,，\s]+/).filter(Boolean).map(s => s.toUpperCase())
  try {
    await put(`/admin/fx/countries/${r.country}`, { entry_on: nForm.entry_on, codes: codes.length ? codes : null,
      bank: nForm.bank === '__default' ? null : nForm.bank, consular: nForm.consular.trim(), consular_checked: nForm.checked.trim() })
    nEdit.value = ''
    await loadCountries()
  } catch (e) { fail(e) }
}
const bankName = (k: string) => banks.value.find(b => b.key === k)?.name ?? k
</script>

<template>
  <div class="adm-page adm-fx" data-testid="fx-admin">
    <div class="row wrap between">
      <p class="small muted" style="margin:0">{{ t('ad.fx.intro') }}</p>
      <button class="btn" :disabled="busy" data-testid="fx-fetch" @click="fetchNow">↻ {{ t('ad.fx.fetch') }}</button>
    </div>
    <div class="tabs" role="tablist">
      <button v-for="k in (['status', 'held', 'fetches', 'currencies', 'countries'] as Tab[])" :key="k" :class="{ on: tab === k }" :data-testid="'fx-tab-' + k" @click="open(k)">
        {{ t('ad.fx.tab.' + k) }}<span v-if="k === 'held' && pending.length" class="badge" data-testid="fx-held-badge"> {{ pending.length }}</span></button>
    </div>
    <div v-if="error" class="banner bad" data-testid="fx-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="fx-notice">{{ notice }}</div>

    <template v-if="tab === 'status'">
      <div v-if="status" class="fx-kpis" data-testid="fx-status">
        <div class="card"><small>{{ t('ad.fx.k.source') }}</small><b>{{ t('ad.fx.src.' + status.source) }}</b><i>{{ status.source_url || t('ad.fx.src_hint') }}</i></div>
        <div class="card"><small>{{ t('ad.fx.k.last') }}</small><b data-testid="fx-last">{{ status.last_ok_at ? fmtDateTime(status.last_ok_at) : '—' }}</b>
          <i :class="{ bad: status.fail_since }">{{ status.fail_since ? t('ad.fx.failing', { at: fmtDateTime(status.fail_since), n: status.tries }) : t('ad.fx.n_ccy', { n: status.currencies }) }}</i></div>
        <div class="card"><small>{{ t('ad.fx.k.next') }}</small><b>{{ fmtTime(status.next_at).slice(0, 5) }}</b><i>{{ t('ad.fx.every') }}</i></div>
        <div class="card"><small>{{ t('ad.fx.k.day') }}</small><b data-testid="fx-day">{{ status.day || '—' }}</b><i>{{ status.backfill_done ? t('ad.fx.backfill_done') : t('ad.fx.backfill', { day: status.backfill_from || '…' }) }}</i></div>
        <div class="card"><small>{{ t('ad.fx.k.stale') }}</small><b>{{ t('ad.fx.n_ccy', { n: status.stale.length }) }}</b><i :class="{ bad: status.stale_majors.length }">{{ status.stale_majors.length ? t('ad.fx.stale_majors', { list: status.stale_majors.join(', ') }) : status.stale.slice(0, 6).join(', ') || t('ad.fx.none') }}</i></div>
        <div v-if="status.stale_pushed?.length" class="card" data-testid="fx-stale-pushed"><small>{{ t('ad.fx.k.stale_pushed') }}</small><b>{{ t('ad.fx.n_ccy', { n: status.stale_pushed.length }) }}</b><i class="bad">{{ t('ad.fx.stale_pushed', { list: status.stale_pushed.join(', ') }) }}</i></div>
      </div>
      <div v-if="status && !status.webhook" class="banner warn">{{ t('ad.fx.no_webhook') }}</div>
      <div v-if="status?.mismatch.length" class="card">
        <div class="head"><h2>{{ t('ad.fx.mismatch_t') }}</h2></div>
        <table class="data"><tbody><tr v-for="m in status.mismatch" :key="m.bank + m.base + m.quote"><td>{{ m.bank_name }}</td><td>1 {{ m.base }} = {{ num(m.v) }} {{ m.quote }}</td><td class="muted">{{ num(m.blend ?? 0) }}</td><td>{{ m.day }}</td></tr></tbody></table>
      </div>
      <div class="card flush">
        <div class="head"><h2>{{ t('ad.fx.tab.fetches') }} <small class="muted">{{ t('ad.fx.f.keep') }}</small></h2></div>
        <table class="data"><tbody>
          <tr v-for="f in fetches.slice(0, 6)" :key="f.id"><td>{{ fmtDateTime(f.at) }}</td><td>{{ kindText(f.kind) }}<div v-if="f.key" class="small muted">{{ t('ad.fx.f.key', { key: f.key }) }}</div></td><td>{{ f.rows }}</td><td><span class="tag" :class="f.ok ? 'ok' : 'bad'">{{ f.ok ? t('ad.fx.f.ok') : t('ad.fx.f.fail') }}</span></td><td class="small muted">{{ f.error || f.note }}</td></tr>
        </tbody></table>
      </div>
    </template>

    <template v-else-if="tab === 'held'">
      <div class="banner info">{{ t('ad.fx.held_rule') }} {{ t('ad.fx.held_ops') }}</div>
      <div class="card flush">
        <div class="head"><h2>{{ t('ad.fx.held_t') }} <small class="muted">{{ t('ad.fx.held_hint') }}</small></h2></div>
        <table class="data" data-testid="fx-held">
          <thead><tr><th>{{ t('ad.fx.col.ccy') }}</th><th>{{ t('ad.fx.col.day') }}</th><th class="right">{{ t('ad.fx.col.new') }}</th><th class="right">{{ t('ad.fx.col.prev') }}</th><th class="right">{{ t('ad.fx.col.jump') }}</th><th>{{ t('ad.fx.col.by') }}</th><th>{{ t('ad.fx.col.banks') }}</th><th>{{ t('ad.fx.col.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="h in held" :key="h.id" :data-testid="'fx-held-' + h.ccy">
              <td><b>{{ flag(h.ccy) }} {{ h.ccy }}</b></td><td>{{ h.day }}</td><td class="right">{{ num(h.per_usd) }}</td>
              <td class="right"><template v-if="h.prev_day">{{ num(h.prev_per_usd) }} <span class="small muted">{{ h.prev_day }}</span></template><span v-else class="muted">—</span></td>
              <td class="right"><span v-if="h.prev_day" class="tag" :class="h.kind === 'fix' ? 'warn' : 'bad'">{{ (h.jump * 100).toFixed(1) }}%</span></td>
              <td class="small" :data-testid="'fx-held-by-' + h.ccy"><span class="tag" :class="{ brand: h.kind !== 'jump' }">{{ heldBy(h) }}</span><div v-if="h.reason" class="muted fx-why">{{ t('ad.fx.h.reason', { why: h.reason }) }}</div></td>
              <td class="small"><template v-if="h.providers">{{ h.providers.map(p => `${p.key} ${num(p.per_usd)} (${p.day})`).join(' · ') || '—' }}</template>
                <button v-else-if="h.status === 'pending'" class="btn small" @click="banksOf(h)">{{ t('ad.fx.see_banks') }}</button></td>
              <td><span class="tag" :class="{ warn: h.status === 'pending' }">{{ t('ad.fx.st.' + h.status) }}</span><div v-if="h.decided_by" class="small muted">{{ h.decided_by }} {{ fmtDateTime(h.decided_at ?? null) }}</div></td>
              <td><span v-if="h.status === 'pending'" class="row" style="gap:6px">
                <button class="btn small primary" :disabled="!!deciding" :data-testid="'fx-confirm-' + h.ccy" @click="decide(h, true)">{{ h.kind === 'fix' ? t('ad.fx.confirm_fix') : t('ad.fx.confirm') }}</button>
                <button class="btn small" :disabled="!!deciding" :data-testid="'fx-discard-' + h.ccy" @click="decide(h, false)">{{ t('ad.fx.discard') }}</button></span></td>
            </tr>
            <tr v-if="!held.length"><td colspan="9" class="muted">{{ t('ad.fx.no_held') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else-if="tab === 'fetches'">
      <div class="card flush">
        <table class="data" data-testid="fx-fetches">
          <thead><tr><th>{{ t('ad.fx.f.at') }}</th><th>{{ t('ad.fx.f.kind') }}</th><th>{{ t('ad.fx.k.source') }}</th><th class="right">{{ t('ad.fx.f.rows') }}</th><th class="right">{{ t('ad.fx.f.held') }}</th><th class="right">{{ t('ad.fx.f.took') }}</th><th></th><th>{{ t('ad.fx.f.note') }}</th></tr></thead>
          <tbody><tr v-for="f in fetches" :key="f.id"><td>{{ fmtDateTime(f.at) }}</td><td>{{ kindText(f.kind) }}<div v-if="f.key && f.key !== f.source" class="small muted">{{ t('ad.fx.f.key', { key: f.key }) }}</div></td><td>{{ f.source }}</td><td class="right">{{ f.rows }}</td><td class="right">{{ f.held || '' }}</td><td class="right">{{ ms(f.took_ms) }}</td>
            <td><span class="tag" :class="f.ok ? 'ok' : 'bad'">{{ f.ok ? t('ad.fx.f.ok') : t('ad.fx.f.fail') }}</span></td><td class="small">{{ f.error || f.note }}</td></tr></tbody>
        </table>
      </div>
      <button v-if="fetchMore" class="btn" style="justify-self:start" :disabled="moreBusy" @click="moreFetches">{{ t('ad.fx.more') }}</button>
    </template>

    <template v-else-if="tab === 'currencies'">
      <div class="row wrap between"><p class="small muted" style="margin:0">{{ t('ad.fx.c.hint') }}</p><input v-model="cq" type="search" :placeholder="t('ad.fx.c.search')" style="max-width:240px" data-testid="fx-c-search" /></div>
      <div class="card flush">
        <table class="data" data-testid="fx-currencies">
          <thead><tr><th>{{ t('ad.fx.col.ccy') }}</th><th>{{ t('ad.fx.c.short') }}</th><th>{{ t('ad.fx.c.unit') }}</th><th>{{ t('ad.fx.c.amounts') }}</th><th>{{ t('ad.fx.c.note') }}</th><th>{{ t('ad.fx.k.day') }}</th><th>{{ t('ad.fx.c.shown') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="c in shownCurrencies" :key="c.code">
              <tr :data-testid="'fx-c-' + c.code">
                <td><b>{{ flag(c.code) }} {{ c.code }}</b> <span v-if="c.major" class="tag brand">{{ t('ad.fx.c.major') }}</span> <span v-if="c.feed === 'push'" class="tag warn" :data-testid="'fx-c-push-' + c.code">{{ t('ad.fx.c.feed_push') }}</span><div class="small muted">{{ c.name }}</div></td>
                <td>{{ c.short?.zh || '—' }}<span v-if="c.short?.en" class="small muted"> · {{ c.short.en }}</span></td>
                <td>{{ unitText(c.unit) }}</td>
                <td class="small">{{ c.amounts?.length ? c.amounts.map(a => a.toLocaleString('en-US')).join(' · ') : t('ad.fx.c.default') }}</td>
                <td class="small" style="max-width:280px">{{ c.note?.zh || c.note?.en || '—' }}</td>
                <td class="small" :class="{ bad: c.stale }">{{ c.day || '—' }}</td>
                <td><span class="tag" :class="c.shown ? 'ok' : ''">{{ c.shown ? t('ad.fx.n.on') : t('ad.fx.n.off') }}</span></td>
                <td><button class="btn small" :data-testid="'fx-c-edit-' + c.code" @click="editCurrency(c)">{{ t('ad.fx.c.edit') }}</button></td>
              </tr>
              <tr v-if="cEdit === c.code"><td colspan="8">
                <form class="fx-form" @submit.prevent="saveCurrency(c)">
                  <label><b>{{ t('ad.fx.c.short') }} · {{ t('ad.fx.c.lang_zh') }}</b><input v-model="cForm.zh" maxlength="20" data-testid="fx-c-zh" /></label>
                  <label><b>{{ t('ad.fx.c.lang_hant') }}</b><input v-model="cForm.hant" maxlength="20" /></label>
                  <label><b>{{ t('ad.fx.c.lang_en') }}</b><input v-model="cForm.en" maxlength="20" /></label>
                  <label><b>{{ t('ad.fx.c.unit') }}</b><select v-model.number="cForm.unit"><option v-for="u in UNITS" :key="u" :value="u">{{ unitText(u) }}</option></select></label>
                  <label class="wide"><b>{{ t('ad.fx.c.amounts') }}</b><input v-model="cForm.amounts" data-testid="fx-c-amounts" /><small>{{ t('ad.fx.c.amounts_hint') }}</small></label>
                  <label class="wide"><b>{{ t('ad.fx.c.note') }} · {{ t('ad.fx.c.lang_zh') }}</b><textarea v-model="cForm.note_zh" maxlength="200" rows="2" data-testid="fx-c-note" /><small>{{ t('ad.fx.c.note_hint') }}</small></label>
                  <label class="wide"><b>{{ t('ad.fx.c.lang_hant') }}</b><textarea v-model="cForm.note_hant" maxlength="200" rows="2" /></label>
                  <label class="wide"><b>{{ t('ad.fx.c.lang_en') }}</b><textarea v-model="cForm.note_en" maxlength="200" rows="2" /></label>
                  <label><b>{{ t('ad.fx.c.feed') }}</b><select v-model="cForm.feed" :disabled="c.code === 'USD'" data-testid="fx-c-feed">
                    <option value="auto">{{ t('ad.fx.c.feed_auto') }}</option><option value="push">{{ t('ad.fx.c.feed_push') }}</option></select></label>
                  <p v-if="cForm.feed === 'push'" class="wide small muted fx-push-hint">{{ t('ad.fx.c.feed_hint') }}</p>
                  <template v-if="cForm.feed === 'push'">
                    <label class="wide"><b>{{ t('ad.fx.c.push_note') }} · {{ t('ad.fx.c.lang_zh') }}</b><input v-model="cForm.push_zh" maxlength="120" :placeholder="t('ad.fx.c.push_ph')" data-testid="fx-c-push-note" /><small>{{ t('ad.fx.c.push_note_hint') }}</small></label>
                    <label class="wide"><b>{{ t('ad.fx.c.lang_hant') }}</b><input v-model="cForm.push_hant" maxlength="120" /></label>
                    <label class="wide"><b>{{ t('ad.fx.c.lang_en') }}</b><input v-model="cForm.push_en" maxlength="120" /></label>
                  </template>
                  <label class="check"><input v-model="cForm.shown" type="checkbox" data-testid="fx-c-shown" /> {{ t('ad.fx.c.shown') }}</label>
                  <span class="row" style="gap:8px"><button class="btn primary" data-testid="fx-c-save">{{ t('save') }}</button><button type="button" class="btn" @click="cEdit = ''">{{ t('cancel') }}</button></span>
                </form>
              </td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </template>

    <template v-else>
      <p class="small muted" style="margin:0">{{ t('ad.fx.n.hint') }}</p>
      <div class="card flush">
        <table class="data" data-testid="fx-countries">
          <thead><tr><th>{{ t('ad.fx.n.country') }}</th><th>{{ t('ad.fx.n.local') }}</th><th>{{ t('ad.fx.n.entry') }}</th><th>{{ t('ad.fx.n.codes') }}</th><th>{{ t('ad.fx.n.bank') }}</th><th>{{ t('ad.fx.n.consular') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="r in countries" :key="r.country">
              <tr :data-testid="'fx-n-' + r.country">
                <td><b>{{ r.country }}</b> {{ regionName(r.country) }} <span v-if="r.mall" class="tag brand">{{ t('ad.fx.n.mall') }}</span></td>
                <td>{{ r.local }}</td>
                <td><span class="tag" :class="r.entry_on ? 'ok' : ''">{{ r.entry_on ? t('ad.fx.n.on') : t('ad.fx.n.off') }}</span></td>
                <td class="small" style="max-width:320px">{{ r.codes.join(' · ') }}<span v-if="!r.custom" class="muted"> ({{ t('ad.fx.c.default') }})</span></td>
                <td class="small">{{ r.bank ? bankName(r.bank) : t('ad.fx.n.bank_none') }}<span v-if="!r.bank_set" class="muted"> ({{ t('ad.fx.c.default') }})</span></td>
                <td class="small">{{ r.consular || '—' }}<div v-if="r.consular_checked" class="muted">{{ r.consular_checked }}</div></td>
                <td><button class="btn small" :data-testid="'fx-n-edit-' + r.country" @click="editCountry(r)">{{ t('ad.fx.c.edit') }}</button></td>
              </tr>
              <tr v-if="nEdit === r.country"><td colspan="7">
                <form class="fx-form" @submit.prevent="saveCountry(r)">
                  <label class="check"><input v-model="nForm.entry_on" type="checkbox" data-testid="fx-n-entry" /> {{ t('ad.fx.n.entry') }}</label>
                  <label class="wide"><b>{{ t('ad.fx.n.codes') }}</b><input v-model="nForm.codes" :placeholder="r.custom ? '' : r.codes.join(', ')" data-testid="fx-n-codes" /><small>{{ t('ad.fx.n.codes_hint') }}</small></label>
                  <label><b>{{ t('ad.fx.n.bank') }}</b><select v-model="nForm.bank" data-testid="fx-n-bank">
                    <option value="__default">{{ t('ad.fx.n.bank_default', { name: r.bank_default ? bankName(r.bank_default) : t('ad.fx.n.bank_none') }) }}</option>
                    <option value="">{{ t('ad.fx.n.bank_none') }}</option>
                    <option v-for="b in banks" :key="b.key" :value="b.key">{{ b.key }} · {{ b.name }}</option></select></label>
                  <label><b>{{ t('ad.fx.n.consular') }}</b><input v-model="nForm.consular" maxlength="40" placeholder="+63 2 8231 1033" data-testid="fx-n-consular" /></label>
                  <label><b>{{ t('ad.fx.n.checked') }}</b><input v-model="nForm.checked" type="date" data-testid="fx-n-checked" /></label>
                  <span class="row" style="gap:8px"><button class="btn primary" data-testid="fx-n-save">{{ t('save') }}</button><button type="button" class="btn" @click="nEdit = ''">{{ t('cancel') }}</button></span>
                </form>
              </td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<style scoped>
.fx-kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 10px; }
.fx-kpis .card { display: grid; gap: 2px; padding: 12px 14px; }
.fx-kpis small { color: var(--muted); font-size: 12px; }
.fx-kpis b { font-size: 17px; overflow-wrap: anywhere; }
.fx-kpis i { font-style: normal; font-size: 12px; color: var(--ok); overflow-wrap: anywhere; }
.fx-kpis i.bad, td.bad { color: var(--bad); }
.fx-form { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 10px 14px; align-items: end; padding: 6px 0; }
.fx-form label { display: grid; gap: 4px; font-size: 13px; }
.fx-form label.wide { grid-column: 1 / -1; }
.fx-form label.check { display: flex; align-items: center; gap: 6px; }
.fx-form small { color: var(--muted); font-size: 12px; }
.fx-form .wide { grid-column: 1 / -1; }
.fx-push-hint { margin: 0; }
.fx-why { max-width: 220px; overflow-wrap: anywhere; }
.badge { color: var(--bad); font-weight: 700; }
</style>
