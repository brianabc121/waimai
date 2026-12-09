<script setup lang="ts">
// The item's 用料 (docs/INVENTORY_DESIGN.md §6.2–§6.4): not from stock, by
// the piece (the old 限量), or by recipe, per size, with what its choices
// add. The item form saves it after the item (save()).
import { computed, onMounted, reactive, ref } from 'vue'
import { get, put } from '../../api'
import { money, t } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli, type Channel, type ItemStockTab } from '../../stock'

interface Pick { id: number; name: string; unit: string; class: string }
const props = defineProps<{ base: string; itemId: number; cur: string }>()

const tab = ref<(ItemStockTab & { items: Pick[] }) | null>(null)
const error = ref('')
const f = reactive({ mode: '' as '' | 'count' | 'recipe', have: '', haveTouched: false, refill: '',
  rows: [] as { stock_item_id: number; spec_id: number | null; qty: string; only: Channel }[] })
let was = ''
const snap = () => JSON.stringify({ m: f.mode, r: f.rows, h: f.haveTouched ? f.have : null, f: f.refill })

async function load() {
  try {
    const v = await get<ItemStockTab & { items: Pick[] }>(`${props.base}/items/${props.itemId}/stock`)
    tab.value = v
    f.mode = v.mode
    f.have = v.mode === 'count' ? qtyNum(v.qty) : ''
    f.haveTouched = false
    f.refill = v.mode === 'count' && v.refill_to != null ? qtyNum(v.refill_to) : ''
    f.rows = v.lines.map(l => ({ stock_item_id: l.stock_item_id, spec_id: l.spec_id, qty: qtyNum(l.qty), only: l.only }))
    was = snap()
    error.value = ''
  } catch (e) { error.value = stockError(e) }
}
onMounted(load)

const specs = computed(() => (tab.value?.choices ?? []).filter(c => c.spec))
const extras = computed(() => (tab.value?.choices ?? []).filter(c => !c.spec && c.lines.length))
const unitOf = (id: number) => tab.value?.items.find(x => x.id === id)?.unit ?? ''
const specName = (k: string) => k === '' ? t('kc.us.all_specs') : specs.value.find(s => String(s.id) === k)?.name ?? k
const lineText = (l: { mode: string; qty: number; pct: number; name?: string; unit?: string }) =>
  l.mode === 'add' ? t('kc.us.add_qty', { qty: `${qtyText(l.qty, l.unit ?? '')} ${l.name ?? ''}` })
    : t('kc.us.adjust', { name: l.name ?? '', pct: (l.pct > 0 ? '+' : '') + l.pct + '%' })
function addRow() { f.rows.push({ stock_item_id: 0, spec_id: null, qty: '', only: '' }) }

// save writes the tab when it changed; the item form calls it after saving the item
async function save(): Promise<boolean> {
  if (!tab.value || snap() === was) return true
  const body = {
    mode: f.mode,
    qty: f.mode === 'count' && (f.haveTouched || tab.value.mode !== 'count') && f.have !== '' ? Math.max(0, Math.floor(Number(f.have))) : null,
    // 每天开店前自动补到 N 份 (今日限量, §6.4)
    refill_to: f.mode === 'count' && f.refill !== '' ? Math.max(0, Math.floor(Number(f.refill))) : null,
    lines: f.mode === 'recipe' ? f.rows.filter(r => r.stock_item_id && Number(r.qty) > 0)
      .map(r => ({ stock_item_id: r.stock_item_id, spec_id: r.spec_id, qty: toMilli(r.qty), yield_pct: null, only: r.only })) : [],
  }
  try { await put(`${props.base}/items/${props.itemId}/stock`, body); await load(); return true } catch (e) { error.value = stockError(e); return false }
}
defineExpose({ save })
</script>

<template>
  <section class="notes" data-testid="item-stock">
    <h3>{{ t('kc.us.title') }}</h3>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="tab">
      <div class="kinds" role="radiogroup" data-testid="item-stock-mode">
        <button type="button" role="radio" :aria-checked="f.mode === ''" :class="{ on: f.mode === '' }" data-mode="none" @click="f.mode = ''">{{ t('kc.us.none') }}</button>
        <button type="button" role="radio" :aria-checked="f.mode === 'count'" :class="{ on: f.mode === 'count' }" data-mode="count" @click="f.mode = 'count'">{{ t('kc.us.count') }}</button>
        <button type="button" role="radio" :aria-checked="f.mode === 'recipe'" :class="{ on: f.mode === 'recipe' }" data-mode="recipe" :disabled="!tab.enabled && f.mode !== 'recipe'"
          @click="f.mode = 'recipe'">{{ t('kc.us.recipe') }}</button>
      </div>
      <div v-if="!tab.enabled" class="small muted">{{ t('kc.us.recipe_off') }}</div>

      <template v-if="f.mode === 'count'">
        <div class="small muted">{{ t('kc.us.count_hint') }}</div>
        <label class="field"><span>{{ t('kc.us.have') }}</span>
          <input v-model="f.have" type="number" min="0" step="1" data-testid="item-stock-have" @input="f.haveTouched = true" /></label>
        <label class="field"><span>{{ t('kc.us.refill') }}</span>
          <input v-model="f.refill" type="number" min="0" step="1" :placeholder="t('kc.us.refill_ph')" data-testid="item-stock-refill" />
          <small class="muted">{{ t('kc.us.refill_hint') }}</small></label>
      </template>

      <template v-else-if="f.mode === 'recipe'">
        <div class="small muted">{{ t('kc.us.recipe_hint') }}</div>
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
        <button v-if="f.rows.length < 40" type="button" class="btn small" data-testid="item-stock-add" @click="addRow">＋ {{ t('kc.us.add_row') }}</button>
        <div v-if="tab.mode === 'recipe' && (tab.cost || tab.left)" class="sum small" data-testid="item-stock-sum">
          <div v-for="(c, k) in tab.cost ?? {}" :key="'c' + k" :data-spec="k">{{ t('kc.us.cost_spec', { spec: specName(String(k)), cost: money(c, cur) }) }}
            <span v-if="tab.left?.[k] != null" class="muted"> · {{ t('kc.us.left', { n: tab.left[k] }) }}</span></div>
          <template v-if="!tab.cost"><div v-for="(n, k) in tab.left ?? {}" :key="'l' + k">{{ specName(String(k)) }} · {{ t('kc.us.left', { n }) }}</div></template>
        </div>
        <div v-if="tab.no_price.length" class="small warnline">{{ t('kc.us.no_price', { names: tab.no_price.join('、') }) }}</div>
        <div v-if="extras.length" class="small extras">
          <b>{{ t('kc.us.choices') }}</b>
          <div v-for="c in extras" :key="c.id">{{ c.name }}：{{ c.lines.map(lineText).join('；') }}
            <span v-if="c.cost != null" class="muted"> · {{ money(c.cost, cur) }}</span></div>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
.notes { margin-top: 14px; display: grid; gap: 8px; }
.notes h3 { margin: 0; }
.kinds { display: inline-flex; border: 1px solid var(--line); border-radius: 999px; padding: 3px; gap: 2px; justify-self: start; }
.kinds button { border: 0; background: none; padding: 6px 14px; border-radius: 999px; font: inherit; cursor: pointer; color: var(--muted); }
.kinds button.on { background: var(--brand); color: #fff; }
.kinds button:disabled { opacity: .5; cursor: not-allowed; }
.rrow { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.rrow select { flex: 1 1 140px; min-width: 0; }
.rrow .q { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
.rrow .q input { width: 90px; }
.sum { background: #faf6ef; border-radius: 8px; padding: 8px 10px; display: grid; gap: 2px; }
.extras { display: grid; gap: 2px; }
.warnline { color: var(--warn); }
</style>
