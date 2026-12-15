<script setup lang="ts">
// What a head office good takes from stock (docs/CHAIN_DESIGN.md §7.7), as a
// store's 用料 tab (stock/ItemStock.vue) but written at the head office: not
// at all; by the piece, as a stock item of the merchant's or as its own (one
// for the chain, each store its own quantity); or by recipe, per spec of its
// 选规格 templates, with its own rows for a template choice where it takes
// other than the template says. Handed down with the good, locked at the
// stores.
import { computed, onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { optForm, type HQStockForm } from '../../hqItems'
import { qtyText, type Channel, type OptionStockRow, unitLabel } from '../../stock'
import type { OptionTemplate } from '../../types'

interface Pick { id: number; name: string; unit: string; class: string; no_piece?: boolean }
const props = defineProps<{ base: string; templates: OptionTemplate[] }>()
const f = defineModel<HQStockForm>({ required: true })

const picks = ref<Pick[]>([])
const error = ref('')
onMounted(async () => {
  try { picks.value = (await get<{ items: Pick[] }>(`${props.base}/stock-picks`)).items } catch (e) { error.value = (e as Error).message }
})
const pick = (id: number) => picks.value.find(x => x.id === id)
const unitOf = (id: number) => unitLabel(pick(id)?.unit)
// the specs it is made in, and the choices of its other templates
const specs = computed(() => props.templates.filter(x => x.purpose === 'spec').flatMap(x => x.items.filter(i => i.active)))
const extras = computed(() => props.templates.filter(x => x.purpose === 'addon' || x.purpose === 'flavor')
  .flatMap(x => x.items.filter(i => i.active).map(i => ({ ...i, tpl: x.name }))))
const lineText = (l: OptionStockRow) => {
  const name = pick(l.stock_item_id)?.name ?? '—'
  return l.mode === 'add' ? t('kc.us.add_qty', { qty: `${qtyText(l.qty, unitOf(l.stock_item_id))} ${name}` })
    : t('kc.us.adjust', { name, pct: (l.pct > 0 ? '+' : '') + l.pct + '%' })
}
const ONLY = ['', 'takeout', 'dine_in'] as const satisfies readonly Channel[]
function own(id: number, base: OptionStockRow[]) { f.value.own[id] = optForm(base) }
function back(id: number) { delete f.value.own[id] }
</script>

<template>
  <div class="hq-st" data-testid="hq-item-stock">
    <div class="field"><span>{{ t('kc.us.title') }}</span><small class="muted">{{ t('ls.ie.stock_hint') }}</small></div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div class="hq-seg" role="radiogroup" data-testid="hq-item-stock-mode">
      <button type="button" :class="{ on: f.mode === '' }" data-mode="none" @click="f.mode = ''">{{ t('kc.us.none') }}</button>
      <button type="button" :class="{ on: f.mode === 'count' }" data-mode="count" @click="f.mode = 'count'">{{ t('kc.us.count') }}</button>
      <button type="button" :class="{ on: f.mode === 'recipe' }" data-mode="recipe" @click="f.mode = 'recipe'">{{ t('kc.us.recipe') }}</button>
    </div>
    <small v-if="f.mode === ''" class="muted">{{ t('ls.ie.stock_none') }}</small>

    <template v-else-if="f.mode === 'count'">
      <label class="field"><span>{{ t('ls.ie.stock_item') }}</span>
        <select v-model.number="f.stock_item_id" data-testid="hq-item-stock-item">
          <option :value="0">{{ t('ls.ie.stock_own') }}</option>
          <option v-for="x in picks.filter(p => !p.no_piece || p.id === f.stock_item_id)" :key="x.id" :value="x.id">{{ x.name }}</option>
        </select></label>
      <small class="muted">{{ t('ls.ie.stock_count') }}</small>
    </template>

    <template v-else>
      <small class="muted">{{ t('kc.us.recipe_hint') }} · {{ t('ls.ie.stock_off') }}</small>
      <div v-for="(r, i) in f.rows" :key="i" class="hq-st-row" data-testid="hq-item-stock-row">
        <select v-model.number="r.stock_item_id" data-testid="hq-item-stock-pick"><option :value="0" disabled>{{ t('kc.it.pick') }}</option>
          <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
        <span class="q"><input v-model="r.qty" type="number" min="0" step="any" :aria-label="t('kc.us.per')" data-testid="hq-item-stock-qty" /> {{ unitOf(r.stock_item_id) }}</span>
        <select v-if="specs.length" v-model="r.spec_id" data-testid="hq-item-stock-spec"><option :value="null">{{ t('kc.us.all_specs') }}</option>
          <option v-for="s in specs" :key="s.id" :value="s.id">{{ s.name }}</option></select>
        <select v-model="r.only"><option v-for="o in ONLY" :key="o" :value="o">{{ t('kc.us.only.' + o) }}</option></select>
        <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.rows.splice(i, 1)">×</button>
      </div>
      <button v-if="f.rows.length < 40" type="button" class="btn small" data-testid="hq-item-stock-add"
        @click="f.rows.push({ stock_item_id: 0, spec_id: null, qty: '', only: '' })">＋ {{ t('kc.us.add_row') }}</button>

      <div v-if="extras.length" class="hq-st-ch small" data-testid="hq-item-stock-choices">
        <b>{{ t('kc.us.choices') }}</b>
        <span class="muted">{{ t('kc.us.choices_hint') }} · {{ t('ls.ie.stock_tpl') }}</span>
        <div v-for="c in extras" :key="c.id" class="hq-st-c" :data-choice="c.name">
          <div class="hq-st-h"><span>{{ c.name }} <small class="muted">{{ c.tpl }}</small></span>
            <span class="tag" :class="{ own: f.own[c.id] }">{{ t(f.own[c.id] ? 'kc.us.own_tag' : 'kc.us.from_tpl') }}</span>
            <span v-if="!f.own[c.id]" class="muted">{{ c.stock?.length ? c.stock.map(lineText).join('；') : t('kc.us.takes_none') }}</span>
            <span class="grow"></span>
            <button v-if="!f.own[c.id]" type="button" class="btn small link" data-testid="hq-item-stock-own" @click="own(c.id, c.stock ?? [])">{{ t('kc.us.own_btn') }}</button>
            <button v-else type="button" class="btn small link" @click="back(c.id)">{{ t('kc.us.own_back') }}</button>
          </div>
          <template v-if="f.own[c.id]">
            <div v-for="(r, i) in f.own[c.id]" :key="i" class="hq-st-row" data-testid="hq-item-stock-own-row">
              <select v-model="r.mode"><option value="add">{{ t('kc.ts.add') }}</option><option value="adjust">{{ t('kc.ts.adjust') }}</option></select>
              <select v-model.number="r.stock_item_id" data-testid="hq-item-stock-own-pick"><option :value="0" disabled>{{ t('kc.it.pick') }}</option>
                <option v-for="x in picks" :key="x.id" :value="x.id">{{ x.name }}</option></select>
              <span v-if="r.mode === 'add'" class="q"><input v-model="r.qty" type="number" min="0" step="any" :aria-label="t('kc.us.per')" data-testid="hq-item-stock-own-qty" /> {{ unitOf(r.stock_item_id) }}</span>
              <span v-else class="q"><input v-model="r.pct" type="number" min="-100" max="100" step="1" :aria-label="t('kc.ts.adjust')" /> %</span>
              <select v-model="r.only"><option v-for="o in ONLY" :key="o" :value="o">{{ t('kc.us.only.' + o) }}</option></select>
              <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.own[c.id].splice(i, 1)">×</button>
            </div>
            <div class="hq-st-h"><button v-if="f.own[c.id].length < 10" type="button" class="btn small link"
              @click="f.own[c.id].push({ stock_item_id: 0, mode: 'add', qty: '', pct: '', only: '' })">＋ {{ t('kc.us.add_row') }}</button>
              <span v-if="c.stock?.length" class="muted">{{ t('kc.us.tpl_was', { text: c.stock.map(lineText).join('；') }) }}</span></div>
          </template>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.hq-st { display: grid; gap: 8px; border-top: 1px solid var(--line); padding-top: 10px; }
.hq-st-row { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.hq-st-row select { flex: 1 1 120px; min-width: 0; }
.hq-st-row .q { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
.hq-st-row .q input { width: 80px; }
.hq-st-ch { display: grid; gap: 4px; }
.hq-st-c { display: grid; gap: 4px; padding: 6px 0; border-top: 1px dashed var(--line); }
.hq-st-h { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.hq-st-h .grow { flex: 1; }
.tag { font-size: 11px; padding: 1px 6px; border-radius: 999px; background: #f1ede6; color: var(--muted); }
.tag.own { background: #fdecea; color: var(--brand); }
</style>
