<script setup lang="ts">
// A supplier (docs/INVENTORY_DESIGN.md §9.1): who to call and on what app,
// the language its orders are written in, how it is paid, the days it
// delivers and by when to order, the least it takes, and what it supplies
// (its own code and name, the unit it sells in, the least order, whether it
// is the main supplier of the item, whose suggestions it gets). Shared by
// the merchant's stores. 菜市场 / 零买 has no name and is paid on the spot.
import { computed, reactive, ref } from 'vue'
import { ApiError, post, put } from '../../api'
import { storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { t, toMinor } from '../../i18n'
import { finePrice, qtyNum, stockError, toMilli, type StockOverview, unitLabel } from '../../stock'
import { CHATS, dayName, LANG_CHOICES, WEEKDAYS, type Supplier } from '../../stockBuy'

const props = defineProps<{ supplier: Supplier | null; overview: StockOverview; base: string; cur: string }>()
const emit = defineEmits<{ close: []; saved: [number] }>()

const s = props.supplier
interface Row { stock_item_id: number; code: string; name: string; unit_id: number; min_qty: string; main: boolean; last: number | null }
const f = reactive({
  name: s?.name ?? '', contact: s?.contact ?? '', phone: s?.phone ?? '', phone_ext: s?.phone_ext ?? '', chat: s?.chat ?? '', chat_id: s?.chat_id ?? '', lang: s?.lang ?? '',
  terms: s?.terms ?? 'cash', terms_days: s?.terms_days || 30, deliver_days: s?.deliver_days ?? 0, order_before: s?.order_before ?? '',
  min_amount: s?.min_amount ? String(s.min_amount / 100) : '', note: s?.note ?? '',
  items: (s?.items ?? []).map((x): Row => ({ stock_item_id: x.stock_item_id, code: x.code, name: x.name, unit_id: x.unit_id ?? 0,
    min_qty: x.min_qty ? qtyNum(x.min_qty) : '', main: x.main, last: x.last_price != null ? Math.round(x.last_price * x.factor / 1000) : null })),
})
const market = computed(() => !!s?.market)
const error = ref('')
const busy = ref(false)
const picks = computed(() => props.overview.items.filter(x => !f.items.some(r => r.stock_item_id === x.id)))
const itemOf = (id: number) => props.overview.items.find(x => x.id === id)
const toggleDay = (d: number) => { f.deliver_days ^= 1 << d }
function add(ev: Event) {
  const id = Number((ev.target as HTMLSelectElement).value)
  ;(ev.target as HTMLSelectElement).value = '0'
  const it = itemOf(id)
  if (!it) return
  f.items.push({ stock_item_id: id, code: '', name: '', unit_id: (it.units.find(u => u.buy_default) ?? it.units[0])?.id ?? 0, min_qty: '', main: true, last: null })
}

// the supplier's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function save() {
  if (!market.value && !f.name.trim()) { error.value = t('kc.b.s.name'); return }
  if (f.phone && phoneBox.value && !phoneBox.value.check()) return
  error.value = ''; busy.value = true
  const body = { ...f, min_amount: toMinor(f.min_amount), terms_days: f.terms === 'month' ? Number(f.terms_days) : 0,
    items: f.items.map(r => ({ stock_item_id: r.stock_item_id, code: r.code, name: r.name, unit_id: r.unit_id || null, min_qty: toMilli(r.min_qty), main: r.main })) }
  try {
    const r = s ? await put<{ id: number }>(`${props.base}/stock/suppliers/${s.id}`, body) : await post<{ id: number }>(`${props.base}/stock/suppliers`, body)
    emit('saved', r.id)
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = stockError(e)
  } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="supplier-form" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ s ? t('kc.b.s.edit') : t('kc.b.s.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="supplier-error">{{ error }}</div>
        <p v-if="market" class="small muted">{{ t('kc.b.market') }} · {{ t('kc.b.market_hint') }}</p>
        <div class="grid2">
          <label v-if="!market" class="field"><span>{{ t('kc.b.s.name') }}</span><input v-model="f.name" maxlength="60" required data-testid="supplier-name" /></label>
          <label class="field"><span>{{ t('kc.b.s.contact') }}</span><input v-model="f.contact" maxlength="40" /></label>
          <div class="pfield"><span>{{ t('kc.b.s.phone') }}</span><PhoneInput ref="phoneBox" v-model="f.phone" v-model:ext="f.phone_ext" use="business" :country="storeCountry()" :label="t('kc.b.s.phone')" testid="supplier-phone" /></div>
          <label class="field"><span>{{ t('kc.b.s.chat') }}</span>
            <select v-model="f.chat" data-testid="supplier-chat"><option value="">{{ t('kc.b.s.chat_none') }}</option>
              <option v-for="c in CHATS" :key="c" :value="c">{{ t('kc.b.s.chat.' + c) }}</option></select></label>
          <label v-if="f.chat" class="field"><span>{{ t('kc.b.s.chat_id') }}</span><input v-model="f.chat_id" maxlength="60" /></label>
          <label class="field"><span>{{ t('kc.b.s.lang') }}</span>
            <select v-model="f.lang" data-testid="supplier-lang"><option value="">{{ t('kc.b.s.lang_same') }}</option>
              <option v-for="l in LANG_CHOICES" :key="l.code" :value="l.code">{{ l.name }}</option></select></label>
        </div>
        <div v-if="!market" class="grid2">
          <div class="field"><span>{{ t('kc.b.s.terms') }}</span>
            <div class="row seg">
              <label class="check"><input v-model="f.terms" type="radio" value="cash" data-testid="supplier-cash" />{{ t('kc.b.terms_cash') }}</label>
              <label class="check"><input v-model="f.terms" type="radio" value="month" data-testid="supplier-month" />{{ t('kc.b.terms_month') }}</label>
            </div></div>
          <label v-if="f.terms === 'month'" class="field"><span>{{ t('kc.b.s.terms_days') }}</span>
            <input v-model.number="f.terms_days" type="number" min="1" max="120" data-testid="supplier-days" /></label>
        </div>
        <div class="field"><span>{{ t('kc.b.s.days') }} <small class="muted">{{ t('kc.b.s.days_hint') }}</small></span>
          <div class="row days">
            <button v-for="d in WEEKDAYS" :key="d" type="button" class="chip" :class="{ on: f.deliver_days & (1 << d) }" :data-day="d" @click="toggleDay(d)">{{ dayName(d) }}</button>
          </div></div>
        <div class="grid2">
          <label class="field"><span>{{ t('kc.b.s.before') }}</span><input v-model="f.order_before" type="time" data-testid="supplier-before" /></label>
          <label class="field"><span>{{ t('kc.b.s.min') }}</span><input v-model="f.min_amount" type="number" min="0" step="any" data-testid="supplier-min" /></label>
        </div>
        <label class="field"><span>{{ t('kc.b.s.note') }}</span><input v-model="f.note" maxlength="200" /></label>

        <fieldset class="xbox" data-testid="supplier-items">
          <legend>{{ t('kc.b.s.items') }}</legend>
          <small class="muted">{{ t('kc.b.s.items_hint') }}</small>
          <div v-for="(r, i) in f.items" :key="r.stock_item_id" class="irow" data-testid="supplier-item" :data-stock="itemOf(r.stock_item_id)?.name">
            <b class="nm">{{ itemOf(r.stock_item_id)?.name }}<small v-if="r.last != null" class="muted"> · {{ t('kc.b.s.last', { price: finePrice(r.last, cur) }) }}</small></b>
            <input v-model="r.code" maxlength="30" :placeholder="t('kc.b.s.code')" :aria-label="t('kc.b.s.code')" />
            <input v-model="r.name" maxlength="60" :placeholder="t('kc.b.s.their_name')" :aria-label="t('kc.b.s.their_name')" />
            <select v-model="r.unit_id" :aria-label="t('kc.rc.unit')" data-testid="supplier-item-unit">
              <option :value="0">{{ unitLabel(itemOf(r.stock_item_id)?.unit) }}</option>
              <option v-for="u in itemOf(r.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select>
            <input v-model="r.min_qty" type="number" min="0" step="any" :placeholder="t('kc.b.s.min_qty')" :aria-label="t('kc.b.s.min_qty')" />
            <label class="check"><input v-model="r.main" type="checkbox" data-testid="supplier-item-main" />{{ t('kc.b.s.main') }}</label>
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.items.splice(i, 1)">×</button>
          </div>
          <select v-if="picks.length" class="addsel" data-testid="supplier-item-add" @change="add">
            <option value="0">＋ {{ t('kc.b.s.add_item') }}</option>
            <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
        </fieldset>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy" data-testid="supplier-save">{{ t('save') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.seg { gap: 14px; }
.days { gap: 6px; flex-wrap: wrap; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 4px 12px; font: inherit; cursor: pointer; }
.chip.on { border-color: var(--brand); color: var(--brand); background: #fdf0ec; }
.xbox { border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px 12px; display: grid; gap: 8px; margin: 0; }
.xbox legend { font-weight: 600; padding: 0 4px; }
.irow { display: grid; grid-template-columns: minmax(0, 1.4fr) 80px minmax(0, 1fr) 80px 80px auto auto; gap: 6px; align-items: center; }
.addsel { justify-self: start; }
.sheet.wide { max-width: 820px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .irow { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .irow .nm { grid-column: 1 / -1; }
}
</style>
