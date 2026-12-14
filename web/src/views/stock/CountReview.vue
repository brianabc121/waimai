<script setup lang="ts">
// 后台盘点单 (docs/INVENTORY_DESIGN.md §10, 效果图 06 右): every line against
// the book of the moment it was written (plus what orders not made yet held
// then), its difference and its worth; the lines past the store's line are
// red and may be counted again by someone else; taking it makes the book
// what was counted (KC9). Counting while open (27.18): less what wastes
// waiting to be approved held then, of what orders held what was being made,
// each place of a stock item kept in several, a line written with no network.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { locale, money, t, whenText } from '../../i18n'
import { pctText, qtyText, signedQty, stockError, type CountPerson, type StockCount, type StockCountLine, typedText } from '../../stock'
import '../../stockCountLive'

const props = defineProps<{ base: string; id: number; cur: string; people: CountPerson[] }>()
const emit = defineEmits<{ close: []; done: [StockCount, string]; count: [] }>()

const c = ref<StockCount | null>(null)
const error = ref('')
const busy = ref(false)
const pick = ref<number[]>([])
const who = ref(0)
const url = computed(() => `${props.base}/stock/counts/${props.id}`)
async function load() {
  try {
    c.value = await get<StockCount>(url.value)
    // the lines past the line, and those another count took first (KC9),
    // are ticked to be counted again
    pick.value = c.value.lines.filter(l => l.over || l.overtaken).map(l => l.stock_item_id)
    error.value = ''
  } catch (e) { error.value = stockError(e) }
}
onMounted(load)

const waiting = computed(() => c.value?.status === 'submitted' && c.value.can_check)
const hm = (s?: string) => s ? new Date(s).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : ''
const pending = computed(() => (c.value?.lines ?? []).filter(l => l.pending))
const waitingAny = computed(() => (c.value?.lines ?? []).some(l => l.waiting))
const day = (s?: string) => s ? new Date(s).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
const partsText = (l: StockCountLine) => (l.parts ?? []).map(p => p.place + ' ' + (p.qty == null ? '—' : typedText(p.typed) || qtyText(p.qty, l.unit))).join(' + ')
const over = computed(() => (c.value?.lines ?? []).filter(l => l.over).length)
// the count as Excel, as this page shows it
const exportHref = computed(() => `/api/v1${url.value}?format=xlsx&lang=${locale.value}`)

async function act(what: 'post' | 'void') {
  if (!c.value) return
  if (what === 'post' && !confirm(t('kc.ct.v.post_confirm', { no: c.value.no }))) return
  if (what === 'void' && !confirm(t('kc.ct.r.drop_confirm', { no: c.value.no }))) return
  busy.value = true
  try {
    const v = await post<StockCount>(`${url.value}/${what}`, {})
    emit('done', v, what === 'post' ? t('kc.ct.v.posted', { no: v.no }) : t('kc.ct.r.dropped', { no: v.no }))
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
async function recount() {
  if (!c.value || !pick.value.length) return
  busy.value = true
  try {
    const v = await post<StockCount>(`${url.value}/recount`, { item_ids: pick.value, user_id: who.value || null })
    emit('done', v, t('kc.ct.v.asked', { n: pick.value.length }))
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center review" data-testid="count-review" :data-status="c?.status">
      <div class="sheet-head row between">
        <h2 v-if="c">{{ t('kc.ct.v.title', { no: c.no, name: c.name }) }}
          <span class="ox-pill" :class="c.status === 'submitted' ? 'warn' : c.status === 'posted' ? 'ok' : 'bad'">{{ t('kc.ct.status.' + c.status) }}</span></h2>
        <span v-if="c" class="small muted">{{ c.by }} · {{ whenText(c.created_at) }} · {{ c.blind ? t('kc.ct.blind') : t('kc.ct.not_blind') }}</span>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad small" data-testid="count-error">{{ error }}</div>
        <div v-if="c && c.status === 'counting'" class="banner warn small">{{ t('kc.ct.v.counting') }}
          <button v-if="!c.blind || !c.can_check" class="btn small" @click="emit('count')">{{ t('kc.ct.continue') }}</button></div>
        <div v-if="c" class="ox-scroll">
          <table class="data" data-testid="count-lines">
            <thead><tr><th v-if="waiting"></th><th>{{ t('kc.col.name') }}</th><th>{{ t('kc.ct.v.time') }}</th>
              <th class="right">{{ t('kc.ct.v.book') }}</th><th class="right">{{ t('kc.ct.v.pending') }}</th>
              <th class="right">{{ t('kc.lv.v.waiting') }}</th>
              <th class="right">{{ t('kc.ct.v.qty') }}</th><th class="right">{{ t('kc.ct.v.diff') }}</th>
              <th v-if="c.loss != null" class="right">{{ t('kc.ct.v.amount') }}</th><th class="right">{{ t('kc.ct.v.pct') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in c.lines" :key="l.stock_item_id" :class="{ over: l.over }" :data-stock="l.name" :data-over="l.over ? 1 : 0">
                <td v-if="waiting"><input v-if="l.qty != null" v-model="pick" type="checkbox" :value="l.stock_item_id" :aria-label="l.name" /></td>
                <td><b>{{ l.name }}</b><div v-if="l.counted_by" class="small muted">{{ t('kc.ct.v.by', { name: l.counted_by }) }}</div>
                  <div v-if="l.overtaken" class="small taken" data-testid="line-overtaken">⚠ {{ t('kc.ct.v.overtaken', { no: l.overtaken }) }}</div>
                  <div v-if="l.parts?.length" class="small muted" data-testid="line-parts">{{ t('kc.lv.v.parts') }}：{{ partsText(l) }}</div>
                  <div v-if="l.written_at" class="small muted" data-testid="line-offline">📵 {{ t(l.late ? 'kc.lv.late' : 'kc.lv.offline', { at: day(l.written_at) }) }}</div></td>
                <td :data-label="t('kc.ct.v.time')">{{ hm(l.counted_at) }}</td>
                <td class="right" :data-label="t('kc.ct.v.book')" data-testid="line-book">{{ l.book != null && l.qty != null ? qtyText(l.book, l.unit) : '' }}</td>
                <td class="right blue" :data-label="t('kc.ct.v.pending')" data-testid="line-pending">{{ l.pending ? '+ ' + qtyText(l.pending, l.unit) : '—' }}
                  <div v-if="l.making" class="small muted">{{ t('kc.lv.v.making', { q: qtyText(l.making, l.unit) }) }}</div></td>
                <td class="right" :class="{ red: !!l.waiting }" :data-label="t('kc.lv.v.waiting')" data-testid="line-waiting">{{ l.waiting ? '− ' + qtyText(l.waiting, l.unit) : '—' }}</td>
                <td class="right" :data-label="t('kc.ct.v.qty')" data-testid="line-qty">
                  <template v-if="l.qty != null"><b>{{ typedText(l.typed) || qtyText(l.qty, l.unit) }}</b>
                    <div v-if="l.first_qty != null" class="small muted">{{ t('kc.ct.v.first', { q: qtyText(l.first_qty, l.unit) }) }}</div></template>
                  <span v-else class="small muted">{{ t('kc.ct.v.not_counted') }}</span></td>
                <td class="right" :class="{ red: (l.diff ?? 0) < 0, green: (l.diff ?? 0) > 0 }" :data-label="t('kc.ct.v.diff')" data-testid="line-diff">
                  <b v-if="l.diff != null">{{ l.diff ? signedQty(l.diff, l.unit) : '0' }}</b></td>
                <td v-if="c.loss != null" class="right ox-money" :data-label="t('kc.ct.v.amount')" data-testid="line-amount">{{ l.amount != null ? money(l.amount, cur) : '' }}</td>
                <td class="right" :data-label="t('kc.ct.v.pct')">
                  <span v-if="l.over" class="ox-pill bad">{{ l.pct != null ? pctText(l.pct) + ' ' : '' }}{{ t('kc.ct.v.over') }}</span>
                  <span v-else-if="l.pct">{{ pctText(l.pct) }}</span></td>
              </tr>
            </tbody>
            <tfoot v-if="c.loss != null && c.status !== 'counting'"><tr class="total">
              <td :colspan="waiting ? 8 : 7">{{ t('kc.ct.v.total') }}</td>
              <td class="right ox-money" data-testid="count-total"><b>{{ money(c.loss ?? 0, cur) }} / +{{ money(c.gain ?? 0, cur) }}</b></td><td></td></tr></tfoot>
          </table>
        </div>
        <div class="notes">
          <div v-if="over && c?.limits" class="banner warn small" data-testid="count-over">⚠ {{ t('kc.ct.v.over_note', { n: over, amount: money(c.limits.amount, cur), pct: c.limits.pct }) }}</div>
          <div v-if="c?.overtaken" class="banner warn small" data-testid="count-overtaken">⚠ {{ t('kc.ct.v.overtaken_note', { n: c.overtaken }) }}</div>
          <div v-if="pending.length" class="banner small info">ⓘ {{ t('kc.ct.v.live_note') }}</div>
          <div v-if="waitingAny" class="banner small info" data-testid="count-waiting-note">ⓘ {{ t('kc.lv.v.note') }}</div>
        </div>
      </div>
      <div class="sheet-foot row foot">
        <span class="small muted grow">{{ waiting ? t('kc.ct.v.foot') : '' }}</span>
        <a v-if="c" class="btn" :href="exportHref" data-testid="count-export">⬇ {{ t('kc.rp.export') }}</a>
        <button class="btn" @click="emit('close')">{{ t('close') }}</button>
        <template v-if="waiting">
          <button class="btn danger" :disabled="busy" data-testid="count-void" @click="act('void')">{{ t('kc.ct.v.void') }}</button>
          <select v-if="pick.length" v-model="who" :aria-label="t('kc.ct.v.recount_who')" data-testid="count-recount-who">
            <option :value="0">{{ t('kc.ct.v.recount_who') }}：{{ t('kc.ct.v.anyone') }}</option>
            <option v-for="p in people" :key="p.id" :value="p.id">{{ p.name }}</option></select>
          <button class="btn" :disabled="busy || !pick.length" data-testid="count-recount" @click="recount">{{ t('kc.ct.v.recount', { n: pick.length }) }}</button>
          <button class="btn primary" :disabled="busy" data-testid="count-post" @click="act('post')">{{ t('kc.ct.v.post') }}</button>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.review { max-width: 1100px; width: calc(100% - 28px); max-height: 92vh; }
.review h2 { margin: 0; font-size: 18px; }
.review .ox-pill { margin-left: 6px; font-size: 12px; vertical-align: middle; }
tr.over td { background: #fdecea; }
.taken { color: #a15c00; }
.red { color: var(--brand); }
.green { color: #1e7b3c; }
.blue { color: #2a5ea8; }
tr.total td { background: #f6ecd9; font-weight: 600; }
.notes { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 10px; }
.info { background: #eef4fc; color: #2a5ea8; }
.foot { gap: 8px; flex-wrap: wrap; align-items: center; }
.foot select { width: auto; max-width: 240px; }
</style>
