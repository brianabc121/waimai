<script setup lang="ts">
// The store's 竞价推广 page (docs/MALL_ADS_DESIGN.md §10): 概况, 推广计划,
// 点击明细, 数据 and 规则 are their own files (TgOverview, TgPlanEdit,
// TgClicks, TgData, TgRules); this one
// holds the tabs and the 推广金 (§9, mockup 06): what the merchant has to
// spend on its sponsored listings, the
// record of the book, topping it up by transfer and asking for it back, and
// beside it the merchant's two other books with the platform, each kept on
// its own (brian 2026-12-24: "两边是彼此独立的两个额度"). Every amount is
// the server's. Looking is for those who see the bills; paying in and
// asking back are the owner's, as paying the platform's fees is. With hq,
// the head office's page (HqTg, §18.7): its brands' campaigns on the same
// book, the boss as the owner (tgWhere).
import { computed, defineAsyncComponent, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { blob, get, newKey, post } from '../api'
import { exactMinor } from '../amountText'
import { money, t } from '../i18n'
import { latest, refused, stableKey } from '../retry'
import { type TgPage, type TgRefund, type TgTopup, tgError, tgSigned } from '../tg'
import '../fees'
import '../officeStrings'
import TgPay from './TgPay.vue'
import TgOverview from './TgOverview.vue'
import TgPlanEdit from './TgPlanEdit.vue'
import TgClicks from './TgClicks.vue'
import TgRules from './TgRules.vue'
import TgData from './TgData.vue'
import { provideTgWhere, tgWhereFor } from '../tgWhere'
import { TG_CHANNELS, type TgChannel } from '../tgChannel'
const TgChannelPlan = defineAsyncComponent(() => import('./TgChannelPlan.vue'))
import { clock, dayOf } from './staff/time'

const props = defineProps<{ hq?: number }>()
const where = tgWhereFor(props.hq)
provideTgWhere(where)
const base = where.base
type Tab = 'overview' | 'plan' | 'clicks' | 'data' | 'wallet' | 'rules'
const TABS: Tab[] = ['overview', 'plan', 'clicks', 'data', 'wallet', 'rules']
const route = useRoute(), router = useRouter()
const tab = computed<Tab>(() => TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'overview')
const planBrand = computed(() => Number(route.query.brand) || undefined)
// the plan's channel (docs/LISTING_ADS_DESIGN.md §9.3): the mall, or the plaza's homes or directory;
// a head office plans in the mall only for now
const planCh = computed<'mall' | TgChannel>(() => !where.hq && TG_CHANNELS.includes(route.query.ch as TgChannel) ? route.query.ch as TgChannel : 'mall')
function go(k: string, brand?: number, ch?: string) {
  notice.value = ''
  const c = k === 'plan' ? ch ?? (planCh.value === 'mall' ? undefined : planCh.value) : undefined
  router.replace({ query: k === 'overview' ? {} : { tab: k, ...(brand ? { brand: String(brand) } : {}), ...(c && c !== 'mall' ? { ch: c } : {}) } })
  if (k === 'wallet') load()
}
const page = ref<TgPage | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
const tz = computed(() => page.value?.timezone || 'Asia/Manila')
const when = (iso: string) => `${dayOf(iso, tz.value)} ${clock(iso, tz.value)}`
const cur = computed(() => page.value?.currency ?? '')
const wallet = computed(() => page.value?.wallets.find(w => w.currency === cur.value) ?? null)
const available = computed(() => wallet.value?.available ?? 0)
const signed = (v: number) => tgSigned(v, cur.value, money)
const waiting = computed(() => page.value?.topups.topups.filter(p => p.status === 'submitted') ?? [])
const asked = computed(() => page.value?.refunds.refunds.find(r => r.status === 'asked') ?? null)
const owner = computed(() => where.owner)

const reads = latest()
async function load() {
  const fresh = reads.next()
  error.value = ''
  try {
    const p = await get<TgPage>(`${base}/wallet`)
    if (fresh()) page.value = p
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(load)

// each list goes on by itself from its last row; a page read again meanwhile starts them over
const turning = ref('')
async function turn(k: 'lines' | 'topups' | 'refunds') {
  const p = page.value
  if (!p || turning.value) return
  const last = (k === 'lines' ? p.lines : k === 'topups' ? p.topups.topups : p.refunds.refunds).slice(-1)[0]?.id
  if (!last) return
  turning.value = k; error.value = ''
  try {
    const n = await get<TgPage>(`${base}/wallet?${k}_before=${last}`)
    if (page.value !== p) return
    page.value = k === 'lines' ? { ...p, lines: [...p.lines, ...n.lines], lines_more: n.lines_more }
      : k === 'topups' ? { ...p, topups: { ...p.topups, topups: [...p.topups.topups, ...n.topups.topups], more: n.topups.more } }
        : { ...p, refunds: { ...p.refunds, refunds: [...p.refunds.refunds, ...n.refunds.refunds], more: n.refunds.more } }
  } catch (e) { error.value = (e as Error).message } finally { turning.value = '' }
}

// ---- topping up ----
const paying = ref(false)
function sent() { paying.value = false; notice.value = t('tg.p.sent'); load() }
function payClosed(unsure: boolean) { paying.value = false; if (unsure) load() }
async function withdrawTopup(p: TgTopup) {
  if (busy.value || !confirm(t('fw.py.withdraw_ask'))) return
  busy.value = true; error.value = ''
  try { await post(`${base}/topups/${p.id}/withdraw`, undefined, { 'Idempotency-Key': newKey() }); await load() } catch (e) { const said = tgError(e); await load(); error.value = said } finally { busy.value = false }
}
// the screenshot is private: fetched with the session and shown in its own tab
async function photo(p: TgTopup) {
  error.value = ''
  const tab = window.open('', '_blank')
  try {
    const u = await blob(`${base}/topups/${p.id}/proof`)
    if (tab) tab.location.href = u; else window.location.href = u
  } catch (e) { tab?.close(); error.value = (e as Error).message }
}

// ---- asking for it back ----
const asking = ref(false)
const f = reactive({ amount: '', to: '', note: '', error: '' })
const askKeys = stableKey()
function openAsk() {
  notice.value = ''
  Object.assign(f, { amount: available.value > 0 ? String(available.value / 100) : '', to: f.to, note: '', error: '' })
  asking.value = true
}
async function ask() {
  if (busy.value) return
  f.error = ''
  const amount = exactMinor(f.amount)
  if (!amount) { f.error = t('tg.e.amount'); return }
  if (f.to.trim().length < 2) { f.error = t('tg.e.to'); return }
  const body = { currency: cur.value, amount, send_to: f.to.trim(), note: f.note.trim() }
  if (!confirm(t('tg.f.ask', { v: money(amount, cur.value) }))) return
  busy.value = true
  try {
    await post<{ refund: TgRefund }>(`${base}/refunds`, body, { 'Idempotency-Key': askKeys.for(body) })
    askKeys.done(); asking.value = false; notice.value = t('tg.f.sent'); await load()
  } catch (e) {
    if (refused(e)) askKeys.done()
    f.error = tgError(e, v => money(v, cur.value))
  } finally { busy.value = false }
}
async function withdrawRefund(r: TgRefund) {
  if (busy.value || !confirm(t('tg.r.withdraw_ask'))) return
  busy.value = true; error.value = ''
  try { await post(`${base}/refunds/${r.id}/withdraw`, undefined, { 'Idempotency-Key': newKey() }); await load() } catch (e) { const said = tgError(e); await load(); error.value = said } finally { busy.value = false }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page tg" data-testid="tg-page" :data-hq="where.hq || undefined">
    <div class="ox-head">
      <div><h1>{{ t('tg.nav') }}</h1><p v-if="tab === 'wallet'" class="ox-sub">{{ t('tg.hint') }}</p>
        <p v-else-if="where.hq" class="ox-sub" data-testid="tg-hq-hint">{{ t('tg.hq.hint') }}</p></div>
    </div>
    <div class="ox-tabs" role="tablist">
      <button v-for="k in TABS" :key="k" role="tab" :class="{ on: tab === k }" :aria-selected="tab === k" :data-testid="'tg-tab-' + k" @click="go(k)">{{ t('tg.t.' + k) }}</button>
    </div>
    <TgOverview v-if="tab === 'overview'" class="tabbed" @go="go" />
    <template v-else-if="tab === 'plan'">
      <div v-if="!where.hq" class="chs" role="tablist" data-testid="tg-channels">
        <button v-for="c in ['mall', ...TG_CHANNELS]" :key="c" type="button" role="tab" :aria-selected="planCh === c" :class="{ on: planCh === c }"
          :data-testid="'tg-ch-' + c" @click="go('plan', undefined, c)">{{ t('tg.ch.' + c) }}</button>
        <span class="s">{{ t('tg.ch.hint') }}</span>
      </div>
      <TgPlanEdit v-if="planCh === 'mall'" class="tabbed" :brand="planBrand" @go="go" />
      <TgChannelPlan v-else :key="planCh" class="tabbed" :channel="planCh" :brand="planBrand" @go="(k: string, b?: number) => go(k, b)" />
    </template>
    <TgClicks v-else-if="tab === 'clicks'" class="tabbed" />
    <TgData v-else-if="tab === 'data'" class="tabbed" />
    <TgRules v-else-if="tab === 'rules'" class="tabbed" />
    <template v-else>
    <div v-if="error" class="banner bad" data-testid="tg-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="tg-notice" @click="notice = ''">{{ notice }}</div>

    <div v-if="page" class="cols">
      <div class="main stack">
        <div class="ox-panel now" data-testid="tg-now">
          <div class="grow">
            <span class="l">{{ t('tg.available') }}</span>
            <b class="v" data-testid="tg-available">{{ money(available, cur) }}</b>
            <small v-if="wallet && wallet.balance !== wallet.available" class="s">{{ t('tg.on_books', { v: money(wallet.balance, cur) }) }}</small>
          </div>
          <div class="acts">
            <button class="btn primary" :disabled="!owner" :title="owner ? '' : t('tg.owner_only')" data-testid="tg-pay-open" @click="paying = true; notice = ''">{{ t('tg.pay') }}</button>
            <button class="btn" :disabled="!owner || available <= 0 || !!asked" :title="owner ? '' : t('tg.owner_only')" data-testid="tg-ask-open" @click="openAsk">{{ t('tg.ask') }}</button>
          </div>
        </div>
        <div v-if="waiting.length" class="banner warn" data-testid="tg-waiting">{{ t('tg.waiting', { n: waiting.length, v: money(waiting.reduce((s, p) => s + p.amount, 0), cur) }) }}</div>

        <form v-if="asking" class="ox-panel stack" data-testid="tg-ask" @submit.prevent="ask">
          <div class="ox-panel-h"><h2>{{ t('tg.f.title') }}</h2></div>
          <p class="s" style="margin:0">{{ t('tg.f.hint') }}</p>
          <div class="banner warn" data-testid="tg-ask-stops">{{ t('tg.f.stops') }}</div>
          <div class="form">
            <label>{{ t('tg.f.amount') }} ({{ cur }}) · {{ t('tg.f.most', { v: money(available, cur) }) }}<input v-model="f.amount" inputmode="decimal" data-testid="tg-ask-amount" /></label>
            <label class="wide">{{ t('tg.f.to') }}<input v-model="f.to" maxlength="200" data-testid="tg-ask-to" /></label>
            <label class="wide">{{ t('tg.f.note') }}<input v-model="f.note" maxlength="200" data-testid="tg-ask-note" /></label>
          </div>
          <div v-if="f.error" class="banner bad" data-testid="tg-ask-error">{{ f.error }}</div>
          <div class="row" style="gap:8px;justify-content:flex-end">
            <button type="button" class="btn" :disabled="busy" @click="asking = false">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="busy" data-testid="tg-ask-submit">{{ t('tg.f.submit') }}</button>
          </div>
        </form>

        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('tg.lines') }}</h2></div>
          <div class="ox-scroll">
            <table class="data" data-testid="tg-lines">
              <thead><tr><th>{{ t('tg.c.time') }}</th><th>{{ t('tg.c.what') }}</th><th class="r">{{ t('tg.c.amount') }}</th><th class="r">{{ t('tg.c.after') }}</th></tr></thead>
              <tbody>
                <tr v-for="l in page.lines" :key="l.journal_id" data-testid="tg-line" :data-kind="l.kind">
                  <td class="nowrap">{{ when(l.at) }}</td>
                  <td><b>{{ t('tg.k.' + l.kind) }}</b><span v-if="l.note" class="small muted"> · {{ l.note }}</span></td>
                  <td class="r" :class="{ plus: l.amount > 0 }">{{ signed(l.amount) }}</td>
                  <td class="r">{{ money(l.after, cur) }}</td>
                </tr>
                <tr v-if="!page.lines.length"><td colspan="4" class="ox-empty">{{ t('tg.lines_none') }}</td></tr>
              </tbody>
              <tfoot v-if="wallet"><tr><td colspan="4" class="sum" data-testid="tg-sum">{{ t('tg.sum', { p: money(wallet.paid_in, cur), m: money(wallet.from_balance, cur),
                s: money(wallet.spent, cur), o: money(wallet.paid_back, cur), b: money(wallet.balance, cur) }) }}</td></tr></tfoot>
            </table>
          </div>
          <button v-if="page.lines_more" class="btn small more" :disabled="!!turning" data-testid="tg-lines-more" @click="turn('lines')">{{ t('tg.cl.more') }}</button>
        </div>

        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('tg.topups') }}</h2></div>
          <div class="ox-scroll">
            <table class="data" data-testid="tg-topups">
              <thead><tr><th>{{ t('fw.py.c.sent') }}</th><th class="r">{{ t('fw.py.c.amount') }}</th><th>{{ t('fw.py.c.way') }}</th><th>{{ t('fw.py.c.status') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="p in page.topups.topups" :key="p.id" data-testid="tg-topup" :data-status="p.status">
                  <td class="nowrap">{{ when(p.created_at) }}<div v-if="p.by" class="small muted">{{ p.by }}</div></td>
                  <td class="r"><b>{{ money(p.amount, p.currency) }}</b></td>
                  <td>{{ p.source === 'platform' ? t('fw.py.by_platform') : p.method }}<div v-if="p.source === 'platform'" class="small muted">{{ p.method }}</div>
                    <div v-if="p.ref_tail" class="small muted">{{ t('fw.py.ref', { s: p.ref_tail }) }}</div></td>
                  <td><span class="tag" :class="{ ok: p.status === 'confirmed', warn: p.status === 'submitted', bad: p.status === 'rejected' || p.status === 'revoked' }">{{ t('fw.py.st.' + p.status) }}</span>
                    <div v-if="p.confirmed != null && p.confirmed !== p.amount" class="small">{{ t('fw.py.confirmed_as', { v: money(p.confirmed, p.currency) }) }}</div>
                    <div v-if="p.status === 'revoked' && p.revoke_note" class="small muted">{{ t('fw.py.why', { s: p.revoke_note }) }}</div>
                    <div v-else-if="p.decide_note && p.source === 'merchant'" class="small muted">{{ t('fw.py.why', { s: p.decide_note }) }}</div></td>
                  <td class="r nowrap">
                    <button v-if="p.proof" class="btn small" data-testid="tg-topup-photo" @click="photo(p)">{{ t('fw.py.photo') }}</button>
                    <button v-if="p.status === 'submitted' && p.source === 'merchant' && owner" class="btn small" :disabled="busy" data-testid="tg-topup-withdraw" @click="withdrawTopup(p)">{{ t('fw.py.withdraw') }}</button>
                  </td>
                </tr>
                <tr v-if="!page.topups.topups.length"><td colspan="5" class="ox-empty">{{ t('tg.topups_none') }}</td></tr>
              </tbody>
            </table>
          </div>
          <button v-if="page.topups.more" class="btn small more" :disabled="!!turning" data-testid="tg-topups-more" @click="turn('topups')">{{ t('tg.cl.more') }}</button>
        </div>

        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('tg.refunds') }}</h2></div>
          <div class="ox-scroll">
            <table class="data" data-testid="tg-refunds">
              <thead><tr><th>{{ t('fw.py.c.sent') }}</th><th class="r">{{ t('fw.py.c.amount') }}</th><th>{{ t('tg.f.to') }}</th><th>{{ t('fw.py.c.status') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-for="r in page.refunds.refunds" :key="r.id" data-testid="tg-refund" :data-status="r.status">
                  <td class="nowrap">{{ when(r.created_at) }}<div v-if="r.by" class="small muted">{{ r.by }}</div></td>
                  <td class="r"><b>{{ money(r.amount, r.currency) }}</b></td>
                  <td class="small">{{ r.send_to }}<div v-if="r.note" class="muted">{{ r.note }}</div></td>
                  <td><span class="tag" :class="{ ok: r.status === 'paid', warn: r.status === 'asked', bad: r.status === 'rejected' || r.status === 'revoked' }">{{ t('tg.r.st.' + r.status) }}</span>
                    <div v-if="r.paid != null" class="small">{{ t('tg.r.paid', { v: money(r.paid, r.currency) }) }}</div>
                    <div v-if="r.paid_on" class="small muted">{{ t('tg.r.sent', { d: r.paid_on, ref: r.transfer_ref }) }}</div>
                    <div v-if="r.status === 'revoked' && r.revoke_note" class="small muted">{{ t('fw.py.why', { s: r.revoke_note }) }}</div>
                    <div v-else-if="r.decide_note" class="small muted">{{ t('fw.py.why', { s: r.decide_note }) }}</div></td>
                  <td class="r"><button v-if="r.status === 'asked' && owner" class="btn small" :disabled="busy" data-testid="tg-refund-withdraw" @click="withdrawRefund(r)">{{ t('fw.py.withdraw') }}</button></td>
                </tr>
                <tr v-if="!page.refunds.refunds.length"><td colspan="5" class="ox-empty">{{ t('tg.refunds_none') }}</td></tr>
              </tbody>
            </table>
          </div>
          <button v-if="page.refunds.more" class="btn small more" :disabled="!!turning" data-testid="tg-refunds-more" @click="turn('refunds')">{{ t('tg.cl.more') }}</button>
        </div>
      </div>

      <aside class="side stack">
        <div class="ox-panel stack books" data-testid="tg-books">
          <div class="ox-panel-h"><h2>{{ t('tg.books') }}</h2></div>
          <div class="book mb" data-testid="tg-book-mb">
            <div class="row between"><b>{{ t('tg.b.mb') }}</b><b class="amt">{{ money(page.merchant_balance, cur) }}</b></div>
            <p>{{ t('tg.b.mb_hint') }}</p>
          </div>
          <div class="book fee" data-testid="tg-book-fee">
            <div class="row between"><b>{{ t('tg.b.fee') }}</b>
              <b class="amt" :class="{ owe: page.fee_due > 0 }">{{ page.fee_due < 0 ? t('tg.b.ahead', { v: money(-page.fee_due, cur) }) : t('tg.b.owed', { v: money(page.fee_due, cur) }) }}</b></div>
            <p>{{ t('tg.b.fee_hint') }}</p>
          </div>
          <div class="book ad" data-testid="tg-book-tg">
            <div class="row between"><b>{{ t('tg.t.wallet') }}</b><b class="amt">{{ money(available, cur) }}</b></div>
            <p>{{ t('tg.b.tg_hint') }}</p>
          </div>
          <p class="apart">{{ t('tg.b.apart') }}</p>
        </div>
        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('tg.f.title') }}</h2></div>
          <p class="s" style="margin:0">{{ t('tg.f.hint') }}</p>
          <p class="s" style="margin:6px 0 0">{{ t('tg.f.stops') }}</p>
        </div>
      </aside>
    </div>
    <TgPay v-if="paying && page" :currency="cur" :available="available" :tz="tz" @close="payClosed" @sent="sent" />
    </template>
  </div>
  </div>
</template>

<style scoped>
.more { margin-top: 8px; }
.tabbed { margin-top: 12px; }
.chs { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 12px; }
.chs button { border: 1px solid #e3d2bb; background: #fff; color: #6f5a4b; border-radius: 999px; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; }
.chs button.on { background: #9a2a1c; border-color: #9a2a1c; color: #fff; font-weight: 600; }
.chs .s { color: var(--muted); font-size: 12.5px; }
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 16px; align-items: start; margin-top: 12px; }
@media (max-width: 1000px) { .cols { grid-template-columns: 1fr; } }
.now { display: flex; gap: 16px; align-items: center; flex-wrap: wrap; border-color: #e7b9a4; background: #fff7f1; }
.now .l { display: block; color: var(--muted); font-size: 13px; }
.now .v { display: block; font-size: 34px; color: #8a1f17; font-variant-numeric: tabular-nums; line-height: 1.2; }
.now .s, .s { color: var(--muted); font-size: 12.5px; }
.now .acts { display: flex; gap: 8px; }
.form { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 10px 12px; }
.form label { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; }
.plus { color: #2f6f7a; }
td .btn + .btn { margin-inline-start: 6px; }
.sum { background: #fbf4ea; font-size: 13px; color: #4a3428; }
.books .book { border-radius: 12px; padding: 10px 12px; border: 1px solid; }
.books .book p { margin: 6px 0 0; font-size: 13px; color: #5b4636; line-height: 1.5; }
.books .amt { font-size: 18px; font-variant-numeric: tabular-nums; }
.book.mb { background: #fff8e8; border-color: #ecd49c; }
.book.fee { background: #fff3f1; border-color: #efc2ba; } .book.fee .amt.owe { color: #b3261e; }
.book.ad { background: #f1f6fd; border-color: #b9cfe9; } .book.ad .amt { color: #2f6f7a; }
.apart { margin: 0; font-size: 12.5px; color: #5b4636; background: #f3ece2; border-radius: 10px; padding: 8px 10px; }
</style>
