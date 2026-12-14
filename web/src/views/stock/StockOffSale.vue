<script setup lang="ts">
// 下架用到它们的商品 (docs/INVENTORY_DESIGN.md 27.21): every good that takes
// any of the stock items ticked on the overview, as sold now. The ones on
// sale are ticked, except those that take it only through a choice; untick
// the ones to keep, then 确认下架 (the goods page's bulk 下架, marked 库存
// in 上下架记录, where they are put back on sale after the count).
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { can } from '../../session'
import { stockError } from '../../stock'
import { bulkResultText, bulkWhyText, type BulkResult } from '../../menuPage'
import { type GoodsUsing, type GoodUse, type GoodUsing } from '../../stockGoodsOff'

const props = defineProps<{ base: string; ids: number[] }>()
const emit = defineEmits<{ back: [] }>()

const may = can('menu.edit')
const v = ref<GoodsUsing | null>(null)
const error = ref('')
const busy = ref(false)
const result = ref<BulkResult | null>(null)
const ticked = ref<Set<number>>(new Set())

// what can be taken off sale here: on sale, not one head office has every store sell
const tickable = (g: GoodUsing) => may && g.published && !g.hq_off && !g.must_sell
async function load(fresh: boolean) {
  error.value = ''
  try {
    v.value = await get<GoodsUsing>(`${props.base}/stock/goods-using?ids=${props.ids.join(',')}`)
    if (fresh) ticked.value = new Set(v.value.goods.filter(g => tickable(g) && !g.choice_only).map(g => g.id))
  } catch (e) { error.value = stockError(e) }
}
onMounted(() => load(true))

const main = computed(() => v.value?.goods.filter(g => !g.choice_only) ?? [])
const extra = computed(() => v.value?.goods.filter(g => g.choice_only) ?? [])
const names = computed(() => (v.value?.items ?? []).map(x => x.name).join('、'))
const stockName = (id: number) => v.value?.items.find(x => x.id === id)?.name ?? ''
const useText = (u: GoodUse) => t('kc.gx.how.' + u.how, { name: stockName(u.stock_item_id), via: u.via ?? '' })
const nowText = (g: GoodUsing) => g.hq_off ? t('kc.gx.now.hq_off') : !g.published ? t('kc.gx.now.off') : g.sold_out ? t('kc.gx.now.sold') : t('kc.gx.now.on')
const nowTone = (g: GoodUsing) => !g.published || g.hq_off ? 'plain' : g.sold_out ? 'warn' : 'ok'

function tick(g: GoodUsing) {
  if (!tickable(g)) return
  const s = new Set(ticked.value)
  s.has(g.id) ? s.delete(g.id) : s.add(g.id)
  ticked.value = s
}
const all = computed(() => (v.value?.goods ?? []).filter(tickable))
function tickAll(on: boolean) { ticked.value = new Set(on ? all.value.map(g => g.id) : []) }

async function confirm() {
  const ids = [...ticked.value]
  if (!ids.length || busy.value) return
  busy.value = true; error.value = ''; result.value = null
  try {
    result.value = await post<BulkResult>(`${props.base}/stock/goods-off`, { item_ids: ids, stock_item_ids: props.ids })
    ticked.value = new Set()
    await load(false)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <section class="gx" data-testid="goods-off">
    <div v-if="error" class="banner bad" data-testid="goods-off-error">{{ error }}</div>
    <div v-if="result" class="banner gx-result" :class="result.skipped.length ? 'warn' : 'ok'" data-testid="goods-off-result">
      <div><b>{{ bulkResultText(result) }}</b>
        <ul v-if="result.skipped.length" class="gx-skips">
          <li v-for="x in result.skipped" :key="x.id" :data-why="x.why"><b>{{ [x.code, x.name].filter(Boolean).join(' ') || '#' + x.id }}</b> —— {{ bulkWhyText(x) }}</li>
        </ul>
        <p class="gx-after">{{ t('kc.gx.after') }} <RouterLink to="/merchant/menu?tab=log" data-testid="goods-off-log">{{ t('kc.gx.log') }}</RouterLink></p></div>
    </div>
    <p v-if="!may" class="banner warn" data-testid="goods-off-no-perm">{{ t('kc.gx.no_perm') }}</p>

    <template v-if="v">
      <div class="ox-panel">
        <div class="ox-panel-h"><h2 data-testid="goods-off-for">{{ t('kc.gx.for', { names }) }} <span class="n">{{ v.goods.length }}</span></h2></div>
        <p v-if="!v.goods.length" class="ox-empty" data-testid="goods-off-none">{{ t('kc.gx.none') }}</p>
        <div v-else class="ox-scroll">
          <table class="data gx-table" data-testid="goods-off-list">
            <thead><tr><th class="gx-tick"></th><th>{{ t('kc.gx.col_good') }}</th><th>{{ t('kc.gx.col_cat') }}</th>
              <th>{{ t('kc.gx.col_uses') }}</th><th>{{ t('kc.gx.col_now') }}</th></tr></thead>
            <tbody>
              <template v-for="(list, part) in [main, extra]" :key="part">
                <tr v-if="part === 1 && list.length" class="gx-part" data-testid="goods-off-choice">
                  <td colspan="5"><b>{{ t('kc.gx.choice_h') }}</b><div class="small muted">{{ t('kc.gx.choice_hint') }}</div></td></tr>
                <tr v-for="g in list" :key="g.id" :data-good="g.name" :data-ticked="ticked.has(g.id) ? '1' : '0'"
                  :class="{ off: !tickable(g) }" @click="tick(g)">
                  <td class="gx-tick"><input type="checkbox" :checked="ticked.has(g.id)" :disabled="!tickable(g)" :aria-label="g.name"
                    @click.stop="tick(g)" /></td>
                  <td><span v-if="g.code" class="ox-code">{{ g.code }}</span> <b>{{ g.name }}</b>
                    <div v-if="g.must_sell && g.published && !g.hq_off" class="small muted" data-testid="goods-off-must">🔒 {{ t('kc.gx.must') }}</div></td>
                  <td :data-label="t('kc.gx.col_cat')">{{ g.category || '—' }}</td>
                  <td :data-label="t('kc.gx.col_uses')"><div v-for="(u, i) in g.uses" :key="i" class="small" :data-how="u.how">{{ useText(u) }}</div></td>
                  <td :data-label="t('kc.gx.col_now')"><span class="ox-pill" :class="nowTone(g)" data-testid="goods-off-now">{{ nowText(g) }}</span></td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>

      <div class="gx-bar" data-testid="goods-off-bar">
        <button class="btn link small" data-testid="goods-off-back" @click="emit('back')">‹ {{ t('kc.gx.back') }}</button>
        <span class="grow"></span>
        <template v-if="may && all.length">
          <b data-testid="goods-off-ticked">{{ t('kc.gx.ticked', { n: ticked.size }) }}</b>
          <button class="btn small link" data-act="all" @click="tickAll(true)">{{ t('kc.gx.all') }}</button>
          <button class="btn small link" data-act="none" @click="tickAll(false)">{{ t('kc.gx.clear') }}</button>
          <button class="btn primary" data-testid="goods-off-confirm" :disabled="!ticked.size || busy" @click="confirm">
            {{ t('kc.gx.confirm', { n: ticked.size }) }}</button>
        </template>
      </div>
    </template>
  </section>
</template>

<style scoped>
.gx { display: grid; gap: 14px; }
.gx-table tbody tr { cursor: pointer; }
.gx-table tr.off { cursor: default; color: var(--muted); }
.gx-tick { width: 32px; }
.gx-part td { background: #faf6ee; }
.gx-result { display: flex; gap: 10px; }
.gx-skips { margin: 6px 0 0; padding-inline-start: 18px; }
.gx-after { margin: 6px 0 0; }
.gx-bar { position: sticky; bottom: 0; display: flex; flex-wrap: wrap; gap: 10px; align-items: center; padding: 10px 12px;
  background: var(--card, #fff); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 -2px 10px rgb(0 0 0 / 6%); }
</style>
