<script setup lang="ts">
// The item's 用料 (docs/INVENTORY_DESIGN.md §6.2–§6.4): not from stock, by
// the piece (the old 限量), or by recipe, per size, with what its choices
// add. The item form saves it after the item (save()).
//
// A head office good's (docs/CHAIN_DESIGN.md §7.7, tab.hq) is the head
// office's, locked: the store sets how many it has of one sold by the piece,
// and may sell only so many (its own 仅剩 N 份) where the head office takes
// nothing from stock, or its recipe is not taken here (no inventory).
//
// A store good sold by the piece is taken out of a stock item it picks
// (§27.19): its own count (0), or one the store receives already — the
// stock item named as the good is picked for it when it goes over.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, put } from '../../api'
import { money, t } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli, type Channel, type CountPick, type ItemStockTab, type OptionStockRow, type RecipeChoice, unitLabel } from '../../stock'

interface Pick { id: number; name: string; unit: string; class: string }
// service: a service's supplies (耗材, §6.1), by recipe only, taken at checkout
const props = defineProps<{ base: string; itemId: number; cur: string; service?: boolean }>()

interface OptRow { stock_item_id: number; mode: 'add' | 'adjust'; qty: string; pct: string; only: Channel }
const tab = ref<(ItemStockTab & { items: Pick[] }) | null>(null)
const error = ref('')
const f = reactive({ mode: '' as '' | 'count' | 'recipe', have: '', haveTouched: false, refill: '',
  // by the piece: the stock item it is taken out of, 0 its own count
  src: 0,
  rows: [] as { stock_item_id: number; spec_id: number | null; qty: string; only: Channel }[],
  // the item's own 用料 of a template choice (个别商品单独改, §6.2)
  own: {} as Record<number, { own: boolean; rows: OptRow[] }> })
let was = ''
const snap = () => JSON.stringify({ m: f.mode, s: f.mode === 'count' ? f.src : 0, r: f.rows, h: f.haveTouched ? f.have : null, f: f.refill, o: f.own })
const optRows = (lines: OptionStockRow[]): OptRow[] => lines.map(l => ({ stock_item_id: l.stock_item_id, mode: l.mode,
  qty: l.qty ? qtyNum(l.qty) : '', pct: l.pct ? String(l.pct) : '', only: l.only }))

async function load() {
  try {
    const v = await get<ItemStockTab & { items: Pick[] }>(`${props.base}/items/${props.itemId}/stock`)
    tab.value = v
    f.mode = v.mode
    f.have = v.mode === 'count' ? qtyNum(v.qty) : ''
    f.haveTouched = false
    f.refill = v.mode === 'count' && v.refill_to != null ? qtyNum(v.refill_to) : ''
    const now = v.counts.find(c => c.id === v.stock_item_id)
    f.src = v.mode === 'count' && now && !now.own ? now.id : 0
    f.rows = v.lines.map(l => ({ stock_item_id: l.stock_item_id, spec_id: l.spec_id, qty: qtyNum(l.qty), only: l.only }))
    f.own = Object.fromEntries(v.choices.filter(c => !c.spec).map(c => [c.id, { own: c.own, rows: c.own ? optRows(c.lines) : [] }]))
    was = snap()
    error.value = ''
  } catch (e) { error.value = stockError(e) }
}
onMounted(load)
// a service takes supplies by recipe only
watch(() => props.service, v => { if (v && f.mode === 'count') f.mode = '' })

// by the piece: its own count, or a stock item the store has (§27.19)
const same = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase()
const own = computed(() => tab.value?.counts.find(c => c.own) ?? null)
const others = computed(() => (tab.value?.counts ?? []).filter(c => !c.own))
const ownLabel = computed(() => t('kc.us.src_own') + (own.value?.qty ? ' · ' + t('kc.us.src_have', { q: qtyText(own.value.qty, own.value.unit) }) : ''))
const picked = computed<CountPick | null>(() => f.src ? others.value.find(c => c.id === f.src) ?? null : null)
// the stock item named as the good: picked when it goes over to 按件, and
// pointed at while the good's own count is empty and it has some
const named = computed(() => tab.value ? others.value.find(c => same(c.name, tab.value!.item_name)) ?? null : null)
const namedTip = computed(() => f.mode === 'count' && !hq.value && !f.src && named.value && named.value.qty > 0 && !(Number(f.have) > 0))
watch(() => f.mode, (m, was) => {
  if (m !== 'count' || was === 'count' || !tab.value || hq.value) return
  if (tab.value.mode !== 'count') f.src = named.value?.id ?? 0
})
watch(() => f.src, (v, was) => {
  if (v === was || !tab.value || v) return
  // back to its own count: what it has of its own
  const o = own.value
  f.have = tab.value.mode === 'count' && tab.value.stock_item_id === o?.id ? qtyNum(tab.value.qty) : o && o.qty ? qtyNum(o.qty) : ''
  f.haveTouched = false
})

// the head office's: what the store may pick (StoreHQStock.vue opens it)
const hq = computed(() => tab.value?.hq ?? '')
function modeOK(m: '' | 'count' | 'recipe') {
  const v = tab.value
  if (!v) return false
  switch (hq.value) {
    case '': return m === '' || (m === 'count' ? !props.service : v.enabled || f.mode === 'recipe')
    case 'count': return m === 'count'
    case 'none': return m !== 'recipe'
    default: return v.enabled ? m === 'recipe' : m !== ''
  }
}
const specs = computed(() => (tab.value?.choices ?? []).filter(c => c.spec))
const extras = computed(() => (tab.value?.choices ?? []).filter(c => !c.spec))
function ownOn(c: RecipeChoice) { f.own[c.id] = { own: true, rows: optRows(c.base) } }
const keepRow = (r: OptRow) => r.stock_item_id && (r.mode === 'add' ? Number(r.qty) > 0 : Number(r.pct) !== 0)
const unitOf = (id: number) => unitLabel(tab.value?.items.find(x => x.id === id)?.unit)
const specName = (k: string) => k === '' ? t('kc.us.all_specs') : specs.value.find(s => String(s.id) === k)?.name ?? k
const lineText = (l: { mode: string; qty: number; pct: number; name?: string; unit?: string }) =>
  l.mode === 'add' ? t('kc.us.add_qty', { qty: `${qtyText(l.qty, l.unit ?? '')} ${l.name ?? ''}` })
    : t('kc.us.adjust', { name: l.name ?? '', pct: (l.pct > 0 ? '+' : '') + l.pct + '%' })
function addRow() { f.rows.push({ stock_item_id: 0, spec_id: null, qty: '', only: '' }) }

// save writes the tab when it changed; the item form calls it after saving the item
async function save(): Promise<boolean> {
  if (!tab.value || snap() === was) return true
  // out of a stock item the store has: its book is kept under 库存 (received,
  // counted), as is a daily refill some other good may have put on it
  const linked = f.mode === 'count' && !hq.value && f.src !== 0
  const body = {
    mode: f.mode,
    stock_item_id: f.mode === 'count' && !hq.value ? f.src : 0,
    qty: !linked && f.mode === 'count' && (f.haveTouched || tab.value.mode !== 'count') && f.have !== '' ? Math.max(0, Math.floor(Number(f.have))) : null,
    // 每天开店前自动补到 N 份 (今日限量, §6.4)
    refill_to: linked ? (tab.value.stock_item_id === f.src && tab.value.refill_to != null ? Math.round(tab.value.refill_to / 1000) : null)
      : f.mode === 'count' && f.refill !== '' ? Math.max(0, Math.floor(Number(f.refill))) : null,
    lines: f.mode === 'recipe' && !hq.value ? f.rows.filter(r => r.stock_item_id && Number(r.qty) > 0)
      .map(r => ({ stock_item_id: r.stock_item_id, spec_id: r.spec_id, qty: toMilli(r.qty), yield_pct: null, only: r.only })) : [],
    choices: f.mode === 'recipe' && !hq.value ? Object.entries(f.own).filter(([id, o]) => o.own || tab.value?.choices.find(c => c.id === Number(id))?.own)
      .map(([id, o]) => ({ id: Number(id), own: o.own, lines: o.own ? o.rows.filter(keepRow).map(r => ({ stock_item_id: r.stock_item_id, mode: r.mode,
        qty: r.mode === 'add' ? toMilli(r.qty) : 0, pct: r.mode === 'adjust' ? Math.round(Number(r.pct)) : 0, only: r.only })) : [] })) : null,
  }
  try { await put(`${props.base}/items/${props.itemId}/stock`, body); await load(); return true } catch (e) { error.value = stockError(e); return false }
}
// the head office's recipe taken here: nothing for the store to set
const settable = computed(() => !(hq.value === 'recipe' && tab.value?.enabled))
defineExpose({ save, settable })
</script>

<template>
  <section class="notes" data-testid="item-stock">
    <h3>{{ t(service ? 'kc.us.svc_title' : 'kc.us.title') }}</h3>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="tab">
      <div v-if="hq" class="banner small hqlock" data-testid="item-stock-hq">🔒 {{ t('ls.us.' + hq) }}
        <template v-if="hq === 'recipe'"> {{ t(tab.enabled ? 'ls.us.recipe_on' : 'ls.us.recipe_off') }}</template></div>
      <div data-help="item-stock-mode" class="kinds" role="radiogroup" :aria-label="t(service ? 'kc.us.svc_title' : 'kc.us.title')" data-testid="item-stock-mode">
        <button type="button" role="radio" :aria-checked="f.mode === ''" :class="{ on: f.mode === '' }" data-mode="none" :disabled="!modeOK('')" @click="f.mode = ''">{{ t('kc.us.none') }}</button>
        <button v-if="!service" type="button" role="radio" :aria-checked="f.mode === 'count'" :class="{ on: f.mode === 'count' }" data-mode="count" :disabled="!modeOK('count')" @click="f.mode = 'count'">{{ t(hq === 'none' || hq === 'recipe' ? 'ls.us.own' : 'kc.us.count') }}</button>
        <button type="button" role="radio" :aria-checked="f.mode === 'recipe'" :class="{ on: f.mode === 'recipe' }" data-mode="recipe" :disabled="!modeOK('recipe')"
          @click="f.mode = 'recipe'">{{ t(hq === 'recipe' ? 'ls.us.hq_recipe' : 'kc.us.recipe') }}</button>
      </div>
      <div v-if="!tab.enabled && !hq" class="small muted stock-recipe-off">{{ t('kc.us.recipe_off') }}</div>

      <template v-if="f.mode === 'count'">
        <div class="small muted">{{ t('kc.us.count_hint') }}</div>
        <label v-if="!hq" class="field"><span>{{ t('kc.us.src') }}</span>
          <select v-model="f.src" data-testid="item-stock-src">
            <option :value="0">{{ ownLabel }}</option>
            <option v-for="x in others" :key="x.id" :value="x.id">{{ x.name }} · {{ t('kc.us.src_have', { q: qtyText(x.qty, x.unit) }) }}</option>
          </select>
          <small class="muted">{{ picked ? t('kc.us.src_hint', { unit: unitLabel(picked.unit) }) : t('kc.us.src_own_hint') }}</small></label>
        <div v-if="namedTip && named" class="small warnline" data-testid="item-stock-src-tip">{{ t('kc.us.src_tip', { name: named.name, q: qtyText(named.qty, named.unit) }) }}
          <button type="button" class="btn small link" data-testid="item-stock-src-use" @click="f.src = named.id">{{ t('kc.us.src_use') }}</button></div>
        <template v-if="picked">
          <div class="small" data-testid="item-stock-src-now">{{ t('kc.us.src_now', { q: qtyText(picked.qty, picked.unit) }) }}</div>
          <div v-if="!picked.stop" class="small warnline" data-testid="item-stock-src-nostop">{{ t('kc.us.src_nostop', { name: picked.name }) }}</div>
        </template>
        <div v-else class="stock-count-fields">
          <label class="field"><span>{{ t('kc.us.have') }}</span>
            <input v-model="f.have" type="number" min="0" step="1" data-testid="item-stock-have" @input="f.haveTouched = true" /></label>
          <label class="field"><span>{{ t('kc.us.refill') }}</span>
            <input v-model="f.refill" type="number" min="0" step="1" :placeholder="t('kc.us.refill_ph')" data-testid="item-stock-refill" />
            <small class="muted">{{ t('kc.us.refill_hint') }}</small></label>
        </div>
      </template>

      <fieldset v-else-if="f.mode === 'recipe'" class="recipe" :disabled="!!hq">
        <div v-if="!hq" class="small muted">{{ t(service ? 'kc.us.svc_hint' : 'kc.us.recipe_hint') }}</div>
        <div v-for="(r, i) in f.rows" :key="i" class="rrow" data-testid="item-stock-row">
          <select v-model="r.stock_item_id" data-testid="item-stock-item"><option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in tab.items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <span class="q"><input v-model="r.qty" type="number" min="0" step="any" :aria-label="t('kc.us.per')" data-testid="item-stock-qty" /> {{ unitOf(r.stock_item_id) }}</span>
          <select v-if="specs.length" v-model="r.spec_id" data-testid="item-stock-spec"><option :value="null">{{ t('kc.us.all_specs') }}</option>
            <option v-for="s in specs" :key="s.id" :value="s.id">{{ s.name }}</option></select>
          <select v-model="r.only" data-testid="item-stock-only">
            <option v-for="o in (['', 'takeout', 'dine_in'] as const)" :key="o" :value="o">{{ t('kc.us.only.' + o) }}</option></select>
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.rows.splice(i, 1)">×</button>
        </div>
        <button v-if="f.rows.length < 40 && !hq" type="button" class="btn small" data-testid="item-stock-add" @click="addRow">＋ {{ t('kc.us.add_row') }}</button>
        <div v-if="tab.mode === 'recipe' && (tab.cost || (tab.left && !service))" class="sum small" data-testid="item-stock-sum">
          <div v-for="(c, k) in tab.cost ?? {}" :key="'c' + k" :data-spec="k">{{ t('kc.us.cost_spec', { spec: specName(String(k)), cost: money(c, cur) }) }}
            <span v-if="!service && tab.left?.[k] != null" class="muted"> · {{ t('kc.us.left', { n: tab.left[k] }) }}</span></div>
          <template v-if="!tab.cost && !service"><div v-for="(n, k) in tab.left ?? {}" :key="'l' + k">{{ specName(String(k)) }} · {{ t('kc.us.left', { n }) }}</div></template>
        </div>
        <div v-if="tab.no_price.length" class="small warnline">{{ t('kc.us.no_price', { names: tab.no_price.join('、') }) }}</div>
        <div v-if="extras.length && f.own[extras[0].id]" class="small extras" data-testid="item-stock-choices">
          <b>{{ t('kc.us.choices') }}</b>
          <span class="muted">{{ t('kc.us.choices_hint') }}</span>
          <div v-for="c in extras" :key="c.id" class="ch" :data-choice="c.name">
            <div class="chead"><span>{{ c.name }}</span>
              <span class="tag" :class="{ own: f.own[c.id].own }">{{ t(f.own[c.id].own ? 'kc.us.own_tag' : 'kc.us.from_tpl') }}</span>
              <span v-if="!f.own[c.id].own" class="muted">{{ c.base.length ? c.base.map(lineText).join('；') : t('kc.us.takes_none') }}</span>
              <span v-if="!f.own[c.id].own && c.cost != null" class="muted"> · {{ money(c.cost, cur) }}</span>
              <span class="grow"></span>
              <template v-if="!hq"><button v-if="!f.own[c.id].own" type="button" class="btn small link" data-testid="item-stock-own" @click="ownOn(c)">{{ t('kc.us.own_btn') }}</button>
              <button v-else type="button" class="btn small link" data-testid="item-stock-own-back" @click="f.own[c.id] = { own: false, rows: [] }">{{ t('kc.us.own_back') }}</button></template>
            </div>
            <template v-if="f.own[c.id].own">
              <div v-for="(r, i) in f.own[c.id].rows" :key="i" class="rrow" data-testid="item-stock-own-row">
                <select v-model="r.mode"><option value="add">{{ t('kc.ts.add') }}</option><option value="adjust">{{ t('kc.ts.adjust') }}</option></select>
                <select v-model="r.stock_item_id" data-testid="item-stock-own-item"><option :value="0" disabled>{{ t('kc.it.pick') }}</option>
                  <option v-for="x in tab.items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
                <span v-if="r.mode === 'add'" class="q"><input v-model="r.qty" type="number" min="0" step="any" :aria-label="t('kc.us.per')" data-testid="item-stock-own-qty" /> {{ unitOf(r.stock_item_id) }}</span>
                <span v-else class="q"><input v-model="r.pct" type="number" min="-100" max="100" step="1" :aria-label="t('kc.ts.adjust')" /> %</span>
                <select v-model="r.only"><option v-for="o in (['', 'takeout', 'dine_in'] as const)" :key="o" :value="o">{{ t('kc.us.only.' + o) }}</option></select>
                <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.own[c.id].rows.splice(i, 1)">×</button>
              </div>
              <div class="chead"><button v-if="f.own[c.id].rows.length < 10" type="button" class="btn small link" @click="f.own[c.id].rows.push({ stock_item_id: 0, mode: 'add', qty: '', pct: '', only: '' })">＋ {{ t('kc.us.add_row') }}</button>
                <span v-if="c.base.length" class="muted">{{ t('kc.us.tpl_was', { text: c.base.map(lineText).join('；') }) }}</span></div>
            </template>
          </div>
        </div>
      </fieldset>
    </template>
  </section>
</template>

<style scoped>
.notes { margin-top: 14px; display: grid; gap: 8px; }
.notes h3 { margin: 0; }
.stock-count-fields { display: contents; }
.kinds { display: inline-flex; border: 1px solid var(--line); border-radius: 999px; padding: 3px; gap: 2px; justify-self: start; }
.kinds button { border: 0; background: none; padding: 6px 14px; border-radius: 999px; font: inherit; cursor: pointer; color: var(--muted); }
.kinds button.on { background: var(--brand); color: #fff; }
.kinds button:disabled { opacity: .5; cursor: not-allowed; }
.rrow { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.rrow select { flex: 1 1 140px; min-width: 0; }
.rrow .q { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
.rrow .q input { width: 90px; }
.sum { background: #faf6ef; border-radius: 8px; padding: 8px 10px; display: grid; gap: 2px; }
.extras { display: grid; gap: 4px; }
.ch { display: grid; gap: 4px; padding: 6px 0; border-top: 1px dashed var(--line); }
.chead { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.chead .grow { flex: 1; }
.tag { font-size: 11px; padding: 1px 6px; border-radius: 999px; background: #f1ede6; color: var(--muted); }
.tag.own { background: #fdecea; color: var(--brand); }
.warnline { color: var(--warn); }
.recipe { border: 0; padding: 0; margin: 0; min-width: 0; display: grid; gap: 8px; }
.recipe:disabled select, .recipe:disabled input { background: #f6f3ee; color: var(--ink, #2f1810); opacity: 1; }
.recipe:disabled .btn.danger, .recipe:disabled .chead .btn { display: none; }
.hqlock { background: #fbecc8; color: #6b4600; border-color: #ecd9bd; }
</style>
