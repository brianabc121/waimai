<script setup lang="ts">
// A forwarder's page as a customer looks it over before joining
// (docs/PARCEL_DESIGN.md §4.2, effect picture 02): what it is (checked by
// the platform, its warehouses, pickup points, the door), each line with its
// prices, real times and what it takes (a line opens its reference prices,
// worked out by the server), the rules (storage, extra services, what may
// not be sent: the platform's table for the country and the store's own),
// the real times of the last 90 days, the pickup points and the reviews.
// The store's page shows it for a store that only forwards; the member's
// page shows it under "lines". The pages never work out a price.
import { computed, ref, watch } from 'vue'
import { get } from '../../api'
import { money, t } from '../../i18n'
import { withTry } from '../../tryMode'
import { cbm, days, departText, extraName, goodsText, kg, lineName, nextText, perText, refLabel, ruleName, ruleNote, statsText, tierText,
  type ParcelLine, type ParcelStoreInfo, GOODS } from '../../parcel'

const props = defineProps<{ slug: string; info?: ParcelStoreInfo | null; join?: boolean }>()
const loaded = ref<ParcelStoreInfo | null>(null), error = ref('')
const s = computed(() => props.info ?? loaded.value)
watch(() => [props.slug, !!props.info], async () => {
  if (props.info) return
  try { loaded.value = await get<ParcelStoreInfo>(withTry(props.slug, `/stores/${props.slug}/parcel`)) } catch (e) { error.value = (e as Error).message }
}, { immediate: true })
const cur = computed(() => s.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const warehouses = computed(() => [...new Set((s.value?.lines ?? []).map(l => l.warehouse_name).filter(Boolean))])
const ICON: Record<string, string> = { air: '✈️', sea: '🚢', land: '🚚', express: '📦' }

// a line's price in one go: first weight, the cheapest tier, or by volume
function headline(l: ParcelLine): string {
  const p = l.plan
  if (p.calc === 'first_extra') return t('jy.h.first', { price: m(p.first_price), kg: kg(p.first_g) })
  if (p.calc === 'tiers') return t('jy.h.per_kg_from', { price: m(Math.min(...p.tiers.map(x => x.per_kg))) })
  return `${m(p.cbm_price)}/m³`
}
function detail(l: ParcelLine): string {
  const p = l.plan, out: string[] = []
  if (p.calc === 'first_extra') out.push(t('jy.h.extra', { kg: kg(p.extra_g), price: m(p.extra_price) }))
  else if (p.calc === 'tiers') {
    if (p.min_g) out.push(t('jy.h.min', { kg: kg(p.min_g) }))
    out.push(tierText(p.tiers, m))
  } else if (p.min_cc) out.push(t('jy.h.min', { kg: cbm(p.min_cc) }))
  if (p.divisor && p.calc !== 'volume') out.push(t('jy.h.divisor', { n: p.divisor }))
  out.push(departText(l.depart_days))
  return out.join(' · ')
}
const open = ref<ParcelLine | null>(null)
// every kind of goods, so a line that takes powder, brands or medicine shows it (review 5b80f72 F08-21)
const allGoods = GOODS

// the real times as bars: the median against the most days promised (the dark mark)
const timed = computed(() => (s.value?.lines ?? []).filter(l => l.stats?.median != null))
const scale = computed(() => Math.max(1, ...timed.value.map(l => Math.max(l.days_max, l.stats!.median!))) * 1.15)
const pct = (n: number) => `${Math.min(100, (n / scale.value) * 100)}%`
const rv = computed(() => s.value?.reviews)
const star = (n: number | undefined) => (n ?? 0).toFixed(1)
</script>

<template>
  <div class="ph-home" data-testid="parcel-home">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="s">
      <div class="facts">
        <span v-if="s.checked" class="tg ok" data-testid="ph-checked">✓ {{ t('jy.h.checked') }}</span>
        <span v-for="w in warehouses" :key="w" class="tg gold">{{ t('jy.h.warehouse', { name: w }) }}</span>
        <span v-if="s.points.length" class="tg">{{ t('jy.h.points_n', { n: s.points.length }) }}</span>
        <span v-if="s.door" class="tg">{{ t('jy.h.door_from', { fee: m(s.door.fee_from) }) }}</span>
        <span v-if="s.shipped_90" class="tg">{{ t('jy.h.shipped', { n: s.shipped_90 }) }}</span>
      </div>

      <!-- the lines -->
      <h3 class="sec">{{ t('jy.h.lines') }}</h3>
      <p v-if="!s.lines.length" class="muted small">{{ t('jy.h.no_lines') }}</p>
      <button v-for="l in s.lines" :key="l.id" class="card line" data-testid="ph-line" :data-line="l.name" @click="open = l">
        <div class="row between"><b><span class="ic">{{ ICON[l.mode] ?? '📦' }}</span>{{ lineName(l) }}</b><b class="price">{{ headline(l) }}</b></div>
        <div class="small muted">{{ detail(l) }}</div>
        <div class="small">{{ t('jy.h.promise', { days: days(l) }) }} · <span :class="l.stats?.median != null ? 'real' : 'muted'" data-testid="ph-stats">{{ statsText(l.stats) }}</span></div>
        <div class="tags"><span v-for="g in l.goods" :key="g" class="tg">{{ goodsText(g) }}</span>
          <span class="tg" :class="l.tax_included ? 'ok' : 'warn'">{{ t(l.tax_included ? 'jy.tax_in' : 'jy.tax_out') }}</span></div>
      </button>

      <!-- the rules -->
      <h3 class="sec">{{ t('jy.h.rules') }}</h3>
      <div class="card">
        <b>{{ t('jy.h.storage') }}</b>
        <div class="kv"><span class="muted">{{ t('jy.h.free') }}</span><span>{{ t('jy.h.free_days', { n: s.free_days }) }}</span></div>
        <div class="kv"><span class="muted">{{ t('jy.h.over') }}</span><span>{{ t('jy.h.per_day', { fee: m(s.per_day) }) }}</span></div>
        <div class="kv"><span class="muted">{{ t('jy.h.longest') }}</span><span>{{ t('jy.h.max_days', { n: s.max_days }) }}</span></div>
      </div>
      <div v-if="s.extras.length" class="card">
        <b>{{ t('jy.c.extras_list') }}</b>
        <div class="tags"><span v-for="x in s.extras" :key="x.id" class="tg">{{ extraName(x) }} {{ m(x.price) }} {{ perText(x.per) }}</span></div>
      </div>
      <div v-if="s.rules" class="card" data-testid="ph-rules">
        <b>{{ t('jy.r.title') }}</b>
        <div class="tags"><span v-for="r in s.rules.ban" :key="r.name" class="tg bad" :title="ruleNote(r)">{{ ruleName(r) }}</span></div>
        <p v-if="s.rules.limit.length" class="small muted">{{ t('jy.r.limit_lead') }}{{ s.rules.limit.map(ruleName).join('、') }}</p>
        <template v-if="s.rules.store.length">
          <div class="small"><b>{{ t('jy.r.store') }}</b></div>
          <div v-for="r in s.rules.store" :key="r.name" class="small" data-testid="ph-store-rule">· {{ r.name }}<span v-if="r.note" class="muted"> · {{ r.note }}</span></div>
        </template>
      </div>

      <!-- real times -->
      <div v-if="timed.length" class="card" data-testid="ph-times">
        <b>{{ t('jy.h.times') }}</b>
        <div v-for="l in timed" :key="l.id" class="bar">
          <span class="nm">{{ lineName(l) }}</span>
          <span class="track"><i :style="{ width: pct(l.stats!.median!) }"></i><em :style="{ left: pct(l.days_max) }"></em></span>
          <span class="small">{{ statsText(l.stats) }}</span>
        </div>
        <p class="small muted">{{ t('jy.h.times_note') }}</p>
      </div>

      <!-- pickup points and the door -->
      <template v-if="s.points.length || s.door">
        <h3 class="sec">{{ t('jy.c.points') }}</h3>
        <div v-for="p in s.points" :key="p.id" class="card small"><div><b>{{ p.name }}</b> · {{ p.address }}</div>
          <div class="muted">{{ p.hours }}<template v-if="p.phone"> · {{ p.phone }}</template> · {{ t('jy.c.o.keep', { n: p.keep_days }) }}</div></div>
        <div v-if="s.door" class="card small">{{ t('jy.h.door', { fee: m(s.door.fee_from) }) }}</div>
      </template>

      <div v-if="rv && rv.parcel" class="card revs" data-testid="ph-reviews">
        <b>{{ t('jy.rv.title') }}</b><span class="gold">★{{ star(rv.average) }}</span>
        <span>{{ t('jy.rv.speed') }} {{ star(rv.speed) }}</span><span>{{ t('jy.rv.packing') }} {{ star(rv.packaging) }}</span><span>{{ t('jy.rv.service') }} {{ star(rv.service) }}</span>
      </div>

      <div v-if="join" class="joinbar">
        <router-link class="btn primary block big" :to="`/me/parcels/${slug}?tab=${s.me ? 'parcels' : 'address'}`" data-testid="ph-join">
          {{ s.me ? t('jy.h.mine') : t('jy.h.join') }}</router-link>
      </div>
    </template>

    <!-- a line, opened -->
    <div v-if="open && s" class="sheet-mask" @click.self="open = null">
      <div class="sheet" data-testid="ph-line-sheet">
        <div class="sheet-head row between"><b>{{ ICON[open.mode] ?? '📦' }} {{ lineName(open) }}</b><button class="btn link" :aria-label="t('close')" @click="open = null">×</button></div>
        <div class="sheet-body">
          <p class="small muted">{{ open.warehouse_name }} · {{ t('jy.h.promise', { days: days(open) }) }} · {{ statsText(open.stats) }}</p>
          <div v-if="open.plan.calc === 'first_extra'">
            <div class="kv"><span>{{ t('jy.h.first_w', { kg: kg(open.plan.first_g) }) }}</span><b>{{ m(open.plan.first_price) }}</b></div>
            <div class="kv"><span>{{ t('jy.h.extra_w', { kg: kg(open.plan.extra_g) }) }}</span><b>{{ m(open.plan.extra_price) }}</b></div>
          </div>
          <div v-else-if="open.plan.calc === 'tiers'">
            <div v-for="(x, i) in open.plan.tiers" :key="i" class="kv"><span>{{ x.upto_g ? t('jy.h.upto', { kg: kg(x.upto_g) }) : t('jy.h.above', { kg: kg(open.plan.tiers[i - 1]?.upto_g ?? 0) }) }}</span><b>{{ m(x.per_kg) }}/kg</b></div>
          </div>
          <div v-else class="kv"><span>{{ t('jy.h.by_volume') }}</span><b>{{ m(open.plan.cbm_price) }}/m³</b></div>
          <div class="how small">
            <template v-if="open.plan.calc === 'volume'">{{ t('jy.h.how_volume', { min: cbm(open.plan.min_cc || 0) }) }}</template>
            <template v-else>{{ t('jy.h.how_weight', { n: open.plan.divisor || 6000 }) }}<br />{{ t('jy.h.how_step', { kg: kg(open.plan.step_g), min: kg(open.plan.min_g || open.plan.first_g || 0) }) }}</template>
          </div>
          <template v-if="open.refs?.length">
            <b class="sub">{{ t('jy.h.refs') }}</b>
            <div class="refs" data-testid="ph-refs"><div v-for="r in open.refs" :key="(r.g ?? 0) + '-' + (r.cc ?? 0)"><span class="muted small">{{ refLabel(r) }}</span><b>{{ m(r.total) }}</b></div></div>
          </template>
          <p v-if="open.plan.over_fee" class="small muted">{{ t('jy.h.over_fee', { kg: kg(open.plan.over_g), cm: open.plan.over_cm, fee: m(open.plan.over_fee) }) }}</p>
          <p v-if="open.fixed_fee" class="small muted">{{ open.fixed_name }} {{ m(open.fixed_fee) }}</p>
          <b class="sub">{{ t('jy.h.takes') }}</b>
          <div class="tags"><span v-for="g in allGoods" :key="g" class="tg" :class="open.goods.includes(g) ? 'ok' : 'no'">{{ goodsText(g) }}</span></div>
          <div class="kv"><span class="muted">{{ t('jy.h.customs') }}</span><span>{{ open.customs }} · {{ t(open.tax_included ? 'jy.tax_in' : 'jy.tax_out') }}</span></div>
          <div class="kv"><span class="muted">{{ t('jy.h.depart') }}</span><span>{{ departText(open.depart_days) }}<template v-if="open.next">；{{ nextText(open.next) }}</template></span></div>
          <div v-if="open.insure_bp && s.insurable" class="kv"><span class="muted">{{ t('jy.insure') }}</span><span>{{ t('jy.insure_rate', { pct: open.insure_bp / 100 + '%', min: m(open.insure_min) }) }}</span></div>
          <p class="small muted">{{ t('jy.h.est_note') }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ph-home { display: grid; gap: 10px; }
.facts, .tags { display: flex; flex-wrap: wrap; gap: 6px; }
.tg { font-size: 12px; padding: 2px 8px; border-radius: 6px; background: #f3ece2; color: var(--ink); }
.tg.ok { background: #e6f4ea; color: #1e7b3a; }
.tg.warn { background: #fdf0e0; color: #a15c07; }
.tg.bad { background: #fde8e6; color: var(--red); }
.tg.gold { background: #fff4dc; color: #8a5a00; border: 1px solid #f0d9a8; }
.tg.no { text-decoration: line-through; opacity: .55; }
.sec { font-size: 15px; font-weight: 600; margin: 6px 4px 0; }
.card { display: grid; gap: 6px; background: var(--paper, #fff); border: 0; border-radius: 12px; padding: 12px 14px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
.line { text-align: start; border: 0; font: inherit; color: inherit; cursor: pointer; }
.ic { margin-inline-end: 6px; }
.price { color: var(--red); white-space: nowrap; }
.real { color: #1e7b3a; font-weight: 600; }
.kv { display: flex; justify-content: space-between; gap: 12px; padding: 3px 0; }
.kv > :first-child { flex: none; max-width: 45%; }
.kv > :last-child { text-align: end; min-width: 0; }
.bar { display: grid; grid-template-columns: 6.5em minmax(0, 1fr) auto; gap: 8px; align-items: center; }
.nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.track { position: relative; height: 8px; border-radius: 4px; background: #efe5d6; }
.track i { position: absolute; inset-block: 0; inset-inline-start: 0; border-radius: 4px; background: var(--red); }
.track em { position: absolute; top: -4px; bottom: -4px; width: 2px; background: var(--ink); }
.revs { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: baseline; }
.gold { color: #c98a0b; font-weight: 600; }
.joinbar { position: sticky; bottom: calc(var(--tabbar-h, 0px) + 8px); }
.how { background: #faf4ea; border-radius: 8px; padding: 8px 10px; margin: 8px 0; line-height: 1.6; }
.sub { display: block; margin: 10px 0 6px; }
.refs { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; }
.refs > div { display: grid; justify-items: center; background: #faf4ea; border-radius: 8px; padding: 6px 2px; }
</style>
