<script setup lang="ts">
// The platform's look at new stores (docs/MERCHANT_SIGNUP_DESIGN.md §9.2):
// the stores that signed up themselves within their time as a new store,
// those with warning signs first, and a drawer to act on one.
import { computed, onMounted, ref, watch } from 'vue'
import { get, post, put } from '../../api'
import { has, money, t } from '../../i18n'
import { indName, loadHireTree } from '../../jobs'
import { setAdminView } from '../../session'
import Pager from './Pager.vue'
import { resumeMerchant, suspendMerchant } from './merchantActions'
import { loadNewStores } from './monitor'
import type { AuditEntry, MerchantFlag, MerchantRow, NewStoreDetail, NewStoreList, NewStoreRow } from './types'
import { fmtDate, fmtDateTime, qs } from './util'

const props = defineProps<{ newDays: number }>()
const emit = defineEmits<{ counts: [Record<string, number>] }>()

const SIZE = 20
const SHOWS = ['', 'flagged', 'opened', 'preparing', 'requested', 'reviewed'] as const
const q = ref(''), show = ref<string>(''), page = ref(1), error = ref('')
const list = ref<NewStoreList | null>(null)

async function load() {
  try {
    list.value = await get<NewStoreList>('/admin/new-stores' + qs({ q: q.value, show: show.value, page: page.value, page_size: SIZE }))
    emit('counts', list.value.counts)
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
onMounted(() => { void loadHireTree().catch(() => {}); void load() })
let timer = 0
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(() => { page.value = 1; void load() }, 250) })
function pick(s: string) { show.value = s; page.value = 1; void load() }
function go(p: number) { page.value = p; void load() }
// "asking to open" only shows while someone asks
const shows = computed(() => SHOWS.filter(s => s !== 'requested' || (list.value?.counts.requested ?? 0) > 0 || show.value === s))

// ---- how a row reads ----
const pad = (n: number) => String(n).padStart(2, '0')
function when(iso: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso), now = new Date(), hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const diff = Math.round((day(now) - day(d)) / 86400000)
  if (diff === 0) return t('nsa.today_at', { time: hm })
  if (diff === 1) return t('nsa.yesterday_at', { time: hm })
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}
// the flag of the store's country, made of two regional letters
function flagOf(cc: string): string {
  if (!/^[A-Za-z]{2}$/.test(cc)) return ''
  return String.fromCodePoint(...cc.toUpperCase().split('').map(c => 0x1f1e6 + c.charCodeAt(0) - 65))
}
type State = 'archived' | 'suspended' | 'requested' | 'preparing' | 'hidden' | 'open'
function stateOf(r: NewStoreRow): State {
  if (r.status === 'suspended') return r.archived ? 'archived' : 'suspended'
  if (!r.opened_at) return r.open_requested_at ? 'requested' : 'preparing'
  return r.mall_hidden ? 'hidden' : 'open'
}
const stateTag: Record<State, string> = { archived: '', suspended: 'bad', requested: 'warn', preparing: 'warn', hidden: 'bad', open: 'ok' }
const flagTag = (k: string) => (k === 'brand' || k === 'reported' || k === 'repeat' ? 'bad' : k === 'phone_country' || k === 'idle' ? '' : 'warn')
const flagShort = (f: MerchantFlag) => t('nsa.f.' + f.kind, { d: f.detail })
const flagLong = (f: MerchantFlag) => t('nsa.fd.' + f.kind, { d: f.detail })
const pct = (r: NewStoreRow) => (r.total ? Math.round((r.done / r.total) * 100) : 0)

// ---- the drawer ----
const open = ref<NewStoreDetail | null>(null), busy = ref(false), drawerError = ref('')
async function view(r: NewStoreRow) {
  drawerError.value = ''
  try { open.value = await get<NewStoreDetail>(`/admin/new-stores/${r.merchant_id}`) } catch (e) { error.value = (e as Error).message }
}
async function refresh() {
  if (open.value) open.value = await get<NewStoreDetail>(`/admin/new-stores/${open.value.merchant_id}`)
  await load()
  void loadNewStores().catch(() => {})
}
async function run(fn: () => Promise<unknown>) {
  if (busy.value) return
  busy.value = true; drawerError.value = ''
  try { await fn(); await refresh() } catch (e) { drawerError.value = (e as Error).message } finally { busy.value = false }
}
const d = computed(() => open.value)
const asMerchant = (r: NewStoreRow) => ({ id: r.merchant_id, name: r.name } as MerchantRow)
const reviewed = () => run(async () => {
  if (!confirm(t('nsa.a.reviewed_confirm', { name: d.value!.name }))) return
  await post(`/admin/merchants/${d.value!.merchant_id}/reviewed`)
})
const approve = () => run(async () => {
  if (!confirm(t('nsa.a.approve_confirm', { name: d.value!.name }))) return
  await post(`/admin/merchants/${d.value!.merchant_id}/approve-open`)
})
const hide = (hidden: boolean) => run(() => put(`/admin/mall/stores/${d.value!.branch_id}`, { hidden }))
const suspend = () => run(() => suspendMerchant(asMerchant(d.value!)))
const resume = () => run(() => resumeMerchant(asMerchant(d.value!)))
const clearFlag = (f: MerchantFlag) => run(() => post(`/admin/merchant-flags/${f.id}/clear`))
function enter() {
  const r = d.value!
  setAdminView({ id: r.branch_id, name: r.branch_name, slug: r.slug, currency: r.currency })
  location.href = '/merchant/orders'
}
const goods = computed(() => (d.value?.goods ?? []).filter(g => g.published).slice(0, 6)
  .map(g => `${g.name} ${money(g.price, d.value!.currency)}`).join(' · '))
function act(e: AuditEntry): string {
  const k = e.action === 'mall.store' ? (e.detail.hidden ? 'mall.hide' : 'mall.unhide') : e.action
  const s = t('nsa.act.' + k)
  return s === 'nsa.act.' + k ? e.action : s
}
const limits = computed(() => {
  const l = d.value?.limits
  if (!l) return t('nsa.d.not_new')
  return t('nsa.d.limits', { day: fmtDate(l.until).slice(5), sms: l.sms_today, cap: l.sms_day, staff: l.staff, max: l.staff_max,
    stored: t(l.stored_value ? 'nsa.d.stored_on' : 'nsa.d.stored_off') })
})
const fromText = (f: string) => (f ? t('nsa.d.from', { from: t('nsa.from.' + f) }) : '')
// what it picked when signing up: a kind of food store, or an industry (docs/OPEN_HIRING_DESIGN.md §4.2)
const typeName = (bt: string) => (bt ? has('nsa.t.' + bt) ? t('nsa.t.' + bt) : indName(bt) : '—')
const intro = computed(() => t('nsa.intro.new', { n: props.newDays }))
defineExpose({ load })
const today = computed(() => list.value?.today)
</script>

<template>
  <div class="nsa" data-testid="new-stores">
    <p class="small muted" style="margin:0">{{ intro }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div v-if="today" class="adm-grid4 stat">
      <div class="card"><div class="v">{{ today.signups }}</div><div class="small muted">{{ t('nsa.c.signups') }}</div></div>
      <div class="card"><div class="v">{{ today.opened }}</div><div class="small muted">{{ t('nsa.c.opened') }}</div></div>
      <div class="card"><div class="v">{{ today.new }}</div><div class="small muted">{{ t('nsa.c.new') }}</div></div>
      <div class="card"><div class="v" :style="today.to_review ? 'color:var(--bad)' : ''" data-testid="ns-to-review">{{ today.to_review }}</div>
        <div class="small muted">{{ t('nsa.c.to_review') }}</div></div>
    </div>
    <button v-if="(list?.counts.requested ?? 0) > 0 && show !== 'requested'" class="banner warn nsa-ask" data-testid="ns-requests" @click="pick('requested')">
      {{ t('nsa.requests_bar', { n: list!.counts.requested }) }} ›</button>

    <div class="row wrap">
      <div class="nsa-chips">
        <button v-for="s in shows" :key="s" :class="{ on: show === s }" :data-show="s || 'all'" @click="pick(s)">
          {{ t('nsa.show.' + (s || 'all')) }} {{ list?.counts[s || 'all'] ?? 0 }}</button>
      </div>
      <span class="grow"></span>
      <input v-model="q" :placeholder="t('nsa.search')" style="width:240px" data-testid="ns-search" />
    </div>

    <div class="card flush">
      <table class="data">
        <thead><tr><th>{{ t('nsa.col.store') }}</th><th>{{ t('nsa.col.signed') }}</th><th>{{ t('nsa.col.progress') }}</th>
          <th>{{ t('nsa.col.goods_orders') }}</th><th>{{ t('nsa.col.flags') }}</th><th>{{ t('nsa.col.state') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in list?.items ?? []" :key="r.merchant_id" class="click" :class="{ hot: r.flags.length }" data-testid="ns-row" :data-store="r.name"
            @click="view(r)">
            <td><b><span :title="r.country_code">{{ flagOf(r.country_code) }}</span> {{ r.name }}</b>
              <span v-if="r.hire_only" class="tag" data-testid="ns-hire-only">{{ t('nsa.hire_only') }}</span><div class="small muted mono">/s/{{ r.slug }}</div></td>
            <td class="num">{{ when(r.created_at) }}</td>
            <td><div class="nsa-prog"><i><b :style="{ width: pct(r) + '%' }"></b></i><span class="num">{{ r.done }}/{{ r.total }}</span></div>
              <div v-if="!r.opened_at && r.next" class="small muted">{{ t('nsa.stuck', { step: t('nsa.step.' + r.next) }) }}</div></td>
            <td class="num">{{ r.items }} / {{ r.orders }}</td>
            <td><div class="nsa-flags"><span v-for="f in r.flags" :key="f.id" class="tag" :class="flagTag(f.kind)" :data-flag="f.kind">{{ flagShort(f) }}</span></div></td>
            <td><span class="tag" :class="stateTag[stateOf(r)]" data-testid="ns-state" :data-state="stateOf(r)">{{ t('nsa.st.' + stateOf(r)) }}</span>
              <div v-if="r.reviewed_at" class="small muted">{{ t('nsa.st.reviewed') }}</div></td>
          </tr>
          <tr v-if="list && list.items.length === 0"><td colspan="6" class="muted">{{ t('nsa.empty') }}</td></tr>
        </tbody>
      </table>
    </div>
    <Pager :total="list?.total ?? 0" :page="page" :size="SIZE" @go="go" />

    <template v-if="d">
      <div class="adm-mask" @click="open = null"></div>
      <aside class="adm-drawer nsa-drawer" data-testid="ns-drawer" :data-store="d.name">
        <div class="dh">
          <div class="row"><h2 style="font-size:18px">{{ d.name }}</h2><span class="grow"></span>
            <button class="btn small" :aria-label="t('close')" @click="open = null">✕</button></div>
          <div class="small muted">{{ [t('nsa.d.signed', { time: when(d.created_at) }), d.phone, fromText(d.signup_from),
            d.opened_at ? t('nsa.d.opened', { time: when(d.opened_at) }) : ''].filter(Boolean).join(' · ') }}</div>
        </div>
        <div class="db">
          <div v-if="drawerError" class="banner bad" style="margin-bottom:10px">{{ drawerError }}</div>
          <div class="nsa-preview">
            <div class="cover" :style="d.cover_url ? { backgroundImage: `url(${d.cover_url})` } : {}"></div>
            <div class="body">
              <b>{{ d.branch_name }}</b><span class="muted"> · {{ typeName(d.business_type) }}<template v-if="d.hire_only"> · {{ t('nsa.hire_only') }}</template> · {{ t('nsa.d.n_goods', { n: d.items }) }}</span>
              <div class="small muted nsa-goods">{{ goods || t('nsa.d.no_goods') }}</div>
            </div>
          </div>

          <div v-for="f in d.flags" :key="f.id" class="nsa-flag" :class="flagTag(f.kind)" data-testid="ns-flag" :data-flag="f.kind">
            <span>⚠ <b>{{ flagShort(f) }}</b><span class="small" style="display:block">{{ flagLong(f) }}</span></span>
            <button class="btn small" :disabled="busy" @click="clearFlag(f)">{{ t('nsa.clear_flag') }}</button>
          </div>
          <div class="nsa-limits small" data-testid="ns-limits">🛡 {{ limits }}</div>

          <div class="nsa-acts">
            <a class="btn" :href="'/s/' + d.slug" target="_blank" rel="noopener">{{ t('nsa.a.page') }}</a>
            <button class="btn" @click="enter">{{ t('nsa.a.enter') }}</button>
            <router-link class="btn" :to="`/admin/support?party=b_${d.branch_id}`">{{ t('nsa.a.contact') }}</router-link>
            <button v-if="d.mall_hidden" class="btn" :disabled="busy" data-testid="ns-unhide" @click="hide(false)">{{ t('nsa.a.unhide') }}</button>
            <button v-else class="btn danger-line" :disabled="busy" data-testid="ns-hide" @click="hide(true)">{{ t('nsa.a.hide') }}</button>
            <button v-if="d.status === 'suspended'" class="btn" :disabled="busy" @click="resume">{{ t('nsa.a.resume') }}</button>
            <button v-else class="btn danger-line" :disabled="busy" data-testid="ns-suspend" @click="suspend">{{ t('nsa.a.suspend') }}</button>
            <button v-if="d.open_requested_at && !d.opened_at" class="btn primary" :disabled="busy" data-testid="ns-approve" @click="approve">{{ t('nsa.a.approve') }}</button>
            <button v-if="!d.reviewed_at" class="btn ok" :disabled="busy" data-testid="ns-reviewed" @click="reviewed">{{ t('nsa.a.reviewed') }}</button>
          </div>
          <p class="small muted">{{ t('nsa.a.reviewed_hint') }}</p>

          <h3>{{ t('nsa.d.reports') }}</h3>
          <ul class="nsa-list">
            <li v-for="r in d.report_list" :key="r.id"><span class="num muted">{{ fmtDateTime(r.created_at) }}</span> <b>{{ t('rr.' + r.reason) }}</b> {{ r.detail }}
              <span v-if="r.contact" class="muted">· {{ r.contact }}</span></li>
            <li v-if="d.report_list.length === 0" class="muted">{{ t('nsa.d.no_reports') }}</li>
          </ul>
          <h3>{{ t('nsa.d.flags') }}</h3>
          <ul class="nsa-list">
            <li v-for="f in d.all_flags" :key="f.id" :class="{ muted: f.cleared_at }"><span class="num muted">{{ fmtDateTime(f.created_at) }}</span> {{ flagShort(f) }}
              <span v-if="f.cleared_at" class="small">· {{ t('nsa.cleared', { who: f.cleared_by || '—' }) }}</span></li>
            <li v-if="d.all_flags.length === 0" class="muted">{{ t('nsa.d.no_flags') }}</li>
          </ul>
          <h3>{{ t('nsa.d.history') }}</h3>
          <ul class="nsa-list">
            <li v-for="e in d.history" :key="e.id"><span class="num muted">{{ fmtDateTime(e.created_at) }}</span> {{ e.admin_name }} · {{ act(e) }}</li>
            <li v-if="d.history.length === 0" class="muted">{{ t('nsa.d.no_history') }}</li>
          </ul>
        </div>
      </aside>
    </template>
  </div>
</template>

<style scoped>
.nsa { display: grid; gap: 14px; }
.nsa .stat .card .v { margin-top: 0; }
.nsa-ask { text-align: start; cursor: pointer; border: 0; font: inherit; font-weight: 600; }
.nsa-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.nsa-chips button { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 14px; font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap; }
.nsa-chips button.on { border-color: var(--brand); color: var(--brand-dark, var(--brand)); background: #fff4ef; }
tr.hot td { background: #fff7f3; }
.nsa-prog { display: flex; align-items: center; gap: 8px; }
.nsa-prog i { display: block; width: 88px; height: 7px; border-radius: 99px; background: #eceef0; overflow: hidden; flex: none; }
.nsa-prog b { display: block; height: 100%; background: var(--brand); border-radius: 99px; }
.nsa-flags { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; }
.nsa-drawer { width: 480px; }
.nsa-drawer h3 { font-size: 14px; margin: 16px 0 6px; }
.nsa-preview { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; margin-bottom: 12px; }
.nsa-preview .cover { height: 110px; background: linear-gradient(120deg, #8a1c12, #d4521c 60%, #f0a020); background-size: cover; background-position: center; }
.nsa-preview .body { padding: 10px 12px; }
.nsa-goods { margin-top: 3px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nsa-flag { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; border-radius: 10px; padding: 9px 12px; margin-bottom: 8px; background: #f3f4f6; }
.nsa-flag.bad { background: #fdecec; color: #8f1d1d; } .nsa-flag.warn { background: #fdf5dd; color: #7a5300; }
.nsa-flag .btn { flex: none; }
.nsa-limits { background: #f3f4f6; border-radius: 10px; padding: 9px 12px; margin-bottom: 12px; }
.nsa-acts { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.nsa-acts .btn { justify-content: center; text-align: center; }
.nsa-acts a.btn { color: inherit; }
.btn.danger-line { color: var(--bad); border-color: #f0b8b8; }
.btn.ok { background: var(--ok); border-color: var(--ok); color: #fff; }
.nsa-list { list-style: none; padding: 0; margin: 0; display: grid; gap: 5px; font-size: 13px; }
@media (max-width: 767px) { .nsa .stat { grid-template-columns: 1fr 1fr; } }
</style>
