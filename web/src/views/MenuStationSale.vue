<script setup lang="ts">
// 按工作台上下架 (docs/BULK_OFFSALE_DESIGN.md §13): the kitchen stations,
// who works each and, where the store clocks in, who is in now. Tick the
// stations: their goods are listed; 下架 ticks the ones on sale, 上架回来 the
// ones taken off here; untick what to keep and confirm (the goods page's
// bulk call, marked 按工作台上下架 in 上下架记录).
import { computed, onMounted, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { mn, t } from '../i18n'
import { hqErr } from '../hqMenu'
import { latest } from '../retry'
import { bulkResultText, bulkWhyText, type BulkResult } from '../menuPage'
import { type StationBrief, type StationGood, type StationGoods } from '../stationSale'

const props = defineProps<{ base: string }>()
const emit = defineEmits<{ changed: [] }>()

const v = ref<StationGoods | null>(null)
const picked = ref<Set<number>>(new Set())
const mode = ref<'unpublish' | 'publish'>('unpublish')
const ticked = ref<Set<number>>(new Set())
const error = ref('')
const busy = ref(false)
const result = ref<BulkResult | null>(null)

const tickable = (g: StationGood) => mode.value === 'unpublish' ? g.published && !g.hq_off && !g.must_sell : !g.published && !g.hq_off
const byDefault = (g: StationGood) => mode.value === 'unpublish' || g.off_here
// reset: the mode changed, every good ticked as the mode has it. Else a
// good already listed keeps the tick the manager left it with (one unticked
// to keep stays unticked when another station is picked, or after a
// confirm); only a new one is ticked as the mode has it (review 5b80f72
// F04-1). Only the latest answer is shown: a slower one of the stations
// picked before is dropped (F04-2).
// A reset whose answer was dropped for a later load is still owed: the next
// answer shown resets (the mode changed, then a station was ticked before the
// goods came back; review 21f1e0c F04-2).
const turn = latest()
let resetOwed = false
async function load(reset: boolean) {
  if (reset) resetOwed = true
  const mine = turn.next()
  try {
    const got = await get<StationGoods>(`${props.base}/items/station-goods?ids=${[...picked.value].join(',')}`)
    if (!mine()) return
    const fresh = resetOwed
    resetOwed = false
    const was = new Map(fresh ? [] : (v.value?.goods ?? []).map(g => [g.id, ticked.value.has(g.id)] as const))
    v.value = got
    ticked.value = new Set(got.goods.filter(g => tickable(g) && (was.has(g.id) ? was.get(g.id) : byDefault(g))).map(g => g.id))
    error.value = ''
  } catch (e) { if (mine()) error.value = hqErr(e) }
}
onMounted(() => load(true))
watch(picked, () => { result.value = null; void load(false) })
watch(mode, () => { result.value = null; void load(true) })

function pick(id: number) { const s = new Set(picked.value); s.has(id) ? s.delete(id) : s.add(id); picked.value = s }
const inCount = (s: StationBrief) => s.people.filter(p => p.in).length
const nobodyIn = (s: StationBrief) => !!v.value?.clocks && s.people.length > 0 && !inCount(s)
const stationName = (id: number) => { const s = v.value?.stations.find(x => x.id === id); return s ? mn(s) : '' }

const goods = computed(() => v.value?.goods ?? [])
const all = computed(() => goods.value.filter(tickable))
function tick(g: StationGood) {
  if (!tickable(g)) return
  const s = new Set(ticked.value)
  s.has(g.id) ? s.delete(g.id) : s.add(g.id)
  ticked.value = s
}
const nowText = (g: StationGood) => g.hq_off ? t('mx.sn.hq_off') : !g.published ? t(g.off_here ? 'mx.sn.off_here' : 'mx.sn.off') : g.sold_out ? t('mx.sn.sold') : t('mx.sn.on')
const nowTone = (g: StationGood) => !g.published || g.hq_off ? 'plain' : g.sold_out ? 'warn' : 'ok'

async function confirm() {
  const ids = [...ticked.value]
  if (!ids.length || busy.value) return
  busy.value = true; error.value = ''
  try {
    const r = await post<BulkResult>(`${props.base}/items/station-sale`, { item_ids: ids, station_ids: [...picked.value], action: mode.value })
    await load(false)
    result.value = r
    emit('changed')
  } catch (e) {
    error.value = hqErr(e)
    // a good moved to another station meanwhile: the list as it is now
    if (e instanceof ApiError && e.code === 'STATION_GOODS_CHANGED') await load(false).catch(() => {})
  } finally { busy.value = false }
}
</script>

<template>
  <section class="sn" data-testid="station-sale">
    <p class="ox-tip sn-tip">{{ t('mx.sn.tip') }}</p>
    <div v-if="error" class="banner bad" data-testid="station-sale-error">{{ error }}</div>
    <template v-if="v">
      <p v-if="!v.stations.length" class="banner info" data-testid="station-sale-none">{{ t('mx.sn.none') }}</p>
      <template v-else>
        <h3 class="sn-h">{{ t('mx.sn.pick') }}</h3>
        <div class="sn-stations">
          <label v-for="s in v.stations" :key="s.id" class="sn-st" :class="{ on: picked.has(s.id), alert: nobodyIn(s) }" :data-station="s.name">
            <input type="checkbox" :checked="picked.has(s.id)" data-act="pick" @change="pick(s.id)" />
            <div class="grow">
              <div class="row between"><b>{{ mn(s) }}</b>
                <span v-if="nobodyIn(s)" class="ox-pill bad" data-testid="station-nobody-in">{{ t('mx.sn.none_in') }}</span></div>
              <div class="small muted">{{ t('mx.sn.on_sale', { n: s.on_sale, m: s.goods }) }}</div>
              <div class="small sn-people">
                <template v-if="s.people.length">{{ t('mx.sn.people') }}<span v-for="(p, i) in s.people" :key="i" class="sn-p"
                  :class="v.clocks ? (p.in ? 'in' : 'out') : ''" :title="v.clocks ? t(p.in ? 'mx.sn.in' : 'mx.sn.out') : ''">{{ p.name }}<template
                  v-if="v.clocks">（{{ t(p.in ? 'mx.sn.in' : 'mx.sn.out') }}）</template></span></template>
                <span v-else class="muted">{{ t('mx.sn.nobody') }}</span></div>
            </div>
          </label>
        </div>

        <div class="seg light sn-mode" data-testid="station-sale-mode">
          <button :class="{ on: mode === 'unpublish' }" data-mode="unpublish" @click="mode = 'unpublish'">{{ t('mx.sn.mode_off') }}</button>
          <button :class="{ on: mode === 'publish' }" data-mode="publish" @click="mode = 'publish'">{{ t('mx.sn.mode_on') }}</button>
        </div>

        <div v-if="result" class="banner sn-result" :class="result.skipped.length ? 'warn' : 'ok'" data-testid="station-sale-result">
          <div><b>{{ bulkResultText(result) }}</b>
            <ul v-if="result.skipped.length" class="sn-skips">
              <li v-for="x in result.skipped" :key="x.id" :data-why="x.why"><b>{{ [x.code, x.name].filter(Boolean).join(' ') || '#' + x.id }}</b> —— {{ bulkWhyText(x) }}</li>
            </ul></div>
        </div>

        <p v-if="!picked.size" class="ox-empty" data-testid="station-sale-pick-first">{{ t('mx.sn.pick_first') }}</p>
        <p v-else-if="!goods.length" class="ox-empty" data-testid="station-sale-empty">{{ t('mx.sn.empty') }}</p>
        <template v-else>
          <p v-if="mode === 'publish'" class="small muted">{{ t('mx.sn.on_hint') }}</p>
          <div class="ox-scroll">
            <table class="data sn-table" data-testid="station-sale-list">
              <thead><tr><th class="sn-tick"></th><th>{{ t('mx.sn.col_good') }}</th><th>{{ t('mx.sn.col_station') }}</th>
                <th>{{ t('mx.sn.col_cat') }}</th><th>{{ t('mx.sn.col_now') }}</th></tr></thead>
              <tbody>
                <tr v-for="g in goods" :key="g.id" :data-good="g.name" :data-ticked="ticked.has(g.id) ? '1' : '0'" :class="{ off: !tickable(g) }" @click="tick(g)">
                  <td class="sn-tick"><input type="checkbox" :checked="ticked.has(g.id)" :disabled="!tickable(g)" :aria-label="g.name" @click.stop="tick(g)" /></td>
                  <td><span v-if="g.code" class="ox-code">{{ g.code }}</span> <b>{{ g.name }}</b>
                    <div v-if="mode === 'unpublish' && g.must_sell && g.published && !g.hq_off" class="small muted" data-testid="station-sale-must">🔒 {{ t('mx.sn.must') }}</div></td>
                  <td :data-label="t('mx.sn.col_station')">{{ stationName(g.station_id) }}</td>
                  <td :data-label="t('mx.sn.col_cat')">{{ g.category || '—' }}</td>
                  <td :data-label="t('mx.sn.col_now')"><span class="ox-pill" :class="nowTone(g)" data-testid="station-sale-now">{{ nowText(g) }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="sn-bar" data-testid="station-sale-bar">
            <b data-testid="station-sale-ticked">{{ t('mx.sn.ticked', { n: ticked.size }) }}</b>
            <button class="btn small link" data-act="all" :disabled="!all.length" @click="ticked = new Set(all.map(g => g.id))">{{ t('mx.sn.all') }}</button>
            <button class="btn small link" data-act="none" @click="ticked = new Set()">{{ t('mx.sn.clear') }}</button>
            <span class="grow"></span>
            <button class="btn primary" data-testid="station-sale-confirm" :disabled="!ticked.size || busy" @click="confirm">
              {{ t(mode === 'unpublish' ? 'mx.sn.confirm_off' : 'mx.sn.confirm_on', { n: ticked.size }) }}</button>
          </div>
        </template>
      </template>
    </template>
  </section>
</template>

<style scoped>
.sn { display: grid; gap: 12px; }
.sn-tip { margin: 0; }
.sn-h { margin: 4px 0 0; font-size: 15px; }
.sn-stations { display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 10px; }
.sn-st { display: flex; gap: 10px; align-items: flex-start; padding: 10px 12px; border: 1px solid var(--line); border-radius: 12px; background: #fff; cursor: pointer; }
.sn-st.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand) inset; }
.sn-st.alert { background: #fff6f4; }
.sn-st input { margin-top: 3px; }
.sn-people { margin-top: 4px; }
.sn-p + .sn-p::before { content: '、'; color: var(--muted); }
.sn-p.in { color: #2f7a2a; }
.sn-p.out { color: #b42318; }
.sn-mode { justify-self: start; }
.sn-table tbody tr { cursor: pointer; }
.sn-table tr.off { cursor: default; color: var(--muted); }
.sn-tick { width: 32px; }
.sn-result { display: flex; gap: 10px; }
.sn-skips { margin: 6px 0 0; padding-inline-start: 18px; }
.sn-bar { position: sticky; bottom: 0; display: flex; flex-wrap: wrap; gap: 10px; align-items: center; padding: 10px 12px;
  background: var(--card, #fff); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 -2px 10px rgb(0 0 0 / 6%); }
</style>
