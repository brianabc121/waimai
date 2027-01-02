<script setup lang="ts">
// One line of a forwarder's page, "先估价" (docs/PARCEL_DESIGN.md §23): its
// name, the price the server sent for the weight picked or the parcel
// described (parcelPick.ts picks it), the cheapest and the quickest marked,
// its days and real times. On a phone a row; on a computer a row of the
// table, with the days, departures and what it takes in columns of their own.
import { computed } from 'vue'
import { money, t } from '../../i18n'
import { cbm, days, departText, goodsText, kg, lineName, statsText, tierText, type ParcelLine } from '../../parcel'
import type { PickRow } from './parcelPick'

// quoted: the prices are the server's quote for a parcel the customer described
const props = defineProps<{ l: ParcelLine; r: PickRow; cur: string; pc?: boolean; quoted?: boolean; tag?: 'button' | 'div' }>()
const m = (v: number) => money(v, props.cur)

// a line's price in one go: first weight, the cheapest tier, or by volume
const headline = computed(() => {
  const p = props.l.plan
  if (p.calc === 'first_extra') return t('jy.h.first', { price: m(p.first_price), kg: kg(p.first_g) })
  if (p.calc === 'tiers') return t('jy.h.per_kg_from', { price: m(Math.min(...p.tiers.map(x => x.per_kg))) })
  return `${m(p.cbm_price)}/m³`
})
// the whole price list in a line, for the computer's table
const plan = computed(() => {
  const p = props.l.plan, out = [headline.value]
  if (p.calc === 'first_extra') out.push(t('jy.h.extra', { kg: kg(p.extra_g), price: m(p.extra_price) }))
  else if (p.calc === 'tiers') {
    out.length = 0
    if (p.min_g) out.push(t('jy.h.min', { kg: kg(p.min_g) }))
    out.push(tierText(p.tiers, m))
  } else if (p.min_cc) out.push(t('jy.h.min', { kg: cbm(p.min_cc) }))
  return out.join(' · ')
})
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
const MODE_ICON: Record<string, string> = {
  air: 'M10.2 20.5 12 19l1.8 1.5v-1.6L12.6 17v-4.3l7.4 2.4v-1.8l-7.4-4.6V4.6c0-.9-.3-1.6-.6-1.6s-.6.7-.6 1.6v4.1L4 13.3v1.8l7.4-2.4V17l-1.2 1.9z',
  sea: 'M3 17.5c1.6 1.3 3.2 1.3 4.5 0 1.3 1.3 2.9 1.3 4.5 0 1.3 1.3 2.9 1.3 4.5 0 1.3 1.3 2.9 1.3 4.5 0M5 15l-1-4h16l-1 4M7 11V7h10v4M10 7V4.5h4V7',
  land: 'M2.5 6.5h11v9h-11zM13.5 9.5h4l3 3v3h-7M6.5 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6zM17 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6z',
  express: 'M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5zM3.5 7.5 12 12l8.5-4.5M12 12v9',
}
const icon = computed(() => props.l.plan.calc === 'volume' ? MODE_ICON.express : MODE_ICON[props.l.mode] ?? MODE_ICON.express)
const tone = computed(() => props.l.plan.calc === 'volume' ? 'big' : props.l.mode === 'sea' ? 'sea' : props.l.mode === 'air' ? 'air' : 'big')
</script>

<template>
  <component :is="tag ?? 'button'" :type="(tag ?? 'button') === 'button' ? 'button' : undefined" class="lrow" :class="{ pc }" data-testid="ph-line" :data-line="l.name">
    <span class="mi" :class="tone" aria-hidden="true">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path :d="icon" /></svg></span>
    <span class="nmc">
      <span class="nm">{{ lineName(l) }}<template v-if="!pc"><i v-if="r.fastest" class="bdg fast">{{ t('jy.h.fastest') }}</i><i v-if="r.cheapest" class="bdg best">{{ t('jy.h.cheapest') }}</i></template></span>
      <span class="ds" data-testid="ph-stats">{{ pc ? plan : ds }}</span>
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
.mi { width: 36px; height: 36px; border-radius: 11px; display: grid; place-items: center; flex: none; }
.mi.air { background: #fdecea; color: var(--red); }
.mi.sea { background: #e7eef5; color: #2f5d86; }
.mi.big { background: #efe6d6; color: #7a5a2e; }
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
