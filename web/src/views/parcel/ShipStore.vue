<script setup lang="ts">
// One forwarder in 寄快递 (docs/MALL_LISTS_DESIGN.md §4.3, §5): who it is
// once, its lines a row each to compare, and by when to pay for the next
// departure. On a phone a card; on a computer a block of the table, the
// prices and the days under one another. A line opens the store's page with
// the same parcel priced (to). Every number is the server's.
import { computed, ref } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { locale, money, t } from '../../i18n'
import { cbm, days, departDay, departText, distText, goodsText, kg, lineName, paid, payBy, planText, type ShipOffer } from '../../parcel'
import LineIcon from './LineIcon.vue'
import { apart, counted, longWords, nextOf, type ShipGroup, type ShipMarks } from './shipList'

const props = defineProps<{ g: ShipGroup; marks: ShipMarks; weight: number; to: (line?: number) => RouteLocationRaw; pc?: boolean }>()
// more lines than these wait behind a button
const FEW = 3
const all = ref(false)
const lines = computed(() => all.value || props.g.lines.length <= FEW ? props.g.lines : props.g.lines.slice(0, FEW))
const rest = computed(() => props.g.lines.length - lines.value.length)

const o = computed(() => props.g.o)
const m = (v: number) => money(v, o.value.currency)
const letter = computed(() => [...o.value.store][0] ?? '?')
// under the name: the score, what it sent, the nearest pickup point and the door
const facts = computed(() => {
  const x = o.value, out: string[] = []
  if (x.shipped_90) out.push(t('jy.h.shipped', { n: x.shipped_90 }))
  if (x.point) out.push(t('jy.sh.pick', { where: [distText(x.point.distance_m), x.point.name].filter(Boolean).map(s => apart(s, locale.value)).join(' ') }))
  if (x.door) out.push(x.covers === false ? t('jy.sh.door_out') : t('jy.h.door_short', { fee: m(x.door.fee_from) }))
  return out
})
const badge = (x: ShipOffer) => x.line.id === props.marks.cheapest ? { k: 'best', text: t(props.marks.taxOnly ? 'jy.sh.cheapest_tax' : 'jy.h.cheapest') } : null
const real = (x: ShipOffer) => x.line.stats?.median == null ? ''
  : t('jy.sh.real_days', { n: Math.round(x.line.stats.median * 10) / 10, pct: x.line.stats.on_time ?? 0 })
const leaves = (x: ShipOffer) => x.line.depart_days.length ? t('jy.h.depart_on', { days: departText(x.line.depart_days) }) : departText([])
// how the price was counted, only when that is not the weight given
function how(x: ShipOffer): string {
  const c = counted(x, props.weight)
  if (!c) return ''
  return t('jy.sh.as_' + c.k, { v: apart(c.k === 'cc' || c.k === 'cc_least' ? cbm(c.v) : kg(c.v), locale.value) })
}
// the next departure to pay for; named when the lines wait for different ones
const next = computed(() => {
  const n = nextOf(props.g.lines)
  if (!n) return ''
  const at = { day: departDay(n.o.line.next!), by: payBy(n.o.line.next!) }
  return n.all ? paid('jy.sh.catch', at) : paid('jy.sh.catch_line', { ...at, line: lineName(n.o.line) })
})
const tags = (x: ShipOffer) => x.line.goods.filter(g => g !== 'general')
</script>

<template>
  <section class="of" :class="{ pc, long: longWords(locale) }" data-testid="ship-store" :data-slug="g.slug">
    <router-link :to="to()" class="who" data-testid="ship-store-head">
      <img v-if="o.logo" :src="o.logo" alt="" class="logo" loading="lazy" />
      <span v-else class="logo letter">{{ letter }}</span>
      <span class="g">
        <span class="nm"><b>{{ o.store }}</b><i v-if="o.new" class="new">{{ t('jy.sh.new_store') }}</i></span>
        <span class="about"><span v-if="o.rating" class="star">★ {{ o.rating.toFixed(1) }}<small v-if="o.reviews"> ({{ o.reviews }})</small></span><span v-for="f in facts" :key="f">{{ f }}</span></span>
      </span>
      <span v-if="pc" class="enter">{{ t('jy.sh.enter') }} <i class="rtl-flip">›</i></span>
      <span v-else class="go rtl-flip" aria-hidden="true">›</span>
    </router-link>

    <router-link v-for="x in lines" :key="x.line.id" :to="to(x.line.id)" class="ln" data-testid="ship-offer" :data-slug="g.slug" :data-line="x.line.name">
      <LineIcon :mode="x.line.mode" :calc="x.line.plan.calc" />
      <span class="nl">
        <span class="t"><b>{{ lineName(x.line) }}</b><i v-if="badge(x)" class="bdg best" data-testid="ship-cheapest">{{ badge(x)!.text }}</i><i v-if="x.line.id === marks.fastest" class="bdg fast" data-testid="ship-fastest">{{ t('jy.h.fastest') }}</i></span>
        <span v-if="pc" class="d">{{ planText(x.line.plan, m) }}</span>
        <span v-else class="d">{{ days(x.line) }} · {{ leaves(x) }}</span>
        <span v-if="!pc && real(x)" class="d real" data-testid="ship-real">{{ real(x) }}</span>
      </span>
      <template v-if="pc">
        <span class="c"><b>{{ days(x.line) }}</b><span :class="{ real: real(x) }">{{ real(x) || t('jy.h.new_line') }}</span></span>
        <span class="c"><template v-if="x.line.next"><span class="ink">{{ departDay(x.line.next) }}</span><span>{{ paid('jy.sh.pay_by', { by: payBy(x.line.next) }) }}</span></template><span v-else class="ink">{{ leaves(x) }}</span></span>
        <span class="tags"><i v-if="x.point">{{ t('jy.sh.f_pickup') }}</i><i v-if="x.door && x.covers !== false">{{ t('jy.sh.f_door') }}</i><i v-for="k in tags(x)" :key="k">{{ goodsText(k) }}</i></span>
      </template>
      <span class="pr">
        <b v-if="x.too_big" class="no" data-testid="ship-total">{{ t('jy.sh.too_big') }}</b>
        <b v-else-if="x.from" data-testid="ship-total">{{ t('jy.h.from', { price: m(x.total) }) }}</b>
        <b v-else data-testid="ship-total"><small>{{ t('jy.h.about') }}</small>{{ m(x.total) }}</b>
        <span class="p"><i :class="x.line.tax_included ? 'in' : 'out'" data-testid="ship-tax">{{ t(x.line.tax_included ? 'jy.tax_in' : 'jy.tax_out') }}</i><span v-if="x.from" class="how">{{ t('jy.sh.need_size') }}</span><span v-else-if="how(x)" class="how" data-testid="ship-how">{{ how(x) }}</span></span>
      </span>
    </router-link>
    <button v-if="rest" type="button" class="more" data-testid="ship-more" @click="all = true">{{ t('jy.sh.more_lines', { n: rest }) }}</button>

    <p v-if="!pc && next" class="nx" data-testid="ship-next">
      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 2" /></svg>{{ next }}</p>
  </section>
</template>

<style scoped>
.of { background: var(--paper); border-radius: 14px; padding: 12px 12px 4px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); min-width: 0; }
.who, .ln { color: inherit; text-decoration: none; display: flex; align-items: center; gap: 10px; border-bottom: 1px solid #f1e6d6; }
.who { padding-bottom: 10px; }
.logo { width: 38px; height: 38px; border-radius: 10px; object-fit: cover; flex: none; }
.letter { display: grid; place-items: center; background: #3a2a22; color: #f6d48a; font-weight: 700; font-size: 17px; }
.g { flex: 1; min-width: 0; display: grid; gap: 1px; }
.nm { display: flex; align-items: center; gap: 6px; min-width: 0; }
.nm b { font-size: 15px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.new { flex: none; font-style: normal; font-size: 11px; font-weight: 600; background: #f3e8d8; color: #7a5a2e; border-radius: 5px; padding: 0 5px; line-height: 17px; }
/* one line: what does not fit ends with … */
.about { font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.about > span + span::before { content: ' · '; }
.star { color: #c98a0b; font-weight: 600; }
.star small { font-weight: 400; color: var(--muted); font-size: 12px; }
.go { flex: none; color: #c4ad90; font-size: 18px; }
.ln { padding: 10px 0; }
.ln:last-child { border-bottom: 0; }
.nl { flex: 1; min-width: 0; display: grid; gap: 1px; }
.t { display: flex; flex-wrap: wrap; gap: 2px 5px; align-items: center; }
.t b { font-size: 14.5px; font-weight: 600; overflow-wrap: anywhere; }
.d { font-size: 12px; color: var(--muted); overflow-wrap: anywhere; }
.real { color: #1e7b3a; font-weight: 600; }
.bdg { font-style: normal; font-size: 11px; font-weight: 600; line-height: 18px; border-radius: 5px; padding: 0 6px; white-space: nowrap; }
.fast { background: #fff3d6; color: #8a5a00; box-shadow: inset 0 0 0 1px #ecc97a; }
.best { background: var(--red); color: #fff6e3; }
.pr { flex: none; max-width: 50%; display: grid; justify-items: end; text-align: end; }
.pr b { font-size: 18px; color: var(--red); line-height: 1.25; font-variant-numeric: tabular-nums; white-space: nowrap; }
.pr b small { font-size: 12px; font-weight: 600; }
.pr .no { font-size: 14px; color: var(--muted); font-weight: 600; }
.p { font-size: 12px; color: var(--muted); }
.p i { font-style: normal; }
.how::before { content: ' · '; }
.long .pr { max-width: 46%; }
.long .p { display: grid; justify-items: end; }
.long .how::before { content: none; }
.p .in { color: #1e7b3a; }
.p .out { color: #b3400a; font-weight: 600; }
.more { width: 100%; border: 0; background: none; padding: 9px 0; font: inherit; font-size: 13px; color: var(--red); cursor: pointer; }
.nx { display: flex; align-items: center; gap: 6px; font-size: 12px; color: #7a5a2e; background: #fdf5e4; margin: 0 -12px -4px; padding: 7px 12px; border-radius: 0 0 14px 14px; }
.nx svg { flex: none; }

/* the computer's table */
.of.pc { border: 1px solid var(--line); box-shadow: none; padding: 0; overflow: hidden; }
.of.pc .who { background: #fdf6ea; padding: 12px 18px; gap: 14px; border-bottom-color: var(--line); }
.pc .who:hover .enter { text-decoration: underline; }
.enter { flex: none; color: var(--red); font-size: 13.5px; font-weight: 600; }
.enter i { font-style: normal; }
.of.pc .about { font-size: 13px; }
.of.pc .ln { display: grid; grid-template-columns: var(--ship-cols); gap: 14px; padding: 13px 18px; }
.of.pc .ln:hover { background: #fdf8ee; }
.pc .t b { font-size: 15px; }
.pc .d { font-size: 12.5px; }
.c { display: grid; gap: 1px; font-size: 12.5px; color: var(--muted); min-width: 0; }
.c b { font-size: 15px; font-weight: 600; color: var(--ink); }
.c .ink { color: var(--ink); font-size: 14px; }
.c .real { color: #1e7b3a; }
.tags { display: flex; flex-wrap: wrap; gap: 5px; }
.tags i { font-style: normal; font-size: 12px; background: #f3e8d8; color: #6f5a4b; border-radius: 5px; padding: 1px 7px; line-height: 18px; }
.pc .pr { max-width: none; }
.pc .pr b { font-size: 20px; }
.of.pc .more { padding: 11px 0; }
</style>
