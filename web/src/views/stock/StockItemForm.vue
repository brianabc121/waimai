<script setup lang="ts">
// One stock item: what it is, its base and packing units, what a prepared
// item's batch takes, and this store's settings (卖完就停, alert, usual
// level). docs/INVENTORY_DESIGN.md §6.1.
//
// A new one named as a good that takes nothing from stock yet (a 椰子水
// typed in the receiving grid) is a 成品 by default, and the good is sold by
// the piece out of it once it is saved (§27.19, sell_items).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { qtyNum, qtyText, STOCK_CLASSES, stockError, toMilli, type SellGood, type StockBatch, type StockClass, type StockItem, type StockOverview, unitCode, unitLabel } from '../../stock'
import '../../stockMake'
import '../../stockGridMore'
import '../../stockTodo'
import { daysText } from '../../stockExpiry'

// name: a new one's, typed in the grid (新建库存品, Alt+N)
const props = defineProps<{ item: StockItem | null; overview: StockOverview; base: string; name?: string }>()
const emit = defineEmits<{ close: []; saved: [id?: number] }>()

const it = props.item
// the class decides whether it stops selling by default (按件 yes, 原料 no)
const stopDefault = (c: StockClass) => c === 'product'
const f = reactive({
  class: (it?.class ?? 'raw') as StockClass, name: it?.name ?? props.name ?? '', code: it?.code ?? '', category_id: it?.category_id ?? null as number | null, unit: it?.unit ?? 'g',
  note: it?.note ?? '',
  units: (it?.units ?? []).map(u => ({ id: u.id, name: u.name, factor: qtyNum(u.factor), buy_default: u.buy_default, barcode: u.barcode ?? '' })),
  barcodes: (it?.barcodes ?? []).join(', '),
  parts: (it?.parts ?? []).map(p => ({ stock_item_id: p.stock_item_id, qty: qtyNum(p.qty) })),
  batch: it?.batch_qty ? qtyNum(it.batch_qty) : '',
  semi_mode: (it?.semi_mode ?? 'expand') as 'expand' | 'stock',
  // 管保质期 (§13): a new one by the store's kind (a grocery, a bakery)
  expiry: it ? !!it.expiry : !!props.overview.expiry_default,
  shelf: it?.shelf_days != null ? String(it.shelf_days) : '',
  near: String(it?.near_days ?? 3),
  stop: it?.level ? it.level.stop : stopDefault((it?.class ?? 'raw') as StockClass),
  alert: it?.level?.alert_qty != null ? qtyNum(it.level.alert_qty) : '',
  alertDays: it?.level?.alert_days != null ? String(it.level.alert_days) : '',
  par: it?.level?.par_qty != null ? qtyNum(it.level.par_qty) : '',
})
// a semi-finished item kept in stock: the alert line starts at half a batch
// (docs/INVENTORY_FORM_DESIGN.md §10, Q12) while nobody wrote one
const alertHalf = ref(false)
watch(() => [f.class, f.semi_mode, String(f.batch ?? '')] as const, ([c, m, b]) => {
  const kept = c === 'semi' && m === 'stock' && Number(b) > 0
  if (!kept) { if (alertHalf.value) { f.alert = ''; alertHalf.value = false } return }
  if ((String(f.alert ?? '') === '' || alertHalf.value) && String(f.alertDays ?? '') === '') {
    f.alert = qtyNum(Math.round(toMilli(b) / 2)); alertHalf.value = true
  }
})
const stopTouched = ref(!!it?.level?.stop_set)
// picked by hand, the class and the unit stay as they are
const classTouched = ref(false)
const unitTouched = ref(false)
function pickClass(c: StockClass, byHand = true) { f.class = c; if (byHand) classTouched.value = true; if (!stopTouched.value) f.stop = stopDefault(c) }

// goods named as a new one (§27.19): those taking nothing from stock yet are
// sold by the piece out of it, ticked to start with
const goods = ref<SellGood[]>([])
const sell = reactive<Record<number, boolean>>({})
const free = (g: SellGood) => !g.mode && !g.hq
const sellable = computed(() => f.class !== 'semi' || f.semi_mode === 'stock')
let auto = false // made a 成品 in pc because of a good's name
let lookAt = 0
async function look() {
  const name = f.name.trim()
  const n = ++lookAt
  let found: SellGood[] = []
  if (!it && name) {
    try {
      const v = await get<{ goods: SellGood[] }>(`${props.base}/stock/sell-goods?q=${encodeURIComponent(name)}`)
      found = v.goods.filter(g => g.name.trim().toLowerCase() === name.toLowerCase())
    } catch { /* not allowed or offline: nothing offered */ }
  }
  if (n !== lookAt) return
  goods.value = found
  for (const g of found) if (free(g) && !(g.id in sell)) sell[g.id] = true
  const any = found.some(free)
  if (any && !classTouched.value && f.class !== 'product') { pickClass('product', false); auto = true }
  if (any && !unitTouched.value && f.unit === 'g') { f.unit = 'pc'; auto = true }
  if (!any && auto) {
    auto = false
    if (!classTouched.value) pickClass('raw', false)
    if (!unitTouched.value && f.unit === 'pc') f.unit = 'g'
  }
}
let lookTimer = 0
watch(() => f.name, () => { clearTimeout(lookTimer); lookTimer = window.setTimeout(look, 300) })
onMounted(look)
const others = computed(() => props.overview.items.filter(x => x.id !== it?.id && !x.for_item))
const unitOf = (id: number) => unitLabel(props.overview.items.find(x => x.id === id)?.unit)
const error = ref('')
const busy = ref(false)
const BASE_UNITS = ['g', 'ml', 'pc', 'kg', 'l']
// the base unit as the reader writes it (克、个 for g, pc): what is typed
// goes back to the code at once, the box is tidied when left
const unitBox = ref(unitLabel(f.unit))
function typeUnit() { unitTouched.value = true; f.unit = unitCode(unitBox.value) }
watch(() => f.unit, u => { if (unitCode(unitBox.value) !== u) unitBox.value = unitLabel(u) })
// the batches left of one kept by its expiry, the first to go out first
const batches = ref<StockBatch[] | null>(null)
onMounted(async () => {
  if (!it?.expiry) return
  try { batches.value = (await get<{ batches: StockBatch[] }>(`${props.base}/stock/items/${it.id}/batches`)).batches } catch { /* none */ }
})

async function save() {
  error.value = ''
  const units = f.units.filter(u => u.name.trim())
  const body = {
    class: f.class, name: f.name, code: f.code.trim(), category_id: f.category_id, unit: f.unit, note: f.note, semi_mode: f.class === 'semi' ? f.semi_mode : 'expand',
    units: units.map(u => ({ id: u.id, name: u.name.trim(), factor: toMilli(u.factor), buy_default: u.buy_default, barcode: u.barcode.trim() })),
    barcodes: f.barcodes.split(/[,，\s]+/).map(c => c.trim()).filter(Boolean),
    parts: f.class === 'semi' ? f.parts.filter(p => p.stock_item_id).map(p => ({ stock_item_id: p.stock_item_id, qty: toMilli(p.qty) })) : [],
    batch_qty: f.class === 'semi' && f.batch !== '' ? toMilli(f.batch) : 0,
    expiry: f.expiry, shelf_days: f.expiry && f.shelf !== '' ? Math.round(Number(f.shelf)) : null,
    near_days: f.near === '' ? 3 : Math.round(Number(f.near)),
    stop: f.stop, stop_default: stopDefault(f.class),
    alert_qty: f.alert === '' ? null : toMilli(f.alert), par_qty: f.par === '' ? null : toMilli(f.par),
    alert_days: f.alertDays === '' ? null : Math.round(Number(f.alertDays)), par_days: it?.level?.par_days ?? null,
    places: it?.level?.places ?? [],
    // 本店不用 has no box here: kept as it is (review 5b80f72 F05b-9)
    unused: it?.level?.unused ?? false,
    sell_items: !it && sellable.value ? goods.value.filter(g => free(g) && sell[g.id]).map(g => g.id) : [],
  }
  busy.value = true
  try {
    const saved = await (it ? put<StockItem>(`${props.base}/stock/items/${it.id}`, body) : post<StockItem>(`${props.base}/stock/items`, body))
    emit('saved', saved?.id)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
async function archive() {
  if (!it || !confirm(t('kc.it.archive_confirm', { name: it.name }))) return
  try { await del(`${props.base}/stock/items/${it.id}`); emit('saved') } catch (e) { error.value = stockError(e) }
}
function buyDefault(i: number) { f.units.forEach((u, j) => { u.buy_default = i === j }) }
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center" data-testid="stock-item-form" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ it ? t('kc.it.edit') : t('kc.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="stock-item-error">{{ error }}</div>
        <div class="ox-chips" role="radiogroup" :aria-label="t('kc.it.class')">
          <button v-for="c in STOCK_CLASSES" :key="c" type="button" role="radio" :aria-checked="f.class === c" :class="{ on: f.class === c }" :data-class="c"
            @click="pickClass(c)">{{ t('kc.class.' + c) }}</button>
        </div>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.it.name') }}</span><input v-model="f.name" maxlength="60" required data-testid="stock-item-name" /></label>
          <label class="field"><span>{{ t('kc.gm.code') }}</span><input v-model="f.code" maxlength="20" :placeholder="t('kc.gm.code_ph')"
            data-testid="stock-item-code" /></label>
          <label class="field"><span>{{ t('kc.it.cat') }}</span><select v-model="f.category_id">
            <option :value="null">{{ t('kc.it.no_cat') }}</option>
            <option v-for="c in overview.categories" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
          <label class="field"><span>{{ t('kc.it.unit') }}</span><input v-model="unitBox" maxlength="12" required list="kc-base-units" :disabled="!!it?.used"
            data-testid="stock-item-unit" @input="typeUnit" @blur="unitBox = unitLabel(f.unit)" />
            <datalist id="kc-base-units"><option v-for="u in BASE_UNITS" :key="u" :value="unitLabel(u)" /></datalist>
            <small class="muted">{{ t('kc.it.unit_hint') }}</small></label>
        </div>

        <fieldset v-if="goods.length" class="box" data-testid="stock-sell">
          <legend>{{ t('kc.sl.title') }}</legend>
          <template v-for="g in goods" :key="g.id">
            <label v-if="free(g) && sellable" class="check" :data-good="g.name"><input v-model="sell[g.id]" type="checkbox" data-testid="stock-sell-item" />
              {{ t('kc.sl.each', { name: g.name, unit: unitLabel(f.unit) }) }}</label>
            <small v-else class="muted" :data-good="g.name">{{ free(g) ? t('kc.sl.semi') : g.hq ? t('kc.sl.hq', { name: g.name })
              : g.mode === 'recipe' ? t('kc.sl.recipe', { name: g.name }) : t('kc.sl.count', { name: g.name, stock: g.stock ?? '' }) }}</small>
          </template>
          <small v-if="sellable && goods.some(free)" class="muted">{{ t('kc.sl.hint') }}</small>
        </fieldset>

        <fieldset class="box" data-testid="stock-expiry">
          <label class="row check"><input v-model="f.expiry" type="checkbox" data-testid="stock-expiry-on" /><b>{{ t('kc.ex.on') }}</b></label>
          <small class="muted">{{ t('kc.ex.on_hint') }}</small>
          <div v-if="f.expiry" class="grid2">
            <label class="field"><span>{{ t('kc.ex.shelf') }}</span>
              <input v-model="f.shelf" type="number" min="0" max="3650" step="1" :placeholder="t('kc.ex.shelf_ph')" data-testid="stock-shelf" /></label>
            <label class="field"><span>{{ t('kc.ex.near') }}</span>
              <input v-model="f.near" type="number" min="0" max="60" step="1" data-testid="stock-near" /></label>
          </div>
          <div v-if="batches && f.expiry" class="batches" data-testid="stock-batches">
            <b class="small">{{ t('kc.ex.batches') }}</b>
            <div v-for="b in batches" :key="b.id" class="row between small" :data-batch="b.id" :data-status="b.status || 'ok'">
              <span>{{ b.expires_on || t('kc.ex.no_date') }}<span v-if="b.doc_no" class="muted"> · {{ t('kc.ex.from', { no: b.doc_no }) }}</span></span>
              <span>{{ qtyText(b.left, b.unit) }}<span v-if="b.expires_on" class="ox-pill" :class="b.status === 'expired' ? 'bad' : b.status === 'near' ? 'warn' : 'ok'"> {{ daysText(b) }}</span></span>
            </div>
            <span v-if="!batches.length" class="small muted">{{ t('kc.ex.none') }}</span>
          </div>
        </fieldset>

        <fieldset class="box">
          <legend>{{ t('kc.it.units') }}</legend>
          <small class="muted">{{ t('kc.it.units_hint') }}</small>
          <div v-for="(u, i) in f.units" :key="i" class="row unitrow">
            <input v-model="u.name" maxlength="12" :placeholder="t('kc.it.unit_name')" :aria-label="t('kc.it.unit_name')" data-testid="stock-unit-name" />
            <span>=</span>
            <input v-model="u.factor" type="number" min="0" step="any" :aria-label="t('kc.it.factor', { unit: unitLabel(f.unit) })" data-testid="stock-unit-factor" />
            <span>{{ unitLabel(f.unit) }}</span>
            <input v-model="u.barcode" class="code" maxlength="32" @keydown.enter.prevent :placeholder="t('kc.it.unit_code')" :aria-label="t('kc.it.unit_code')" data-testid="stock-unit-code" />
            <label class="check small"><input type="radio" :checked="u.buy_default" @change="buyDefault(i)" />{{ t('kc.it.buy_default') }}</label>
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.units.splice(i, 1)">×</button>
          </div>
          <button v-if="f.units.length < 6" type="button" class="btn small" data-testid="stock-unit-add"
            @click="f.units.push({ id: 0, name: '', factor: '', buy_default: !f.units.length, barcode: '' })">＋ {{ t('kc.it.add_unit') }}</button>
        </fieldset>

        <label class="field"><span>{{ t('kc.it.barcodes') }}</span>
          <input v-model="f.barcodes" maxlength="400" :placeholder="t('kc.it.barcodes_ph')" data-testid="stock-item-codes" @keydown.enter.prevent="f.barcodes += ', '" />
          <small class="muted">{{ t('kc.it.barcodes_hint') }}</small></label>

        <fieldset v-if="f.class === 'semi'" class="box" data-testid="stock-semi">
          <legend>{{ t('kc.it.parts') }}</legend>
          <div class="field"><span>{{ t('kc.it.semi_mode') }}</span>
            <label class="row mode"><input v-model="f.semi_mode" type="radio" value="expand" data-testid="stock-semi-expand" />{{ t('kc.it.semi_mode.expand') }}</label>
            <label class="row mode"><input v-model="f.semi_mode" type="radio" value="stock" data-testid="stock-semi-stock" />{{ t('kc.it.semi_mode.stock') }}</label></div>
          <small class="muted">{{ f.semi_mode === 'stock' ? t('kc.it.semi_stock_hint') : t('kc.it.semi_hint') }}</small>
          <small v-if="f.semi_mode === 'stock'" class="muted" data-testid="stock-semi-unsure">{{ t('kc.it.semi_unsure') }}</small>
          <label class="field"><span>{{ t('kc.it.batch') }} ({{ unitLabel(f.unit) }})</span><input v-model="f.batch" type="number" min="0" step="any" data-testid="stock-semi-batch" /></label>
          <div v-for="(p, i) in f.parts" :key="i" class="row unitrow">
            <select v-model="p.stock_item_id" class="grow" data-testid="stock-part-item"><option :value="0" disabled>{{ t('kc.it.pick') }}</option>
              <option v-for="x in others" :key="x.id" :value="x.id">{{ x.name }}</option></select>
            <input v-model="p.qty" type="number" min="0" step="any" :aria-label="t('kc.rc.qty')" data-testid="stock-part-qty" />
            <span>{{ unitOf(p.stock_item_id) }}</span>
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.parts.splice(i, 1)">×</button>
          </div>
          <button v-if="f.parts.length < 20" type="button" class="btn small" data-testid="stock-part-add" @click="f.parts.push({ stock_item_id: 0, qty: '' })">＋ {{ t('kc.it.add_part') }}</button>
        </fieldset>

        <label class="check"><input data-help="stock-stop" v-model="f.stop" type="checkbox" data-testid="stock-item-stop" @change="stopTouched = true" />{{ t('kc.it.stop') }}</label>
        <small class="muted">{{ t('kc.it.stop_hint') }}</small>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.it.alert') }} ({{ unitLabel(f.unit) }})</span><input data-help="stock-alert" v-model="f.alert" type="number" min="0" step="any" data-testid="stock-item-alert" @input="alertHalf = false" />
            <small v-if="alertHalf" class="muted" data-testid="stock-item-alert-half">{{ t('kc.it.alert_half') }}</small></label>
          <label class="field"><span>{{ t('kc.it.alert_days') }}</span><input v-model="f.alertDays" type="number" min="1" max="60" step="1" data-testid="stock-item-alert-days" />
            <small class="muted" data-testid="stock-item-use">{{ it?.level?.daily_use ? t('kc.it.daily_use', { q: qtyNum(it.level.daily_use) + ' ' + unitLabel(f.unit) }) : t('kc.it.no_use') }}</small></label>
          <label class="field"><span>{{ t('kc.it.par') }} ({{ unitLabel(f.unit) }})</span><input v-model="f.par" type="number" min="0" step="any" /></label>
        </div>
        <label class="field"><span>{{ t('kc.it.note') }}</span><input v-model="f.note" maxlength="200" /></label>
      </div>
      <div class="sheet-foot row">
        <button v-if="it && (!it.for_item || !it.used)" type="button" class="btn danger" data-testid="stock-item-archive" @click="archive">{{ t('kc.it.archive') }}</button>
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="stock-item-save">{{ t('save') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.batches { display: grid; gap: 4px; border-top: 1px solid var(--line); padding-top: 8px; }
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.box { border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px 12px; display: grid; gap: 8px; margin: 0; }
.box legend { font-weight: 600; padding: 0 4px; }
.unitrow { gap: 6px; align-items: center; flex-wrap: wrap; }
.unitrow input[type=number] { width: 100px; }
.unitrow input:not([type]) { width: 90px; }
.unitrow input.code { width: 140px; }
@media (max-width: 520px) { .grid2 { grid-template-columns: 1fr; } }
.mode { gap: 6px; align-items: center; font-weight: normal; }
</style>
