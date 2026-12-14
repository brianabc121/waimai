<script setup lang="ts">
// 挂到商品 (docs/INVENTORY_DESIGN.md §27.19): a 成品 no good takes yet is
// sold as it is — a good of the store that takes nothing from stock yet is
// hung on it by the piece, each sale taking 1 base unit. Goods already
// taking stock (by recipe, by the piece, a head office good) are listed but
// changed on their own 用料.
import { onMounted, ref, watch } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { stockError, type SellGood, type StockItem, unitLabel } from '../../stock'

const props = defineProps<{ base: string; item: StockItem }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const q = ref(props.item.name)
const goods = ref<SellGood[] | null>(null)
const error = ref('')
const busy = ref(0)

let seq = 0
async function look() {
  const n = ++seq
  try {
    const v = await get<{ goods: SellGood[] }>(`${props.base}/stock/sell-goods?q=${encodeURIComponent(q.value.trim())}`)
    if (n === seq) goods.value = v.goods
  } catch (e) { error.value = stockError(e) }
}
onMounted(look)
let timer = 0
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(look, 250) })

async function hang(g: SellGood) {
  busy.value = g.id
  error.value = ''
  try {
    await post(`${props.base}/stock/items/${props.item.id}/sell`, { item_id: g.id })
    emit('saved')
  } catch (e) { error.value = stockError(e) } finally { busy.value = 0 }
}
const why = (g: SellGood) => g.hq ? t('kc.sl.hq', { name: g.name }) : g.mode === 'recipe' ? t('kc.sl.recipe', { name: g.name })
  : t('kc.sl.count', { name: g.name, stock: g.stock ?? '' })
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center" data-testid="stock-sell-sheet">
      <div class="sheet-head"><h2>{{ t('kc.sl.sheet', { name: item.name }) }}</h2></div>
      <div class="sheet-body stack">
        <div class="small muted">{{ t('kc.sl.sheet_hint', { unit: unitLabel(item.unit) }) }}</div>
        <div v-if="error" class="banner bad" data-testid="stock-sell-error">{{ error }}</div>
        <label class="ox-search"><input v-model="q" type="search" :placeholder="t('kc.sl.search')" data-testid="stock-sell-q" /></label>
        <div v-if="goods" class="list">
          <div v-for="g in goods" :key="g.id" class="row between" :data-good="g.name">
            <span><b>{{ g.name }}</b><small v-if="g.mode || g.hq" class="muted"> · {{ why(g) }}</small></span>
            <button v-if="!g.mode && !g.hq" type="button" class="btn small primary" :disabled="!!busy" data-testid="stock-sell-go"
              @click="hang(g)">{{ t('kc.sl.go') }}</button>
          </div>
          <div v-if="!goods.length" class="small muted">{{ t('kc.sl.none') }}</div>
        </div>
      </div>
      <div class="sheet-foot row"><button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.list { display: grid; gap: 6px; }
.list .row { gap: 8px; align-items: center; padding: 6px 0; border-bottom: 1px dashed var(--line); }
</style>
