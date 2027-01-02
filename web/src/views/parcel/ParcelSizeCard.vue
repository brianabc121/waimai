<script setup lang="ts">
// The parcel a customer typed on a forwarder's page, weighed (docs/PARCEL_DESIGN.md
// §23): its volume, its volume weight and its weight side by side, the heavier
// one marked, and in words which of them each line charges. Forwarders charge
// the greater of the two, and without this the price of a big, light box reads
// as a mistake (brian 2027-01-02). Every number is the server's (StoreQuote);
// nothing is worked out here. Without a size it says what typing one shows.
import { computed } from 'vue'
import { t } from '../../i18n'
import { lineName, type ParcelLine, type StoreQuote } from '../../parcel'
import { num, sizeWords, volumeText as volume } from './sizeWords'

const props = defineProps<{ quote: StoreQuote | null; lines: ParcelLine[]; busy?: boolean }>()
const q = computed(() => props.quote?.sized ? props.quote : null)
const cc = computed(() => q.value?.cc ?? 0)
const split = computed(() => sizeWords(q.value ?? { assumed: false, sized: false, weight_g: 0, quotes: [] }, props.lines))
const w3 = (g: number) => split.value.w3(g)
// a volume weight a tile, one for each divisor the store's lines have
const tiles = computed(() => split.value.groups.filter(g => g.divisor > 0))
// lines of several stores (寄快递) may share a name: once is enough
const names = (ids: number[]) => [...new Set(ids.map(id => lineName(props.lines.find(l => l.id === id))))].join(' · ')
const byWeight = computed(() => split.value.groups.some(g => g.by === 'weight'))
const weightMark = computed(() => t(split.value.groups.some(g => g.by === 'weight' && split.value.heavier(g)) ? 'jy.h.sz_heavier' : 'jy.h.sz_used'))
// one sentence for the lines that count alike, named when there is more than one
const words = computed(() => {
  const s = split.value, out = s.groups.map(g => ({ who: names(g.ids), text: s.says(g) }))
  if (s.byVolume.length) out.push({ who: names(s.byVolume), text: t('jy.h.sz_by_cc', { cc: volume(cc.value) }) })
  return out
})
</script>

<template>
  <div v-if="q" class="sz" :class="{ busy }" data-testid="ph-size">
    <div class="szt">
      <div data-testid="ph-size-cc" :class="{ on: !split.groups.length }"><span>{{ t('jy.h.sz_vol') }}</span><b>{{ volume(cc) }}</b>
        <small><span>{{ q.l }}×{{ q.w }}×{{ q.h }}</span> <span v-if="cc >= 1000">= {{ num(cc) }} cm³</span></small></div>
      <div v-for="g in tiles" :key="g.divisor" data-testid="ph-size-volw" :class="{ on: g.by === 'volume' }"><span>{{ t('jy.h.sz_volw') }}</span><b>{{ w3(g.volumeG) }}</b>
        <small><span>{{ num(cc) }} cm³</span> <span>÷ {{ num(g.divisor) }}</span></small><i v-if="g.by === 'volume'">{{ t(q.weight_g ? 'jy.h.sz_heavier' : 'jy.h.sz_used') }}</i></div>
      <div data-testid="ph-size-weight" :class="{ on: byWeight }"><span>{{ t('jy.h.sz_act') }}</span><b>{{ q.weight_g ? w3(q.weight_g) : '—' }}</b>
        <small>{{ t('jy.h.sz_act_d') }}</small><i v-if="byWeight">{{ weightMark }}</i></div>
    </div>
    <p v-for="x in words" :key="x.who + x.text" data-testid="ph-size-says"><b v-if="words.length > 1">{{ x.who }}</b>{{ x.text }}</p>
    <p class="dim">{{ t('jy.h.sz_note') }}</p>
  </div>
  <p v-else class="szh" data-testid="ph-size-hint">{{ t('jy.h.sz_hint') }}</p>
</template>

<style scoped>
.sz { display: grid; gap: 6px; padding: 10px; border-radius: 12px; background: #faf4ea; transition: opacity .15s; }
.sz.busy { opacity: .55; }
.szt { display: grid; grid-template-columns: repeat(auto-fit, minmax(92px, 1fr)); gap: 8px; margin-bottom: 2px; }
.szt > div { display: grid; align-content: start; justify-items: start; gap: 1px; padding: 8px; border-radius: 10px; background: #fff; border: 1.5px solid #eadfce; min-width: 0; }
.szt > .on { border-color: var(--red); background: #fff8f4; }
.szt span { font-size: 12px; color: var(--muted); }
.szt b { font-size: 19px; line-height: 1.2; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.szt .on b { color: var(--red); }
.szt small > span { display: inline-block; font-size: inherit; }
.szt small { font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
/* numbers and their units read left to right in Arabic too */
.szt b, .szt small > span { direction: ltr; unicode-bidi: isolate; }
.szt i { margin-top: 3px; font-style: normal; font-size: 11px; font-weight: 600; line-height: 18px; padding: 0 5px; border-radius: 5px; background: var(--red); color: #fff6e3; }
.sz p { margin: 0; font-size: 13px; line-height: 1.5; }
.sz p b { margin-inline-end: 8px; }
.sz .dim { font-size: 12px; color: var(--muted); }
.szh { margin: 0; font-size: 12px; line-height: 1.5; color: var(--muted); }
@media (min-width: 1024px) {
  .szt { grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); }
  .szt > div { padding: 8px 12px; }
  .szt b { font-size: 21px; }
  .szt small { font-size: 12px; }
}
</style>
