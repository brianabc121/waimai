<script setup lang="ts">
// 库存 → 调拨 (docs/INVENTORY_DESIGN.md §12, 效果图 09): the transfers and
// requests of this store both ways, the newest first; on the right the one
// picked: asked → sent → taken in, each line what was asked, sent and came,
// what it went out and came in at and what was lost on the way (to who may
// see costs; KC10), and what this store may do with it: take it in, call it
// back, send for a request or say no, withdraw its own request, transfer
// back what was taken in. 全部门店 (§17) is a table of every store.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { get, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { qtyText, stockError, type StockOverview } from '../../stock'
import { PERIODS } from '../../stockReport'
import { shortOf, statusText, statusTone, TRANSIT_DAYS, type StoreList, type TransferDoc, type TransferList, type TransferPrefill } from '../../stockTransfer'
import TransferForm from './TransferForm.vue'
import TransferReceive from './TransferReceive.vue'

// start: a request or transfer to begin from a template (a checklist item's, docs/INVENTORY_FORM_DESIGN.md §13.6)
const props = defineProps<{ base: string; cur: string; overview: StockOverview; manage: boolean; start?: TransferPrefill | null }>()
const emit = defineEmits<{ changed: [] }>()

const list = ref<TransferList | null>(null)
const error = ref('')
const notice = ref('')
const open = ref(0)
const filter = ref<'all' | 'out' | 'in' | 'req'>('all')
const form = ref<TransferPrefill | null>(props.start ?? null)
watch(() => props.start, x => { if (x) { form.value = x; notice.value = '' } })
const taking = ref<TransferDoc | null>(null)
const view = ref<'docs' | 'stores'>('docs')
// the head office's "库存" opens on every store (docs/CHAIN_DESIGN.md §5.3)
const route = useRoute()
async function load() {
  try {
    list.value = await get<TransferList>(`${props.base}/stock/transfers`); error.value = ''
    if (!open.value && all.value.length) open.value = all.value[0].id
  } catch (e) { error.value = stockError(e) }
}
onMounted(() => { void load(); if (route.query.view === 'stores') showStores() })

const all = computed(() => [...(list.value?.docs ?? []), ...(list.value?.requests ?? [])]
  .sort((a, b) => b.created_at.localeCompare(a.created_at) || b.id - a.id))
const shown = computed(() => all.value.filter(d => filter.value === 'all' || (filter.value === 'req' ? d.kind === 'request'
  : d.kind === 'transfer' && d.mine === (filter.value === 'out'))))
const n = (f: typeof filter.value) => all.value.filter(d => f === 'all' || (f === 'req' ? d.kind === 'request'
  : d.kind === 'transfer' && d.mine === (f === 'out'))).length
const doc = computed(() => all.value.find(d => d.id === open.value) ?? null)
const late = computed(() => (list.value?.docs ?? []).filter(d => d.status === 'sent' && d.days >= TRANSIT_DAYS))
const costs = computed(() => !!list.value?.can_cost)
const amt = (v: number | null | undefined) => v != null ? money(v, props.cur) : '—'
const sumAmt = (d: TransferDoc) => d.total != null ? ' · ' + money(d.total, props.cur) : ''
// a request's lines: what was asked for, in the unit asked
const wantText = (l: TransferDoc['lines'][number]) => l.unit_id ? `${l.unit_qty / 1000} ${l.unit_name}` : qtyText(l.qty, l.unit)

function done(d: TransferDoc, msg: string) {
  form.value = null; taking.value = null
  notice.value = msg
  open.value = d.id
  void load()
  emit('changed')
}
const sent = (d: TransferDoc) => done(d, d.kind === 'request' ? t('kc.tf.asked_ok', { no: d.no, store: d.from_name })
  : t('kc.tf.sent_ok', { no: d.no, store: d.to_name }))
async function act(d: TransferDoc, what: 'back' | 'withdraw' | 'no') {
  let note = ''
  if (what === 'back' && !confirm(t('kc.tf.back_confirm', { no: d.no }))) return
  if (what === 'withdraw' && !confirm(t('kc.tf.withdraw_confirm', { no: d.no }))) return
  if (what === 'no') {
    const v = prompt(t('kc.tf.say_no_why'))
    if (v == null || !v.trim()) return
    note = v.trim()
  }
  error.value = ''; notice.value = ''
  try {
    const v = what === 'back' ? await post<TransferDoc>(`${props.base}/stock/transfers/${d.id}/back`, {})
      : await post<TransferDoc>(`${props.base}/stock/requests/${d.id}/close`, { note })
    done(v, what === 'back' ? t('kc.tf.backed', { no: d.no }) : t('kc.tf.closed_ok', { no: d.no }))
  } catch (e) { error.value = stockError(e) }
}
const sendFor = (d: TransferDoc) => {
  form.value = { kind: 'transfer', store: d.to_id, request_id: d.id,
    lines: d.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id, unit_qty: l.unit_qty })) }
}
// what came goes back the other way, in the base unit
const reverse = (d: TransferDoc) => {
  form.value = { kind: 'transfer', store: d.from_id,
    lines: d.lines.filter(l => (l.got ?? 0) > 0).map(l => ({ stock_item_id: l.stock_item_id, unit_qty: l.got! })) }
}

// ---- 全部门店 ----
const period = ref<(typeof PERIODS)[number]>('this_month')
const stores = ref<StoreList | null>(null)
async function loadStores() {
  try { stores.value = await get<StoreList>(`${props.base}/stock/stores?period=${period.value}`); error.value = '' } catch (e) { error.value = stockError(e) }
}
const rate = (bp: number | null) => bp == null ? '—' : (bp / 100).toFixed(1) + '%'
function showStores() { view.value = 'stores'; void loadStores() }
defineExpose({ load })
</script>

<template>
  <div class="stack" data-testid="transfer-panel">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="transfer-notice">{{ notice }}</div>
    <div class="row between bar">
      <nav class="ox-chips">
        <button :class="{ on: view === 'docs' }" data-view="docs" @click="view = 'docs'">{{ t('kc.n.transfer') }}</button>
        <button :class="{ on: view === 'stores' }" data-view="stores" data-testid="transfer-stores" @click="showStores">{{ t('kc.tf.stores') }}</button>
      </nav>
      <span v-if="manage && list?.stores.length && view === 'docs'" class="row btns">
        <button class="btn" data-testid="transfer-ask" @click="form = { kind: 'request', lines: [] }; notice = ''">{{ t('kc.tf.ask') }}</button>
        <button class="btn primary" data-testid="transfer-new" @click="form = { kind: 'transfer', lines: [] }; notice = ''">＋ {{ t('kc.tf.new') }}</button>
      </span>
    </div>

    <template v-if="view === 'stores'">
      <div class="ox-panel" data-testid="transfer-store-table">
        <div class="row between"><b>{{ t('kc.st2.title') }}</b>
          <select v-model="period" data-testid="stores-period" @change="loadStores"><option v-for="p in PERIODS" :key="p" :value="p">{{ t('kc.rp.p.' + p) }}</option></select></div>
        <div v-if="stores" class="tbl-wrap">
          <table class="ox-table">
            <thead><tr><th>{{ t('kc.st2.col.store') }}</th><th class="num">{{ t('kc.st2.col.worth') }}</th><th class="num">{{ t('kc.st2.col.buy') }}</th>
              <th class="num">{{ t('kc.st2.col.waste') }}</th><th class="num">{{ t('kc.st2.col.sales') }}</th><th class="num">{{ t('kc.st2.col.rate') }}</th>
              <th class="num">{{ t('kc.st2.col.low') }}</th><th class="num">{{ t('kc.st2.col.out') }}</th><th class="num">{{ t('kc.st2.col.transit') }}</th></tr></thead>
            <tbody>
              <tr v-for="s in stores.stores" :key="s.id" :data-store="s.name" data-testid="store-row">
                <td><b>{{ s.name }}</b> <span v-if="s.here" class="pill info">{{ t('kc.st2.here') }}</span></td>
                <template v-if="s.enabled">
                  <td class="num" data-testid="store-worth">{{ amt(s.amount) }}</td><td class="num">{{ amt(s.purchases) }}</td>
                  <td class="num" data-testid="store-waste">{{ amt(s.waste) }}</td><td class="num">{{ amt(s.sales) }}</td><td class="num">{{ rate(s.cost_bp) }}</td>
                  <td class="num">{{ s.counts.low ?? 0 }}</td><td class="num">{{ s.counts.out ?? 0 }}</td><td class="num">{{ s.transit_in }} / {{ s.transit_out }}</td>
                </template>
                <td v-else colspan="8" class="muted">{{ t('kc.st2.off') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <small class="muted">{{ t('kc.st2.hint') }}</small>
      </div>
    </template>

    <template v-else-if="list">
      <div v-if="!list.stores.length" class="ox-panel muted" data-testid="transfer-alone">{{ t('kc.tf.no_stores') }}</div>
      <div v-for="d in late" :key="'late' + d.id" class="banner warn small" data-testid="transfer-late">
        ⚠ {{ t('kc.tf.late', { no: d.no, n: d.days, from: d.from_name }) }}</div>
      <div class="cols">
        <div class="ox-panel docs">
          <div class="ox-chips">
            <button v-for="x in (['all', 'out', 'in', 'req'] as const)" :key="x" :class="{ on: filter === x }" :data-filter="x" @click="filter = x">
              {{ t('kc.tf.f.' + x) }} <span class="n">{{ n(x) }}</span></button>
          </div>
          <div v-if="!shown.length" class="muted small pad">{{ t('kc.tf.none') }}</div>
          <button v-for="d in shown" :key="d.id" class="drow" :class="{ on: open === d.id }" :data-doc="d.no" :data-status="d.status"
            data-testid="transfer-row" @click="open = d.id">
            <span class="grow"><b class="code">{{ d.no }}</b><br />
              <span class="small muted">{{ d.kind === 'request' ? t('kc.tf.ask_route', { from: d.from_name, to: d.to_name }) : t('kc.tf.route', { from: d.from_name, to: d.to_name }) }}</span></span>
            <span class="small">{{ t('kc.tf.items_n', { n: d.lines.length }) }}{{ sumAmt(d) }}</span>
            <span class="pill" :class="statusTone(d)" data-testid="transfer-status">{{ statusText(d) }}</span>
          </button>
          <small class="muted pad">{{ t('kc.tf.sub') }}</small>
        </div>

        <div class="ox-panel one">
          <div v-if="!doc" class="muted">{{ t('kc.tf.pick') }}</div>
          <template v-else>
            <div class="row between">
              <h3 data-testid="transfer-title">{{ doc.kind === 'request' ? t('kc.tf.req_doc', { no: doc.no }) : t('kc.tf.doc', { no: doc.no }) }}
                <span class="pill" :class="statusTone(doc)">{{ statusText(doc) }}</span></h3>
              <span class="small muted">
                <template v-if="doc.request_no">{{ t('kc.tf.from_req', { no: doc.request_no }) }}</template>
                <template v-else-if="doc.transfer_no">{{ t('kc.tf.sent_as', { no: doc.transfer_no }) }}</template></span>
            </div>
            <div class="steps">
              <div v-if="doc.kind === 'request'" class="step on"><b>{{ t('kc.tf.step.ask') }}</b>
                <span class="small muted">{{ t('kc.tf.step.at', { when: whenText(doc.created_at), store: doc.to_name }) }} · {{ doc.by }}</span>
                <span v-if="doc.note" class="small">{{ doc.note }}</span></div>
              <div class="step" :class="{ on: doc.kind === 'transfer' || doc.status === 'done' }"><b>{{ t('kc.tf.step.send') }}</b>
                <span v-if="doc.kind === 'transfer'" class="small muted">{{ t('kc.tf.step.at', { when: whenText(doc.created_at), store: doc.from_name }) }} · {{ doc.by }}</span>
                <span v-if="doc.kind === 'transfer' && doc.note" class="small">{{ doc.note }}</span>
                <span v-if="doc.reject_note" class="small bad" data-testid="transfer-reject-note">{{ t('kc.tf.reject_note', { note: doc.reject_note }) }}</span></div>
              <div v-if="doc.kind === 'transfer'" class="step" :class="{ on: doc.status === 'done' }"><b>{{ t('kc.tf.step.take') }}</b>
                <span v-if="doc.received_at" class="small muted">{{ t('kc.tf.step.at', { when: whenText(doc.received_at), store: doc.to_name }) }} · {{ doc.received_by }}</span></div>
            </div>
            <div class="tbl-wrap">
              <table class="ox-table" data-testid="transfer-lines">
                <thead><tr><th>{{ t('kc.tf.col.item') }}</th>
                  <template v-if="doc.kind === 'request'"><th class="num">{{ t('kc.tf.col.want') }}</th></template>
                  <template v-else><th class="num">{{ t('kc.tf.col.sent') }}</th><th class="num">{{ t('kc.tf.col.got') }}</th>
                    <template v-if="costs"><th class="num">{{ t('kc.tf.col.out_amt') }}</th><th class="num">{{ t('kc.tf.col.in_amt') }}</th></template>
                    <th class="num">{{ t('kc.tf.col.loss') }}</th></template></tr></thead>
                <tbody>
                  <tr v-for="l in doc.lines" :key="l.id" :data-stock="l.name" :class="{ hl: shortOf(l) > 0 }">
                    <td>{{ l.name }}<span v-if="l.expires_on" class="small muted"> · {{ t('kc.tf.expires', { day: l.expires_on }) }}</span></td>
                    <template v-if="doc.kind === 'request'"><td class="num">{{ wantText(l) }}</td></template>
                    <template v-else>
                      <td class="num">{{ qtyText(l.qty, l.unit) }}</td>
                      <td class="num" data-testid="transfer-line-got"><b v-if="l.got != null">{{ qtyText(l.got, l.unit) }}</b><span v-else class="muted">—</span></td>
                      <template v-if="costs"><td class="num">{{ amt(l.amount) }}</td><td class="num">{{ amt(l.got_amount) }}</td></template>
                      <td class="num" :class="{ bad: shortOf(l) > 0 }" data-testid="transfer-line-loss">{{ shortOf(l) > 0
                        ? qtyText(shortOf(l), l.unit) + (costs && l.amount != null && l.got_amount != null ? ' · ' + amt(l.amount - l.got_amount) : '') : '—' }}</td>
                    </template>
                  </tr>
                  <tr v-if="doc.kind === 'transfer' && costs" class="sum">
                    <td>{{ t('kc.tf.total') }}</td><td></td><td></td><td class="num" data-testid="transfer-total">{{ amt(doc.total) }}</td>
                    <td class="num">{{ amt(doc.got_total) }}</td><td class="num" data-testid="transfer-loss-total">{{ amt(doc.loss_total) }}</td></tr>
                </tbody>
              </table>
            </div>
            <p v-if="doc.status === 'done' && doc.loss_total" class="small" data-testid="transfer-loss-by-text">
              {{ doc.loss_by === 'to' ? t('kc.tf.loss_to', { store: doc.to_name }) : t('kc.tf.loss_from', { store: doc.from_name }) }}</p>
            <div class="row between acts">
              <small v-if="doc.kind === 'transfer' && doc.status === 'done'" class="muted">🔒 {{ t('kc.tf.locked') }}</small><span v-else></span>
              <span class="row btns">
                <template v-if="doc.kind === 'transfer' && doc.status === 'sent'">
                  <button v-if="!doc.mine" class="btn primary" data-act="receive" @click="taking = doc; notice = ''">{{ t('kc.tf.receive') }}</button>
                  <button v-if="doc.mine && manage" class="btn" data-act="back" @click="act(doc, 'back')">{{ t('kc.tf.back') }}</button>
                </template>
                <button v-if="doc.kind === 'transfer' && doc.status === 'done' && !doc.mine && manage" class="btn" data-act="reverse"
                  @click="reverse(doc)">{{ t('kc.tf.reverse') }}</button>
                <template v-if="doc.kind === 'request' && doc.status === 'sent' && manage">
                  <button v-if="doc.mine" class="btn" data-act="withdraw" @click="act(doc, 'withdraw')">{{ t('kc.tf.withdraw') }}</button>
                  <template v-else>
                    <button class="btn" data-act="say-no" @click="act(doc, 'no')">{{ t('kc.tf.say_no') }}</button>
                    <button class="btn primary" data-act="send-for" @click="sendFor(doc)">{{ t('kc.tf.send_for') }}</button></template>
                </template>
              </span>
            </div>
          </template>
        </div>
      </div>
    </template>
    <TransferForm v-if="form && list" :base="base" :cur="cur" :overview="overview" :stores="list.stores" :prefill="form" :can-new="manage"
      @close="form = null" @done="sent" @reload="emit('changed')" />
    <TransferReceive v-if="taking" :base="base" :doc="taking" @close="taking = null" @done="d => done(d, t('kc.tf.taken_ok', { no: d.no }))" />
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 12px; }
.btns { gap: 8px; align-items: center; }
.cols { display: grid; grid-template-columns: minmax(280px, 2fr) minmax(0, 3fr); gap: 12px; align-items: start; }
.docs { display: grid; gap: 4px; }
.one { text-align: start; }
.drow { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; gap: 8px; align-items: center; text-align: left; background: none;
  border: 0; border-top: 1px solid var(--line); padding: 8px 6px; cursor: pointer; color: inherit; font: inherit; }
.drow.on { background: #fdf3e3; }
.pad { padding: 6px; }
.code { font-family: ui-monospace, monospace; font-size: 12.5px; }
.pill { font-size: 12px; padding: 1px 8px; border-radius: 999px; white-space: nowrap; background: #eee; color: #555; }
.pill.ok { background: #e8f5ec; color: #1e7b3c; }
.pill.info { background: #e8f0fd; color: #1f4fa8; }
.pill.warn { background: #fff4e0; color: #9a5b00; }
.pill.bad { background: #fdecea; color: #b3261e; }
.steps { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; margin: 10px 0; }
.step { display: grid; gap: 2px; padding-left: 12px; border-left: 3px solid var(--line); }
.step.on { border-left-color: #1e7b3c; }
.tbl-wrap { overflow-x: auto; }
.tbl-wrap table { width: 100%; }
.num { text-align: right; white-space: nowrap; }
.bad { color: #b3261e; }
tr.hl td { background: #fff8ea; }
tr.sum td { font-weight: 600; background: #f6efe3; }
.acts { margin-top: 10px; gap: 8px; flex-wrap: wrap; }
.bar { gap: 8px; flex-wrap: wrap; }
.banner.warn { background: #fff4e0; color: #7a4a00; }
@media (max-width: 860px) { .cols { grid-template-columns: 1fr; } }
</style>
