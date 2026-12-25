<script setup lang="ts">
// 平台服务费 → 来源占比 (docs/PLATFORM_FEE_DESIGN.md Q5, §13.4): where each
// merchant's completed orders were placed, the last days against the days
// before. An order is charged by where it was placed and nothing is traced,
// so a merchant whose mall orders gave way to link orders is marked for a
// person to look at; nothing here changes what anyone is charged. The
// counts, the shares and the mark are the server's.
import { computed, onMounted, ref, watch } from 'vue'
import { getKept } from '../../api'
import { latest } from '../../retry'
import { extend, locale, money, t } from '../../i18n'
import KeptAt from '../KeptAt.vue'

extend({
  'ad.fee.src.hint': ['订单在哪里下的就按哪里的费率收，不追踪顾客是怎么找到店的。这一页看每个商户完成的订单是从哪里来的，近 {n} 天和再往前 {n} 天比。只是给人看的：标出来的商户不会被多收，也不会被停用。',
    'An order is charged by where it was placed; how the customer found the store is not traced. This page shows where each merchant\'s completed orders came from, the last {n} days against the {n} before. It is for a person to look at: a marked merchant is charged nothing more and is not stopped.'],
  'ad.fee.src.rule': ['标“要看一下”的规矩：前一段至少有 {min} 笔商城单，商城单在“商城单 + 店铺链接单”里的占比掉了 {pts} 个百分点或更多，同时店铺链接单变多了。',
    'A merchant is marked when it had at least {min} mall orders in the period before, the mall\'s share of its mall and store-link orders fell by {pts} points or more, and its store-link orders grew.'],
  'ad.fee.src.days': ['近 {n} 天', 'Last {n} days'], 'ad.fee.src.before': ['再往前 {n} 天', 'The {n} days before'],
  'ad.fee.src.watched': ['{n} 个要看一下', '{n} to look at'], 'ad.fee.src.watch': ['要看一下', 'Look at it'],
  'ad.fee.src.c.mall': ['商城单', 'Mall'], 'ad.fee.src.c.web': ['店铺链接单', 'Store link'], 'ad.fee.src.c.own': ['店里自己下的', 'By the store'],
  'ad.fee.src.c.apps': ['外卖平台', 'Delivery apps'], 'ad.fee.src.c.share': ['商城单占比', 'Mall share'], 'ad.fee.src.c.change': ['变化', 'Change'],
  'ad.fee.src.n': ['{n} 笔', '{n}'], 'ad.fee.src.down': ['降 {n} 点', 'Down {n} points'], 'ad.fee.src.up': ['升 {n} 点', 'Up {n} points'], 'ad.fee.src.same': ['没变', 'No change'],
  'ad.fee.src.none': ['这段时间没有完成的订单', 'No completed orders in these days'],
})

interface Count { mall: number; mall_amount: number; web: number; web_amount: number; own: number; apps: number; mall_share: number | null }
interface Row { merchant_id: number; merchant_name: string; stores: number; currency: string; now: Count; before: Count; drop: number | null; watch: boolean }
interface Board { days: number; rows: Row[]; watched: number; min_mall: number; drop_points: number }

const DAYS = [7, 30, 90]
const days = ref(30), q = ref('')
const board = ref<Board | null>(null), at = ref(''), busy = ref(false), error = ref('')
const query = () => `days=${days.value}` + (q.value.trim() ? `&q=${encodeURIComponent(q.value.trim())}` : '')
// asked: what the board shown was read with, and the file is of (review
// d70f746 F18-12); the newest pick wins, whichever answer comes last (F18-19)
const asked = ref(query()), reads = latest()
async function load(fresh = false) {
  const mine = reads.next(), by = query()
  error.value = ''; busy.value = true
  try { const r = await getKept<Board>('/admin/fees/sources?' + by, fresh); if (mine()) { board.value = r.data; at.value = r.at; asked.value = by } } catch (e) { if (mine()) error.value = (e as Error).message }
  if (mine()) busy.value = false
}
onMounted(() => load())
watch(days, () => load())
const file = computed(() => `/api/v1/admin/fees/sources?${asked.value}&format=xlsx&lang=${locale.value}`)
const share = (c: Count) => c.mall_share == null ? '—' : c.mall_share + '%'
const change = (r: Row) => r.drop == null ? '—' : r.drop > 0 ? t('ad.fee.src.down', { n: r.drop }) : r.drop < 0 ? t('ad.fee.src.up', { n: -r.drop }) : t('ad.fee.src.same')
</script>

<template>
  <div class="stack" data-testid="afee-sources-tab">
    <p class="muted small" style="margin:0">{{ t('ad.fee.src.hint', { n: days }) }}</p>
    <p v-if="board" class="muted small" style="margin:0" data-testid="afee-src-rule">{{ t('ad.fee.src.rule', { min: board.min_mall, pts: board.drop_points }) }}</p>
    <form class="row wrap" style="gap:8px;align-items:center" @submit.prevent="load()">
      <select v-model.number="days" data-testid="afee-src-days" style="width:auto"><option v-for="d in DAYS" :key="d" :value="d">{{ t('ad.fee.src.days', { n: d }) }}</option></select>
      <input v-model="q" :placeholder="t('ad.fee.search')" style="max-width:260px" data-testid="afee-src-q" />
      <button class="btn small">{{ t('ad.fee.go') }}</button>
      <span v-if="board?.watched" class="tag warn" data-testid="afee-src-watched">{{ t('ad.fee.src.watched', { n: board.watched }) }}</span>
      <span class="grow"></span>
      <KeptAt :at="at" :busy="busy" @refresh="load(true)" />
      <a class="btn small" :href="file" download data-testid="afee-src-file">{{ t('ad.fee.export') }}</a>
    </form>
    <div v-if="error" class="banner bad" data-testid="afee-src-error">{{ error }}</div>
    <div v-if="board" class="card" style="padding:0;overflow:auto">
      <table class="data" data-testid="afee-sources">
        <thead><tr><th>{{ t('ad.fee.c.merchant') }}</th><th></th><th class="r">{{ t('ad.fee.src.c.mall') }}</th><th class="r">{{ t('ad.fee.src.c.web') }}</th>
          <th class="r">{{ t('ad.fee.src.c.own') }}</th><th class="r">{{ t('ad.fee.src.c.apps') }}</th><th class="r">{{ t('ad.fee.src.c.share') }}</th>
          <th class="r">{{ t('ad.fee.src.c.change') }}</th></tr></thead>
        <tbody>
          <template v-for="r in board.rows" :key="r.merchant_id + r.currency">
            <tr data-testid="afee-source" :data-merchant="r.merchant_id" :data-watch="r.watch || null">
              <td rowspan="2"><b>{{ r.merchant_name }}</b> <span class="muted small">#{{ r.merchant_id }}</span>
                <span v-if="r.watch" class="tag warn" data-testid="afee-src-watch">{{ t('ad.fee.src.watch') }}</span>
                <div class="small muted">{{ r.currency }} · {{ t('ad.fee.c.stores', { n: r.stores }) }}</div></td>
              <td class="small muted">{{ t('ad.fee.src.days', { n: board.days }) }}</td>
              <td class="r" data-testid="afee-src-mall">{{ t('ad.fee.src.n', { n: r.now.mall }) }}<div class="small muted">{{ money(r.now.mall_amount, r.currency) }}</div></td>
              <td class="r" data-testid="afee-src-web">{{ t('ad.fee.src.n', { n: r.now.web }) }}<div class="small muted">{{ money(r.now.web_amount, r.currency) }}</div></td>
              <td class="r">{{ t('ad.fee.src.n', { n: r.now.own }) }}</td><td class="r">{{ t('ad.fee.src.n', { n: r.now.apps }) }}</td>
              <td class="r" data-testid="afee-src-share"><b>{{ share(r.now) }}</b></td>
              <td class="r" rowspan="2" data-testid="afee-src-change" :class="{ owe: r.watch }">{{ change(r) }}</td>
            </tr>
            <tr class="prev">
              <td class="small muted">{{ t('ad.fee.src.before', { n: board.days }) }}</td>
              <td class="r muted">{{ t('ad.fee.src.n', { n: r.before.mall }) }}<div class="small">{{ money(r.before.mall_amount, r.currency) }}</div></td>
              <td class="r muted">{{ t('ad.fee.src.n', { n: r.before.web }) }}<div class="small">{{ money(r.before.web_amount, r.currency) }}</div></td>
              <td class="r muted">{{ t('ad.fee.src.n', { n: r.before.own }) }}</td><td class="r muted">{{ t('ad.fee.src.n', { n: r.before.apps }) }}</td>
              <td class="r muted">{{ share(r.before) }}</td>
            </tr>
          </template>
          <tr v-if="!board.rows.length"><td colspan="8" class="muted" style="text-align:center;padding:24px">{{ t('ad.fee.src.none') }}</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.owe { color: #b8392a; font-weight: 600; }
tr.prev td { border-top: 0; padding-top: 0; }
</style>
