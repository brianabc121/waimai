<script setup lang="ts">
// 库存 → 调拨 (docs/INVENTORY_DESIGN.md §12, 效果图 09): the transfers of
// this store both ways, the newest first; on the right the one picked:
// sent → taken in, each line what was sent and came, what it went out and
// came in at and what was lost on the way (to who may see costs; KC10), and
// what this store may do with it: take it in, call it back, transfer back
// what was taken in. There are no requests (要货单 was taken away
// 2026-12-13): the sending store writes the transfer. What came short comes
// with photos; when the sending store is to bear it, it agrees (认) or not
// (不认, why), and one it does not is for the head office to decide (G1,
// 2026-12-13). 全部门店 (§17) is a table of every store, each in its own
// money.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { blob, get, newKey, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { qtyText, stockError, type StockOverview } from '../../stock'
import { PERIODS } from '../../stockReport'
import { shortOf, statusText, statusTone, TRANSIT_DAYS, type StoreList, type TransferDoc, type TransferList, type TransferPrefill } from '../../stockTransfer'
import TransferForm from './TransferForm.vue'
import TransferReceive from './TransferReceive.vue'

// start: a transfer to begin from a template (a checklist item's, docs/INVENTORY_FORM_DESIGN.md §13.6)
const props = defineProps<{ base: string; cur: string; overview: StockOverview; manage: boolean; start?: TransferPrefill | null }>()
const emit = defineEmits<{ changed: []; taken: [] }>()

const list = ref<TransferList | null>(null)
const error = ref('')
const notice = ref('')
const open = ref(0)
const filter = ref<'all' | 'out' | 'in'>('all')
// the start is taken once: the page forgets it, so coming back to 调拨 does
// not open the same transfer again (review 5b80f72 F05b-4)
const form = ref<TransferPrefill | null>(props.start ?? null)
if (props.start) emit('taken')
watch(() => props.start, x => { if (x) { form.value = x; notice.value = ''; emit('taken') } })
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

const all = computed(() => [...(list.value?.docs ?? [])].sort((a, b) => b.created_at.localeCompare(a.created_at) || b.id - a.id))
const shown = computed(() => all.value.filter(d => filter.value === 'all' || d.mine === (filter.value === 'out')))
const n = (f: typeof filter.value) => all.value.filter(d => f === 'all' || d.mine === (f === 'out')).length
const doc = computed(() => all.value.find(d => d.id === open.value) ?? null)
const late = computed(() => (list.value?.docs ?? []).filter(d => d.status === 'sent' && d.days >= TRANSIT_DAYS))
const costs = computed(() => !!list.value?.can_cost)
const amt = (v: number | null | undefined) => v != null ? money(v, props.cur) : '—'
// on the way, an estimate: 约 ₱600.00
const est = (d: TransferDoc, v: number | null | undefined) => v != null && d.estimated ? t('kc.tf.about', { v: amt(v) }) : amt(v)
const sumAmt = (d: TransferDoc) => d.total != null ? ' · ' + est(d, d.total) : ''

// ---- what came short: photos, the sending store's word, the head office's (G1) ----
const pics = ref<Record<number, string>>({})
watch(doc, async d => {
  for (const id of d?.photos ?? []) {
    if (!pics.value[id]) try { pics.value[id] = await blob(`${props.base}/stock/photos/${id}`) } catch { /* gone */ }
  }
}, { immediate: true })
const asking = computed(() => (list.value?.docs ?? []).filter(d => d.mine && d.loss_state === 'asked'))
const lossText = (d: TransferDoc) => d.loss_state === 'asked' ? t('kc.tf.ls.asked', { store: d.from_name })
  : d.loss_state === 'agreed' ? t('kc.tf.ls.agreed', { store: d.from_name })
    : d.loss_state === 'disputed' ? t('kc.tf.ls.disputed', { store: d.from_name, note: d.loss_note ?? '' })
      : d.loss_state === 'decided' ? t('kc.tf.ls.decided', { store: d.loss_by === 'to' ? d.to_name : d.from_name }) : ''
const lossBy = (d: TransferDoc) => d.loss_state === 'decided' && d.loss_decided_at
  ? t('kc.tf.ls.by', { who: d.loss_decided_by ?? '', when: whenText(d.loss_decided_at) })
  : d.loss_answered_at ? t('kc.tf.ls.by', { who: d.loss_answered_by ?? '', when: whenText(d.loss_answered_at) }) : ''
const why = ref('')
const disputing = ref(false)
watch(open, () => { disputing.value = false; why.value = '' })
async function answer(d: TransferDoc, agree: boolean) {
  if (agree && !confirm(t('kc.tf.ls.agree_confirm', { no: d.no }))) return
  if (!agree && !why.value.trim()) { error.value = t('kc.tf.ls.why'); return }
  error.value = ''; notice.value = ''
  try {
    done(await post<TransferDoc>(`${props.base}/stock/transfers/${d.id}/loss`, { agree, note: agree ? '' : why.value.trim() },
      { 'Idempotency-Key': newKey() }), t('kc.tf.ls.answered', { no: d.no }))
  } catch (e) { error.value = stockError(e) }
}
async function decide(d: TransferDoc, by: 'from' | 'to') {
  if (!confirm(t('kc.tf.ls.decide_confirm', { store: by === 'to' ? d.to_name : d.from_name }))) return
  error.value = ''; notice.value = ''
  try {
    done(await post<TransferDoc>(`${props.base}/stock/transfers/${d.id}/loss-decide`, { by }, { 'Idempotency-Key': newKey() }),
      t('kc.tf.ls.decided_ok', { no: d.no }))
  } catch (e) { error.value = stockError(e) }
}

function done(d: TransferDoc, msg: string) {
  form.value = null; taking.value = null
  notice.value = msg
  open.value = d.id
  void load()
  emit('changed')
}
const sent = (d: TransferDoc) => done(d, t('kc.tf.sent_ok', { no: d.no, store: d.to_name }))
async function callBack(d: TransferDoc) {
  if (!confirm(t('kc.tf.back_confirm', { no: d.no }))) return
  error.value = ''; notice.value = ''
  try {
    done(await post<TransferDoc>(`${props.base}/stock/transfers/${d.id}/back`, {}), t('kc.tf.backed', { no: d.no }))
  } catch (e) { error.value = stockError(e) }
}
// what came goes back the other way, in the base unit
const reverse = (d: TransferDoc) => {
  form.value = { store: d.from_id,
    lines: d.lines.filter(l => (l.got ?? 0) > 0).map(l => ({ stock_item_id: l.stock_item_id, unit_qty: l.got! })) }
}

// ---- 全部门店 ----
const period = ref<(typeof PERIODS)[number]>('this_month')
const stores = ref<StoreList | null>(null)
async function loadStores() {
  try { stores.value = await get<StoreList>(`${props.base}/stock/stores?period=${period.value}`); error.value = '' } catch (e) { error.value = stockError(e) }
}
// each store in its own money
const amtOf = (v: number | null | undefined, cur?: string) => v != null ? money(v, cur || props.cur) : '—'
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
        <button class="btn primary" data-testid="transfer-new" @click="form = { lines: [] }; notice = ''">＋ {{ t('kc.tf.new') }}</button>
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
                  <td class="num" data-testid="store-worth">{{ amtOf(s.amount, s.currency) }}</td><td class="num">{{ amtOf(s.purchases, s.currency) }}</td>
                  <td class="num" data-testid="store-waste">{{ amtOf(s.waste, s.currency) }}</td><td class="num">{{ amtOf(s.sales, s.currency) }}</td><td class="num">{{ rate(s.cost_bp) }}</td>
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
      <div v-if="asking.length" class="banner warn small" data-testid="transfer-asking">⚠ {{ t('kc.tf.ls.wait', { n: asking.length }) }}</div>
      <div v-for="d in late" :key="'late' + d.id" class="banner warn small" data-testid="transfer-late">
        ⚠ {{ t('kc.tf.late', { no: d.no, n: d.days, from: d.from_name }) }}</div>
      <div class="cols">
        <div class="ox-panel docs">
          <div class="ox-chips">
            <button v-for="x in (['all', 'out', 'in'] as const)" :key="x" :class="{ on: filter === x }" :data-filter="x" @click="filter = x">
              {{ t('kc.tf.f.' + x) }} <span class="n">{{ n(x) }}</span></button>
          </div>
          <div v-if="!shown.length" class="muted small pad">{{ t('kc.tf.none') }}</div>
          <button v-for="d in shown" :key="d.id" class="drow" :class="{ on: open === d.id }" :data-doc="d.no" :data-status="d.status"
            data-testid="transfer-row" @click="open = d.id">
            <span class="grow"><b class="code">{{ d.no }}</b><br />
              <span class="small muted">{{ t('kc.tf.route', { from: d.from_name, to: d.to_name }) }}</span></span>
            <span class="small">{{ t('kc.tf.items_n', { n: d.lines.length }) }}{{ sumAmt(d) }}</span>
            <span class="pill" :class="statusTone(d)" data-testid="transfer-status">{{ statusText(d) }}</span>
          </button>
          <small class="muted pad">{{ t('kc.tf.sub') }}</small>
        </div>

        <div class="ox-panel one">
          <div v-if="!doc" class="muted">{{ t('kc.tf.pick') }}</div>
          <template v-else>
            <div class="row between">
              <h3 data-testid="transfer-title">{{ t('kc.tf.doc', { no: doc.no }) }}
                <span class="pill" :class="statusTone(doc)">{{ statusText(doc) }}</span></h3>
            </div>
            <div class="steps">
              <div class="step on"><b>{{ t('kc.tf.step.send') }}</b>
                <span class="small muted">{{ t('kc.tf.step.at', { when: whenText(doc.created_at), store: doc.from_name }) }} · {{ doc.by }}</span>
                <span v-if="doc.note" class="small">{{ doc.note }}</span></div>
              <div class="step" :class="{ on: doc.status === 'done' }"><b>{{ t('kc.tf.step.take') }}</b>
                <span v-if="doc.received_at" class="small muted">{{ t('kc.tf.step.at', { when: whenText(doc.received_at), store: doc.to_name }) }} · {{ doc.received_by }}</span></div>
            </div>
            <div class="tbl-wrap">
              <table class="ox-table" data-testid="transfer-lines">
                <thead><tr><th>{{ t('kc.tf.col.item') }}</th><th class="num">{{ t('kc.tf.col.sent') }}</th><th class="num">{{ t('kc.tf.col.got') }}</th>
                  <template v-if="costs"><th class="num">{{ t('kc.tf.col.out_amt') }}</th><th class="num">{{ t('kc.tf.col.in_amt') }}</th></template>
                  <th class="num">{{ t('kc.tf.col.loss') }}</th></tr></thead>
                <tbody>
                  <tr v-for="l in doc.lines" :key="l.id" :data-stock="l.name" :class="{ hl: shortOf(l) > 0 }">
                    <td>{{ l.name }}<span v-if="l.expires_on" class="small muted"> · {{ t('kc.tf.expires', { day: l.expires_on }) }}</span></td>
                    <td class="num">{{ qtyText(l.qty, l.unit) }}</td>
                    <td class="num" data-testid="transfer-line-got"><b v-if="l.got != null">{{ qtyText(l.got, l.unit) }}</b><span v-else class="muted">—</span></td>
                    <template v-if="costs"><td class="num" :class="{ muted: doc.estimated }">{{ est(doc, l.amount) }}</td><td class="num">{{ amt(l.got_amount) }}</td></template>
                    <td class="num" :class="{ bad: shortOf(l) > 0 }" data-testid="transfer-line-loss">{{ shortOf(l) > 0
                      ? qtyText(shortOf(l), l.unit) + (costs && l.amount != null && l.got_amount != null ? ' · ' + amt(l.amount - l.got_amount) : '') : '—' }}</td>
                  </tr>
                  <tr v-if="costs" class="sum">
                    <td>{{ t('kc.tf.total') }}</td><td></td><td></td><td class="num" data-testid="transfer-total">{{ est(doc, doc.total) }}</td>
                    <td class="num">{{ amt(doc.got_total) }}</td><td class="num" data-testid="transfer-loss-total">{{ amt(doc.loss_total) }}</td></tr>
                </tbody>
              </table>
            </div>
            <p v-if="costs && doc.estimated" class="small muted" data-testid="transfer-est">{{ t('kc.tf.est_hint') }}</p>
            <p v-if="doc.status === 'done' && doc.loss_total" class="small" data-testid="transfer-loss-by-text">
              {{ doc.loss_by === 'to' ? t('kc.tf.loss_to', { store: doc.to_name }) : t('kc.tf.loss_from', { store: doc.from_name }) }}</p>
            <div v-if="doc.photos?.length" class="pics" data-testid="transfer-pics"><span class="small muted">{{ t('kc.tf.photos') }}</span>
              <img v-for="id in doc.photos" :key="id" :src="pics[id]" alt="" /></div>
            <div v-if="doc.loss_state" class="loss" :class="doc.loss_state" data-testid="transfer-loss-state" :data-state="doc.loss_state">
              <span>{{ lossText(doc) }}<span v-if="lossBy(doc)" class="small muted"> · {{ lossBy(doc) }}</span></span>
              <span v-if="doc.loss_state === 'asked' && doc.mine && manage" class="row btns">
                <template v-if="!disputing">
                  <button class="btn small primary" data-act="loss-agree" @click="answer(doc, true)">{{ t('kc.tf.ls.agree') }}</button>
                  <button class="btn small" data-act="loss-dispute" @click="disputing = true">{{ t('kc.tf.ls.dispute') }}</button>
                </template>
                <template v-else>
                  <input v-model="why" maxlength="200" :placeholder="t('kc.tf.ls.why')" :aria-label="t('kc.tf.ls.why')" data-testid="transfer-loss-why" />
                  <button class="btn small primary" data-act="loss-dispute-send" @click="answer(doc, false)">{{ t('kc.tf.ls.send') }}</button>
                  <button class="btn small" @click="disputing = false">{{ t('cancel') }}</button>
                </template>
              </span>
              <span v-if="doc.loss_state === 'disputed' && list.can_decide" class="row btns">
                <button class="btn small" data-act="decide-from" @click="decide(doc, 'from')">{{ t('kc.tf.ls.decide_by', { store: doc.from_name }) }}</button>
                <button class="btn small" data-act="decide-to" @click="decide(doc, 'to')">{{ t('kc.tf.ls.decide_by', { store: doc.to_name }) }}</button>
              </span>
            </div>
            <div class="row between acts">
              <small v-if="doc.status === 'done'" class="muted">🔒 {{ t('kc.tf.locked') }}</small><span v-else></span>
              <span class="row btns">
                <template v-if="doc.status === 'sent'">
                  <button v-if="!doc.mine" class="btn primary" data-act="receive" @click="taking = doc; notice = ''">{{ t('kc.tf.receive') }}</button>
                  <button v-if="doc.mine && manage" class="btn" data-act="back" @click="callBack(doc)">{{ t('kc.tf.back') }}</button>
                </template>
                <button v-if="doc.status === 'done' && !doc.mine && manage" class="btn" data-act="reverse"
                  @click="reverse(doc)">{{ t('kc.tf.reverse') }}</button>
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
.pics { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; margin-top: 8px; }
.pics img { width: 72px; height: 72px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); }
.loss { display: flex; justify-content: space-between; gap: 8px; flex-wrap: wrap; align-items: center; margin-top: 8px; padding: 8px 10px;
  border-radius: 8px; background: #f6efe3; }
.loss.asked, .loss.disputed { background: #fff4e0; color: #7a4a00; }
.loss input { min-width: 180px; }
@media (max-width: 860px) { .cols { grid-template-columns: 1fr; } }
</style>
