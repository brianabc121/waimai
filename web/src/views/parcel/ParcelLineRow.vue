<script setup lang="ts">
// One line of a forwarder's page, "先估价" (docs/PARCEL_DESIGN.md §23): its
// name, the price the server sent for the weight picked or the parcel
// described (parcelPick.ts picks it), the cheapest and the quickest marked,
// its days and real times. On a phone a row; on a computer a row of the
// table, with the days, departures and what it takes in columns of their own.
import { computed } from 'vue'
import { money, t } from '../../i18n'
import { cbm, days, departText, goodsText, kg, lineName, planHead, planText, statsText, type ParcelLine } from '../../parcel'
import LineIcon from './LineIcon.vue'
import type { PickRow } from './parcelPick'

// quoted: the prices are the server's quote for a parcel the customer
// described; hit: the line tapped in the comparison this page was opened
// from; not: what the customer sends and this line does not take
const props = defineProps<{ l: ParcelLine; r: PickRow; cur: string; pc?: boolean; quoted?: boolean; tag?: 'button' | 'div'; hit?: boolean; not?: string[] }>()
const m = (v: number) => money(v, props.cur)

const headline = computed(() => planHead(props.l.plan, m))
const plan = computed(() => planText(props.l.plan, m))
const real = computed(() => props.l.stats?.median != null)
const tax = computed(() => t(props.l.tax_included ? 'jy.tax_in' : 'jy.tax_out'))
// the phone's second line: days, on time (or a new line), duties
const ds = computed(() => [days(props.l), real.value ? t('jy.h.on_time', { pct: props.l.stats!.on_time ?? 0 }) : t('jy.h.new_line'), tax.value].join(' · '))
const depart = computed(() => props.l.depart_days.length ? t('jy.h.depart_on', { days: departText(props.l.depart_days) }) : departText([]))
// under the price: how the server counted the parcel described, else the price list in short
const sub = computed(() => {
  const r = props.r, p = props.l.plan
  if (props.quoted) {
    // by volume: the box's own volume, and what it was counted as when the line's least raised it
    if (r.byVolume && r.cc != null) {
      if (r.boxCC && r.boxCC < r.cc && r.cc === p.min_cc) return t('jy.h.cc_min', { cc: cbm(r.boxCC), min: cbm(r.cc) })
      return r.boxCC && r.boxCC !== r.cc ? `${cbm(r.boxCC)} · ${t('jy.h.charged', { kg: cbm(r.cc) })}` : cbm(r.cc)
    }
    // by weight: what it is charged as, and which of the two weights that comes from (or the line's least)
    return r.chargeG != null ? t(r.least ? 'jy.h.w_least' : r.by === 'volume' ? 'jy.h.w_vol' : 'jy.h.w_act', { kg: kg(r.chargeG) }) : ''
  }
  return props.pc ? '' : headline.value
})
</script>

<template>
  <component :is="tag ?? 'button'" :type="(tag ?? 'button') === 'button' ? 'button' : undefined" class="lrow" :class="{ pc, hit, no: not?.length }" data-testid="ph-line" :data-line="l.name" :data-hit="hit ? 1 : undefined">
    <LineIcon :mode="l.mode" :calc="l.plan.calc" />
    <span class="nmc">
      <span class="nm">{{ lineName(l) }}<template v-if="!pc"><i v-if="r.fastest" class="bdg fast">{{ t('jy.h.fastest') }}</i><i v-if="r.cheapest" class="bdg best">{{ t('jy.h.cheapest') }}</i></template></span>
      <span class="ds" data-testid="ph-stats">{{ pc ? plan : ds }}</span>
      <span v-if="not?.length" class="ds nt" data-testid="ph-not">{{ t('jy.sh.not_take', { what: not.map(goodsText).join(' · ') }) }}</span>
    </span>
    <span class="pr" data-testid="ph-price">
      <template v-if="r.total != null"><b><small>{{ t('jy.h.about') }}</small>{{ m(r.total) }}</b><span v-if="sub">{{ sub }}</span></template>
      <template v-else-if="r.tooBig"><span class="dim">{{ t('jy.sh.too_big') }}</span></template>
      <template v-else-if="r.byVolume"><span class="dim">{{ t('jy.h.by_volume') }}</span><span v-if="r.from?.cc">{{ t('jy.h.cc_from', { cc: cbm(r.from.cc), price: m(r.from.total) }) }}</span></template>
      <template v-if="pc"><i v-if="r.fastest" class="bdg fast">{{ t('jy.h.fastest') }}</i><i v-if="r.cheapest" class="bdg best">{{ t('jy.h.cheapest') }}</i></template>
    </span>
    <span v-if="pc" class="tm"><b>{{ days(l) }}</b><span :class="real ? 'real' : 'muted'">{{ real ? statsText(l.stats) : t('jy.h.new_line') }}</span><span class="muted">{{ depart }}</span></span>
    <span v-if="pc" class="gd"><i v-for="g in l.goods" :key="g" class="tg">{{ goodsText(g) }}</i><i class="tg" :class="l.tax_included ? 'ok' : 'warn'">{{ tax }}</i></span>
    <span v-if="(tag ?? 'button') === 'button'" class="chev rtl-flip" aria-hidden="true">›</span>
  </component>
</template>

<style scoped>
.lrow { display: flex; align-items: center; gap: 10px; width: 100%; padding: 11px 0; border: 0; border-bottom: 1px solid #f1e6d6; background: none; font: inherit; color: inherit; text-align: start; cursor: pointer; }
div.lrow { cursor: default; }
.lrow:last-child { border-bottom: 0; }
/* the line the customer tapped in the comparison */
.lrow.hit { background: linear-gradient(90deg, rgba(251, 231, 179, .5), rgba(251, 231, 179, .25)); border-radius: 10px; margin: 0 -8px; padding-inline: 8px; width: calc(100% + 16px); }
.lrow.pc.hit { margin: 0; width: 100%; }
.lrow.no > * { opacity: .55; }
.ds.nt { color: #a15c07; font-weight: 600; }
.nmc { flex: 1; min-width: 0; display: grid; gap: 1px; }
.nm { font-size: 15px; font-weight: 700; display: flex; align-items: center; gap: 5px; flex-wrap: wrap; overflow-wrap: anywhere; }
.ds { font-size: 12px; color: var(--muted); }
.bdg { font-style: normal; font-size: 11px; font-weight: 600; line-height: 18px; border-radius: 5px; padding: 0 6px; white-space: nowrap; }
.bdg.fast { background: #fff3d6; color: #8a5a00; box-shadow: inset 0 0 0 1px #ecc97a; }
.bdg.best { background: var(--red); color: #fff6e3; }
.pr { flex: none; max-width: 48%; display: grid; justify-items: end; text-align: end; gap: 1px; }
.pr b { font-size: 19px; color: var(--red); line-height: 1.15; font-variant-numeric: tabular-nums; white-space: nowrap; }
.pr b small { font-size: 12px; font-weight: 600; margin-inline-end: 1px; }
.pr > span { font-size: 12px; color: var(--muted); }
.pr .dim { font-size: 14px; color: var(--muted); font-weight: 600; }
.chev { flex: none; color: #c4ad90; font-size: 18px; }
.tg { font-style: normal; font-size: 12px; padding: 1px 7px; border-radius: 5px; background: #f3e8d8; color: #6f5a4b; white-space: nowrap; line-height: 18px; }
.tg.ok { background: #e3f1ea; color: #1e7b3a; }
.tg.warn { background: #fdf0e0; color: #a15c07; }
.tm .real { color: #1e7b3a; }

/* the computer's table: line, price, days and departures, what it takes */
.lrow.pc { display: grid; grid-template-columns: 36px minmax(0, 1.6fr) minmax(0, .9fr) minmax(0, 1.1fr) minmax(0, 1fr) 16px; gap: 12px; padding: 16px 8px; border-radius: 10px; }
.lrow.pc:hover { background: #fbf4e8; }
.lrow.pc .nm { font-size: 16px; }
.lrow.pc .ds { font-size: 13px; }
.lrow.pc .pr { justify-items: start; text-align: start; max-width: none; }
.lrow.pc .pr b { font-size: 22px; }
.lrow.pc .pr .bdg { justify-self: start; margin-top: 2px; }
.tm { display: grid; gap: 1px; font-size: 12px; }
.tm b { font-size: 15px; }
.gd { display: flex; flex-wrap: wrap; gap: 5px; }
</style>
