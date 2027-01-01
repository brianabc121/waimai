<script setup lang="ts">
// The way into 汇率 from elsewhere (HL44): one small line, "今日汇率 1 人民币
// = 9.589 比索 ▲0.03%" (the big card's pair: 美元 in China), on the mall's
// home and on top of the news on a phone; card: the news' right column on a
// computer, 人民币, 美元 and 港币 with "更多汇率". Nothing where the platform
// turned the country's entry off (HL47); the page itself still opens.
import { computed, onActivated, onDeactivated, ref, watch } from 'vue'
import { t } from '../../i18n'
import { boardQuery, ccyName, changeClass, changeText, loadBoard, pairPath, sig, unitText, type RateBoard, type RateRow } from '../../rates'

const props = defineProps<{ card?: boolean }>()
const board = ref<RateBoard | null>(null)
let asked = 0
async function load() {
  const n = ++asked
  let b: RateBoard | null = null
  try { b = await loadBoard() } catch { /* no line */ }
  if (n === asked) board.value = b
}
// all that the board goes by: the language, the place, the country picked on
// the rates page, the plaza city; and again when the page kept alive (the
// news) is come back to
watch(boardQuery.bind(null, undefined), load, { immediate: true })
let left = false
onDeactivated(() => { left = true })
onActivated(() => { if (left) void load(); left = false })
const on = computed(() => !!board.value?.entry_on && !!board.value.hero)
const rows = computed<RateRow[]>(() => {
  const b = board.value
  if (!b?.hero) return []
  const more = ['USD', 'HKD', 'CNY'].map(c => b.rows.find(r => r.base === c)).filter((r): r is RateRow => !!r && r.base !== b.hero!.base)
  return [b.hero, ...more].slice(0, 3)
})
const line = (r: RateRow) => `${unitText(r.unit)} ${ccyName(r.base)} = ${sig(r.v * r.unit, 4)} ${ccyName(r.quote)}`
</script>

<template>
  <template v-if="on && board?.hero">
    <section v-if="props.card" class="card xr-stripcard" data-testid="rate-card">
      <header><b>{{ t('xr.today') }}</b><router-link to="/rates" class="link">{{ t('xr.more') }} ›</router-link></header>
      <router-link v-for="r in rows" :key="r.base" :to="pairPath(r.base, r.quote)" class="xr-sc-row">
        <span>{{ line(r) }}</span><span class="xr-chg" :class="changeClass(r.change)">{{ changeText(r.change) }}</span>
      </router-link>
    </section>
    <router-link v-else to="/rates" class="xr-strip" data-testid="rate-strip">
      <b>{{ t('xr.today') }}</b><span class="tx">{{ line(board.hero) }}</span>
      <span class="xr-chg" :class="changeClass(board.hero.change)">{{ changeText(board.hero.change) }}</span><i aria-hidden="true">›</i>
    </router-link>
  </template>
</template>

<style scoped>
.xr-strip { display: flex; align-items: center; gap: 8px; margin-top: 10px; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 0 10px; height: 38px; color: var(--ink); text-decoration: none; font-size: 13px; min-width: 0; --xr-red: #c62a1f; --xr-green: #16824a; --xr-flat: #8a7a6c; }
.xr-strip b { flex: none; color: var(--red); font-weight: 700; padding-inline-end: 8px; border-inline-end: 1px solid var(--line); line-height: 1; }
.xr-strip .tx { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-variant-numeric: tabular-nums; }
.xr-strip i { margin-inline-start: auto; font-style: normal; color: var(--muted); }
.xr-stripcard { display: grid; gap: 2px; --xr-red: #c62a1f; --xr-green: #16824a; --xr-flat: #8a7a6c; }
.xr-stripcard header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; }
.xr-stripcard header .link { color: var(--red); font-size: 13px; text-decoration: none; }
.xr-sc-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 6px 0; border-top: 1px solid var(--line); color: var(--ink); text-decoration: none; font-size: 13px; font-variant-numeric: tabular-nums; }
.xr-red { color: var(--xr-red); } .xr-green { color: var(--xr-green); } .xr-flat { color: var(--xr-flat); }
.xr-chg { flex: none; font-weight: 700; font-size: 12.5px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.xr-sc-row span:first-child { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
