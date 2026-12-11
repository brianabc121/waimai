<script setup lang="ts">
// A purchase order DH- (docs/INVENTORY_DESIGN.md §9.2): a draft is written
// and saved, then its text, in the supplier's language, is copied to
// WhatsApp / WeChat / LINE and the order marked sent: from then on what has
// not come counts as on the way. Goods come in against it (收货) until all
// came or what is left is not wanted any more (关闭). The system never
// reaches the supplier itself.
import { computed, reactive, ref, watch } from 'vue'
import { get, post, put } from '../../api'
import { locale, money, t, toMinor, whenText } from '../../i18n'
import { qtyNum, stockError, toMilli, type StockDoc, type StockOverview } from '../../stock'
import { dayText, LANG_CHOICES, leftOf, orderPill, supplierName, type Supplier } from '../../stockBuy'

const props = defineProps<{ base: string; cur: string; overview: StockOverview; order: StockDoc | null; suppliers: Supplier[] }>()
const emit = defineEmits<{ close: []; changed: [StockDoc | null, string?]; receive: [StockDoc] }>()

const doc = ref<StockDoc | null>(props.order)
const draft = computed(() => !doc.value || doc.value.status === 'draft')
const open = computed(() => doc.value?.status === 'sent' || doc.value?.status === 'partial')
const costs = computed(() => props.overview.can_cost)
interface Line { stock_item_id: number; unit_id: number; qty: string; price: string }
const f = reactive({ supplier_id: 0, deliver_on: '', note: '', lines: [] as Line[] })
function fill(d: StockDoc | null) {
  f.supplier_id = d?.supplier_id ?? 0
  f.deliver_on = d?.deliver_on ?? ''
  f.note = d?.note ?? ''
  f.lines = (d?.lines ?? []).map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty), price: l.price != null ? String(l.price / 100) : '' }))
  if (!f.lines.length) f.lines.push({ stock_item_id: 0, unit_id: 0, qty: '', price: '' })
}
fill(doc.value)
const sup = computed(() => props.suppliers.find(s => s.id === f.supplier_id) ?? null)
watch(() => f.supplier_id, () => { if (draft.value && !f.deliver_on && sup.value?.next_delivery) f.deliver_on = sup.value.next_delivery })
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
// what the supplier supplies first
const picks = computed(() => {
  const mine = new Set(sup.value?.items.map(x => x.stock_item_id) ?? [])
  return [...props.overview.items].filter(x => !x.for_item || mine.has(x.id)).sort((a, b) => Number(mine.has(b.id)) - Number(mine.has(a.id)))
})
function pick(l: Line) {
  const si = sup.value?.items.find(x => x.stock_item_id === l.stock_item_id)
  const it = itemOf(l.stock_item_id)
  l.unit_id = si?.unit_id ?? (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}
const error = ref('')
const notice = ref('')
const busy = ref(false)

async function save(): Promise<StockDoc | null> {
  const lines = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (!f.supplier_id || !lines.length) { error.value = t('kc.b.o.need'); return null }
  error.value = ''; busy.value = true
  const body = { supplier_id: f.supplier_id, deliver_on: f.deliver_on, note: f.note,
    lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty), price: l.price === '' ? null : toMinor(l.price) })) }
  try {
    const d = doc.value ? await put<StockDoc>(`${props.base}/stock/orders/${doc.value.id}`, body) : await post<StockDoc>(`${props.base}/stock/orders`, body)
    doc.value = d; fill(d); notice.value = t('kc.b.o.saved')
    emit('changed', d)
    await loadText()
    return d
  } catch (e) { error.value = stockError(e); return null } finally { busy.value = false }
}

// the text for the supplier, in its language unless another is picked
const lang = ref('')
const text = ref('')
const copied = ref(false)
async function loadText() {
  if (!doc.value) return
  try { text.value = (await get<{ text: string }>(`${props.base}/stock/orders/${doc.value.id}/text?lang=${encodeURIComponent(lang.value)}`)).text } catch (e) { error.value = stockError(e) }
}
watch(lang, loadText)
if (doc.value && doc.value.status !== 'voided') void loadText()
async function copy() {
  try { await navigator.clipboard.writeText(text.value); copied.value = true; setTimeout(() => { copied.value = false }, 2000) } catch { /* select it by hand */ }
}

async function act(what: 'send' | 'close' | 'drop') {
  if (!doc.value) return
  if (what === 'close' && !confirm(t('kc.b.o.close_confirm', { no: doc.value.no }))) return
  if (what === 'drop' && !confirm(t('kc.b.o.drop_confirm', { no: doc.value.no }))) return
  error.value = ''; busy.value = true
  try {
    // a draft changed is saved before it goes
    if (what === 'send' && !(await save())) return
    const d = await post<StockDoc>(`${props.base}/stock/orders/${doc.value.id}/${what}`, {})
    doc.value = d
    emit('changed', d, t('kc.b.o.st.' + d.status) + ' ' + d.no)
    if (what !== 'send') emit('close')
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
const total = computed(() => f.lines.reduce((s, l) => s + Math.round(Number(l.qty || 0) * toMinor(l.price)), 0))
const gotText = (l: StockDoc['lines'][number]) => qtyNum(Math.round((l.received ?? 0) * l.unit_qty / (l.qty || 1)))
const supLang = computed(() => sup.value?.lang || '')
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="order-sheet" :data-no="doc?.no" :data-status="doc?.status ?? 'new'">
      <div class="sheet-head row between">
        <h2>{{ doc ? t('kc.b.o.title', { no: doc.no }) : t('kc.b.o.new') }}<span v-if="sup"> · {{ supplierName(sup) }}</span></h2>
        <span v-if="doc" class="ox-pill" :class="orderPill(doc.status)" data-testid="order-status">{{ t('kc.b.o.st.' + doc.status) }}</span>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="order-error">{{ error }}</div>
        <div v-if="notice && !error" class="banner ok small">{{ notice }}</div>
        <template v-if="draft">
          <div class="grid3">
            <label class="field"><span>{{ t('kc.rc.supplier') }}</span>
              <select v-model="f.supplier_id" data-testid="order-supplier"><option :value="0" disabled>{{ t('kc.b.r.pick') }}</option>
                <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option></select></label>
            <label class="field"><span>{{ t('kc.b.o.deliver') }}</span><input v-model="f.deliver_on" type="date" data-testid="order-deliver" /></label>
            <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="order-note" /></label>
          </div>
          <div v-for="(l, i) in f.lines" :key="i" class="oline" data-testid="order-line">
            <select v-model="l.stock_item_id" class="it" data-testid="order-item" @change="pick(l)">
              <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
              <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
            <input v-model="l.qty" type="number" min="0" step="any" :aria-label="t('kc.rc.qty')" :placeholder="t('kc.rc.qty')" data-testid="order-qty" />
            <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="order-unit">
              <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
              <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
            <input v-if="costs" v-model="l.price" type="number" min="0" step="any" :aria-label="t('kc.rc.price')" :placeholder="t('kc.rc.price')" data-testid="order-price" />
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
          </div>
          <div class="row between">
            <button v-if="f.lines.length < 100" type="button" class="btn small" data-testid="order-add" @click="f.lines.push({ stock_item_id: 0, unit_id: 0, qty: '', price: '' })">＋ {{ t('kc.rc.add_line') }}</button>
            <b v-if="costs && total" data-testid="order-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
          </div>
        </template>
        <template v-else-if="doc">
          <div class="small muted">
            <span v-if="doc.deliver_on">{{ t('kc.b.o.deliver') }} {{ dayText(doc.deliver_on) }}</span>
            <span v-if="doc.sent_at"> · {{ t('kc.b.o.sent_at', { when: whenText(doc.sent_at) }) }}</span>
            <span v-if="doc.note"> · {{ doc.note }}</span></div>
          <table class="data">
            <thead><tr><th>{{ t('kc.col.name') }}</th><th class="right">{{ t('kc.b.o.col.ordered') }}</th><th class="right">{{ t('kc.b.o.col.got') }}</th>
              <th class="right">{{ t('kc.b.o.col.left') }}</th><th v-if="costs" class="right">{{ t('kc.rc.price') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in doc.lines" :key="l.id" data-testid="order-row" :data-stock="l.name">
                <td>{{ l.name }}</td>
                <td class="right">{{ qtyNum(l.unit_qty) }} {{ l.unit_name }}</td>
                <td class="right" data-testid="order-got">{{ l.subbed ? t('kc.b.r.sub') : gotText(l) }}</td>
                <td class="right" data-testid="order-left"><span v-if="leftOf(l)" class="ox-pill warn">{{ qtyNum(leftOf(l)) }} {{ l.unit_name }}</span></td>
                <td v-if="costs" class="right ox-money">{{ l.price != null ? money(l.price, cur) : '' }}</td>
              </tr>
            </tbody>
          </table>
        </template>

        <section v-if="doc && (draft || open)" class="sendbox" data-testid="order-text-box">
          <div class="row between">
            <b>{{ t('kc.b.o.text') }}</b>
            <label class="row lang"><span class="small muted">{{ t('kc.b.o.lang') }}</span>
              <select v-model="lang" data-testid="order-lang"><option value="">{{ (LANG_CHOICES.find(x => x.code === (supLang || locale))?.name ?? '') + (supLang ? ' ' + t('kc.b.o.lang_sup') : '') }}</option>
                <option v-for="l in LANG_CHOICES" :key="l.code" :value="l.code">{{ l.name }}</option></select></label>
          </div>
          <pre class="text" data-testid="order-text">{{ text }}</pre>
          <div class="row between">
            <button type="button" class="btn small" data-testid="order-copy" @click="copy">{{ copied ? t('kc.b.o.copied') : t('kc.b.o.copy') }}</button>
          </div>
          <p v-if="draft" class="small muted">{{ t('kc.b.o.send_hint') }}</p>
        </section>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn" @click="emit('close')">{{ t('close') }}</button>
        <template v-if="draft">
          <button v-if="doc" type="button" class="btn danger" :disabled="busy" data-testid="order-drop" @click="act('drop')">{{ t('kc.b.o.drop') }}</button>
          <button type="button" class="btn grow" :disabled="busy" data-testid="order-save" @click="save">{{ t('kc.b.o.save') }}</button>
          <button v-if="doc" type="button" class="btn primary grow" :disabled="busy" data-testid="order-send" @click="act('send')">{{ t('kc.b.o.send') }}</button>
        </template>
        <template v-else-if="open && doc">
          <button type="button" class="btn" :disabled="busy" data-testid="order-close" @click="act('close')">{{ t('kc.b.o.close') }}</button>
          <button type="button" class="btn primary grow" data-testid="order-receive" @click="emit('receive', doc)">{{ t('kc.b.o.receive') }}</button>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid3 { display: grid; grid-template-columns: 1.4fr 1fr 1.4fr; gap: 0 12px; }
.oline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 90px 90px auto; gap: 6px; align-items: center; }
.sendbox { border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; display: grid; gap: 8px; background: #fbfdf9; }
.sendbox .lang { gap: 6px; align-items: center; }
.text { margin: 0; white-space: pre-wrap; font: inherit; background: #eaf7ea; border-radius: 10px; padding: 10px 12px; }
.sendbox p { margin: 0; }
.sheet.wide { max-width: 760px; }
@media (max-width: 640px) {
  .grid3 { grid-template-columns: 1fr; }
  .oline { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .oline .it { grid-column: 1 / -1; }
}
</style>
