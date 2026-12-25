<script setup lang="ts">
// 开放平台 › 调用监控 › 平台推单 (docs/OPEN_API_DESIGN.md §9.2): each
// partner's pushes since a time — taken, refused (by the error), 金额不符,
// with lines not matched, called off — and how its callbacks went; the
// pushed orders; one of them as it came (unsealed, the one who looked is
// written down) beside the lines as we made them.
import './openAdminStrings'
import '../openapi/platformStrings'
import { onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { money, t } from '../../i18n'
import { poll } from './monitor'
import { count, fmtDateTime, pct, qs } from './util'

interface Summary { partner_id: number; partner: string; status: string; pushed: number; mismatch: number; unmatched: number; cancelled: number; refused: number
  reasons: { code: string; count: number }[]; callbacks_ok: number; callbacks_failed: number; callbacks_pending: number }
interface Push { order_id: number; public_no: string; platform: string; brand: string; platform_order_no: string; shop_ref: string; platform_paid: number
  our_total: number; difference: number; amount_check: string; unmatched_lines: number; deducted: number; credited: number; revision: number; status: string; currency: string; created_at: string
  partner_id: number; partner: string; branch_id: number; store: string }
interface Line { seq: number; ref: string; code: string; name: string; qty: number; unit_price: number; matched: string; matched_at?: string; item_id: number; item: string }
interface Change { id: number; kind: string; occurred_at: string; created_at: string; outcome: string; reason: string; fee: number | null; paid: number | null; body: unknown }
interface Revision { id: number; revision: number; reason: string; created_at: string; total_from: number; total_to: number; fee_from: number; fee_to: number
  platform_paid: number; our_total: number; body: unknown }
interface Credit { ref: string; amount: number; reason: string; at: string }
interface Detail extends Push { commission_given: number | null; rider_status: string; cancel_reason: string; accept_mode: string; body: unknown; lines: Line[]; changes: Change[]
  revisions: Revision[]; credits: Credit[] }

const route = useRoute(), router = useRouter()
const HOURS = [1, 24, 168, 720]
const f = reactive({ hours: 24, partner_id: route.query.partner_id ? String(route.query.partner_id) : '', what: '' })
const sums = ref<Summary[]>([]), error = ref('')
const list = reactive<{ items: Push[]; more: boolean; page: number }>({ items: [], more: false, page: 1 })
async function load(more = false) {
  list.page = more ? list.page + 1 : 1
  try {
    const [s, l] = await Promise.all([more ? null : get<{ partners: Summary[] }>('/admin/open-api/pushes/summary' + qs({ hours: f.hours })),
      get<{ pushes: Push[]; more: boolean }>('/admin/open-api/pushes' + qs({ hours: f.hours, partner_id: Number(f.partner_id) || 0, what: f.what, page: list.page }))])
    if (s) sums.value = s.partners
    list.items = more ? [...list.items, ...l.pushes] : l.pushes
    list.more = l.more; error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
let stop = () => {}
onMounted(() => {
  stop = poll(() => (list.page === 1 ? load() : Promise.resolve()), 15)
  if (route.query.push) void openPush(Number(route.query.push))
})
onUnmounted(() => stop())
watch(() => [f.hours, f.partner_id, f.what], () => { void load() })
const okShare = (a: number, b: number) => a + b ? pct(a / (a + b)) : '—'
const reasonsText = (s: Summary) => s.reasons.map(r => `${r.code} × ${r.count}`).join('\n')

// ---- one pushed order ----
const one = ref<Detail | null>(null), dErr = ref('')
async function openPush(id: number) {
  dErr.value = ''
  try { one.value = (await get<{ push: Detail }>(`/admin/open-api/pushes/${id}`)).push } catch (e) { error.value = (e as Error).message }
}
function close() {
  one.value = null
  if (route.query.push) { const q = { ...route.query }; delete q.push; void router.replace({ query: q }) }
}
const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') close() }
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
const mTone: Record<string, string> = { code: 'ok', map: 'ok', name: 'ok', later: 'warn', none: 'bad' }
</script>

<template>
  <div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="row wrap opp-bar">
      <div class="tabs"><button v-for="h in HOURS" :key="h" :class="{ on: f.hours === h }" :data-hours="h" @click="f.hours = h">{{ t('ad.opp.h.' + h) }}</button></div>
      <select v-model="f.partner_id" style="width:160px" data-testid="opp-partner">
        <option value="">{{ t('ad.opp.all_partners') }}</option>
        <option v-for="s in sums" :key="s.partner_id" :value="String(s.partner_id)">{{ s.partner }}</option></select>
      <select v-model="f.what" style="width:140px" data-testid="opp-what">
        <option v-for="w in ['', 'mismatch', 'unmatched', 'cancelled']" :key="w" :value="w">{{ t('ad.opp.w.' + (w || 'all')) }}</option></select>
    </div>
    <div class="card flush">
      <table class="data" data-testid="opp-summary">
        <thead><tr><th>{{ t('ad.op.col.name') }}</th><th class="right">{{ t('ad.opp.pushed') }}</th><th class="right">{{ t('ad.opp.refused') }}</th>
          <th class="right">{{ t('ad.opp.w.mismatch') }}</th><th class="right">{{ t('ad.opp.w.unmatched') }}</th><th class="right">{{ t('ad.opp.w.cancelled') }}</th>
          <th class="right">{{ t('ad.op.col.callbacks') }}</th></tr></thead>
        <tbody>
          <tr v-for="s in sums" :key="s.partner_id" class="click" :data-partner="s.partner" @click="f.partner_id = String(s.partner_id)">
            <td><b>{{ s.partner }}</b> <span class="tag" :class="{ active: 'ok', paused: 'warn', disabled: 'bad' }[s.status]">{{ t('ad.op.st.' + s.status) }}</span></td>
            <td class="right num" data-testid="opp-pushed">{{ count(s.pushed) }}<div class="small muted">{{ okShare(s.pushed, s.refused) }}</div></td>
            <td class="right num" :title="reasonsText(s)">{{ count(s.refused) }}<div v-if="s.reasons.length" class="small muted mono">{{ s.reasons[0].code }}<template v-if="s.reasons.length > 1"> …</template></div></td>
            <td class="right num" :class="{ bad: s.mismatch }" data-testid="opp-mismatch">{{ count(s.mismatch) }}</td>
            <td class="right num" :class="{ warn: s.unmatched }">{{ count(s.unmatched) }}</td>
            <td class="right num">{{ count(s.cancelled) }}</td>
            <td class="right num">{{ okShare(s.callbacks_ok, s.callbacks_failed) }}
              <div class="small muted">{{ t('ad.opp.cb', { ok: s.callbacks_ok, f: s.callbacks_failed, w: s.callbacks_pending }) }}</div></td>
          </tr>
          <tr v-if="!sums.length"><td colspan="7" class="muted">{{ t('ad.op.none') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="card flush">
      <table class="data" data-testid="opp-list">
        <thead><tr><th>{{ t('ad.time') }}</th><th>{{ t('ad.op.col.no') }}</th><th>{{ t('ad.op.col.name') }}</th><th>{{ t('ad.op.col.store') }}</th>
          <th class="right">{{ t('ad.op.col.theirs') }}</th><th class="right">{{ t('ad.op.col.ours') }}</th><th>{{ t('ad.status') }}</th></tr></thead>
        <tbody>
          <tr v-for="p in list.items" :key="p.order_id" class="click" :data-no="p.platform_order_no" @click="openPush(p.order_id)">
            <td class="num">{{ fmtDateTime(p.created_at) }}</td>
            <td class="mono">{{ p.platform_order_no }}<div class="small muted">{{ p.public_no }}</div></td>
            <td>{{ p.partner }}<div class="small muted">{{ p.platform }} {{ p.shop_ref }}</div></td>
            <td>{{ p.store }}<span v-if="p.brand && p.brand !== p.store" class="small muted"> · {{ p.brand }}</span></td>
            <td class="right num">{{ money(p.platform_paid, p.currency) }}</td>
            <td class="right num">{{ money(p.our_total, p.currency) }}<div v-if="p.amount_check === 'mismatch'" class="small bad">{{ t('ad.opp.diff', { d: money(Math.abs(p.difference), p.currency) }) }}</div></td>
            <td><span class="tag">{{ t('oa.p.st.' + p.status) }}</span>
              <span v-if="p.unmatched_lines" class="tag warn">{{ t('ad.opp.unm', { n: p.unmatched_lines }) }}</span></td>
          </tr>
          <tr v-if="!list.items.length"><td colspan="7" class="muted">{{ t('ad.opp.none') }}</td></tr>
        </tbody>
      </table>
      <div v-if="list.more" class="row center"><button class="btn small" @click="load(true)">{{ t('ad.oa.w.d.more') }}</button></div>
    </div>
    <p class="small muted">{{ t('ad.opp.foot') }}</p>

    <template v-if="one">
      <div class="adm-mask" @click="close"></div>
      <aside class="adm-drawer opp-drawer" role="dialog" aria-modal="true" data-testid="opp-push">
        <div class="dh row"><b class="grow">{{ one.partner }} · <span class="mono">{{ one.platform_order_no }}</span></b>
          <router-link class="btn small" :to="{ path: '/admin/open-partners', query: { id: one.partner_id } }">{{ t('ad.op.nav') }}</router-link>
          <button class="btn small" @click="close">×</button></div>
        <div class="db">
          <div v-if="dErr" class="banner bad small">{{ dErr }}</div>
          <table class="data small">
            <tbody>
              <tr><td>{{ t('ad.op.col.store') }}</td><td>{{ one.store }}<span v-if="one.brand && one.brand !== one.store"> · {{ one.brand }}</span> · {{ one.platform }} {{ one.shop_ref }}</td></tr>
              <tr><td>{{ t('ad.opp.order') }}</td><td>{{ one.public_no }} · {{ t('oa.p.st.' + one.status) }} · {{ t('ad.op.accept.' + one.accept_mode) }}</td></tr>
              <tr><td>{{ t('ad.op.col.theirs') }}</td><td class="num">{{ money(one.platform_paid, one.currency) }}</td></tr>
              <tr><td>{{ t('ad.op.col.ours') }}</td><td class="num" data-testid="opp-ours">{{ money(one.our_total, one.currency) }}
                <span v-if="one.amount_check === 'mismatch'" class="tag bad">{{ t('ad.opp.diff', { d: money(Math.abs(one.difference), one.currency) }) }}</span>
                <span v-else class="tag ok">{{ t('oa.p.ok') }}</span></td></tr>
              <tr v-if="one.commission_given != null"><td>{{ t('ad.opp.commission') }}</td><td class="num">{{ money(one.commission_given, one.currency) }}</td></tr>
              <tr v-if="one.deducted"><td>{{ t('ad.opp.deducted') }}</td><td class="num">{{ money(one.deducted, one.currency) }}</td></tr>
              <tr v-if="one.credited"><td>{{ t('ad.opp.credited') }}</td><td class="num" data-testid="opp-credited">{{ money(one.credited, one.currency) }}</td></tr>
              <tr v-if="one.revision > 1"><td>{{ t('ad.opp.revision') }}</td><td class="num" data-testid="opp-revision">{{ one.revision }}</td></tr>
              <tr v-if="one.rider_status"><td>{{ t('oa.p.o.rider') }}</td><td>{{ t('oa.p.o.rider_st.' + one.rider_status) }}</td></tr>
              <tr v-if="one.cancel_reason"><td>{{ t('ad.opp.w.cancelled') }}</td><td>{{ one.cancel_reason }}</td></tr>
            </tbody>
          </table>
          <h3>{{ t('ad.opp.lines') }}</h3>
          <table class="data small" data-testid="opp-lines">
            <thead><tr><th>#</th><th>{{ t('ad.opp.l.theirs') }}</th><th class="right">{{ t('ad.opp.l.qty') }}</th><th class="right">{{ t('ad.opp.l.price') }}</th><th>{{ t('ad.opp.l.ours') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in one.lines" :key="l.seq" :data-matched="l.matched">
                <td>{{ l.seq }}</td>
                <td>{{ l.name }}<div class="mono muted">{{ l.ref || '—' }}<template v-if="l.code"> · {{ l.code }}</template></div></td>
                <td class="right num">{{ l.qty }}</td><td class="right num">{{ money(l.unit_price, one.currency) }}</td>
                <td><span class="tag" :class="mTone[l.matched]">{{ t('ad.opp.m.' + l.matched) }}</span> {{ l.item }}
                  <div v-if="l.matched_at" class="muted">{{ fmtDateTime(l.matched_at) }}</div></td>
              </tr>
            </tbody>
          </table>
          <h3>{{ t('ad.opp.body') }}</h3>
          <pre v-if="one.body" class="opp-pre" data-testid="opp-body">{{ JSON.stringify(one.body, null, 2) }}</pre>
          <p v-else class="muted small">{{ t('ad.opp.body_gone') }}</p>
          <!-- what the platform sent since to change its delivery (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6) -->
          <template v-if="one.changes?.length">
            <h3>{{ t('ad.opp.changes') }}</h3>
            <div v-for="c in one.changes" :key="c.id" class="opp-chg" :data-outcome="c.outcome" data-testid="opp-change">
              <div class="small"><span class="tag" :class="c.outcome === 'applied' ? 'ok' : ''">{{ t('ad.opp.chg.' + c.outcome) }}</span>
                {{ fmtDateTime(c.occurred_at) }}<template v-if="c.reason"> · {{ c.reason }}</template>
                <template v-if="c.fee != null"> · {{ t('ad.opp.chg.fee', { a: money(c.fee, one.currency) }) }}</template>
                <template v-if="c.paid != null"> · {{ t('ad.opp.chg.paid', { a: money(c.paid, one.currency) }) }}</template></div>
              <pre v-if="c.body" class="opp-pre">{{ JSON.stringify(c.body, null, 2) }}</pre>
              <p v-else class="muted small">{{ t('ad.opp.body_gone') }}</p>
            </div>
          </template>
          <!-- the platform's changes of the order itself, and what it added to what it owes the store (§7) -->
          <template v-if="one.revisions?.length">
            <h3>{{ t('ad.opp.revisions') }}</h3>
            <div v-for="v in one.revisions" :key="v.id" class="opp-chg" :data-revision="v.revision" data-testid="opp-revision-row">
              <div class="small"><span class="tag ok">{{ t('ad.opp.rev.n', { n: v.revision }) }}</span>
                {{ fmtDateTime(v.created_at) }} · {{ v.reason }} · {{ money(v.total_from, one.currency) }} → {{ money(v.total_to, one.currency) }}
                <template v-if="v.fee_from !== v.fee_to"> · {{ t('ad.opp.chg.fee', { a: money(v.fee_to, one.currency) }) }}</template>
                · {{ t('ad.opp.chg.paid', { a: money(v.platform_paid, one.currency) }) }}</div>
              <pre v-if="v.body" class="opp-pre">{{ JSON.stringify(v.body, null, 2) }}</pre>
              <p v-else class="muted small">{{ t('ad.opp.body_gone') }}</p>
            </div>
          </template>
          <template v-if="one.credits?.length">
            <h3>{{ t('ad.opp.credits') }}</h3>
            <table class="data small" data-testid="opp-credits">
              <tbody>
                <tr v-for="c in one.credits" :key="c.ref"><td>{{ fmtDateTime(c.at) }}</td><td class="mono">{{ c.ref }}</td><td>{{ c.reason }}</td>
                  <td class="right num">{{ money(c.amount, one.currency) }}</td></tr>
              </tbody>
            </table>
          </template>
          <p class="small muted">{{ t('ad.opp.logged') }}</p>
        </div>
      </aside>
    </template>
  </div>
</template>

<style scoped>
.opp-bar { gap: 8px; margin-bottom: 12px; align-items: center; }
td.bad, .small.bad { color: var(--bad); }
td.warn { color: #a86b00; }
.opp-drawer { width: 680px; }
.opp-drawer h3 { font-size: 14px; margin: 14px 0 6px; }
.opp-pre { background: #1f2328; color: #e8eaed; border-radius: 8px; padding: 10px 12px; font-size: 12px; white-space: pre-wrap; word-break: break-all; max-height: 360px; overflow: auto; margin: 0; }
.opp-chg { display: grid; gap: 6px; }
.opp-chg + .opp-chg { margin-top: 14px; }
.card.flush + .card.flush { margin-top: 12px; }
</style>
