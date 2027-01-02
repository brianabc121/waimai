<script setup lang="ts">
// A store of 到店服务 (docs/MALL_LISTS_DESIGN.md §2.2): what it does, for how
// long and how much, and when it is free next. A tap on a time opens the
// booking page with the service and the time picked; anywhere else, the
// store's page. Classes say the seats left, a place with tables how many are
// free now. At a place for ads it is the same card marked “广告 ⓘ”, seen and
// opened sent back (src/tgAd.ts): a time tapped opens the ad too (LB6).
import { computed, defineAsyncComponent, ref } from 'vue'
import { money, pick, t } from '../../i18n'
import { distanceText } from '../../mall'
import { bookPath, storePath } from '../../site'
import { adOpened, vAdSeen } from '../../tgAd'
import { kindIcon, KINDS, lengthText, marked, weekday, type MallService, type ServiceLine } from './serviceList'
// the box opens on a tap: its code and texts come then, not with the list
const AdWhy = defineAsyncComponent(() => import('./AdWhy.vue'))

const props = defineProps<{ store: MallService; q?: string }>()
const s = computed(() => props.store)
const named = (x: { name: string; name_en: string; name_tr?: string }) => x.name_tr || pick(x.name, x.name_en)
const why = ref(false)
function opened() { if (s.value.ad) adOpened(s.value.ad.token) }

const pic = computed(() => s.value.cover_url || s.value.logo_url)
const look = computed(() => (KINDS[s.value.industry] ?? KINDS.service).look)
const people = computed(() => !s.value.staff ? '' : s.value.staff_word
  ? t('bk.ms.staff_as', { n: s.value.staff, word: s.value.staff_word }) : t('bk.ms.staff', { n: s.value.staff }))
const long = (l: ServiceLine) => l.table ? t('bk.ms.every', { len: lengthText(l.minutes) }) : lengthText(l.minutes)

// ---- the strip at the foot ----
const lead = computed(() => s.value.lines[0])
const near = computed(() => s.value.in_days === 0 ? 'today' : 'tomorrow')
const book = (time?: string) => ({ path: bookPath(s.value.slug), query: { s: String(lead.value?.id ?? ''),
  ...(time ? { day: s.value.day, t: time } : {}), ...(s.value.where === 'home' ? { where: 'home' } : {}) } })
const timetable = computed(() => ({ path: storePath(s.value.slug), query: { tab: 'classes', ...(s.value.day ? { day: s.value.day } : {}) } }))
const strip = computed(() => {
  const x = s.value, v = x.venue
  if (x.paused) return { kind: 'no', label: t('bk.ms.paused') }
  if (x.times.length) return { kind: near.value, label: t((x.where === 'home' ? 'bk.ms.home_' : 'bk.ms.') + near.value), more: t('bk.ms.more'), to: book() }
  if (x.classes.length) {
    return { kind: near.value, label: x.in_days > 1 ? t('bk.ms.class_day', { day: weekday(x.day) }) : t('bk.ms.class_' + near.value), more: t('bk.ms.more'), to: timetable.value }
  }
  if (v) {
    return { kind: v.open && v.free ? 'today' : 'no', label: t('bk.ms.walk_in'), note: !v.open
      ? t(v.tomorrow ? 'ml.opens_tomorrow' : 'ml.opens_today', { t: v.opens_at ?? '' }) : v.free ? t('bk.ms.tables', { n: v.free }) : t('bk.ms.tables_none') }
  }
  if (lead.value?.class) return { kind: 'no', label: x.looked ? t('bk.ms.class_none') : '', more: t('bk.ms.timetable'), to: timetable.value }
  return { kind: 'no', label: x.looked ? t('bk.ms.full') : '', more: t(x.looked ? 'bk.ms.later' : 'bk.ms.look'), to: book() }
})
</script>

<template>
  <article v-ad-seen="s.ad?.token" class="sc" data-testid="mall-service" :data-slug="s.slug" :data-ad="s.ad ? '1' : undefined" @click="opened">
    <div class="pic" :class="'l-' + look" :style="pic ? { backgroundImage: `url(${pic})` } : {}"><span v-if="!pic" aria-hidden="true">{{ kindIcon(s.industry) }}</span></div>
    <div class="info">
      <h3><span v-if="s.ad" class="ad" role="button" tabindex="0" :aria-label="t('tg.ad.why')" data-testid="mall-ad" @click.prevent.stop="why = true"
          @keydown.enter.prevent.stop="why = true">{{ t('tg.ad.label') }}<i aria-hidden="true">i</i></span>
        <router-link :to="storePath(s.slug)" class="nm" dir="auto" data-fit><template v-for="(p, i) in marked(named(s), q ?? '')" :key="i"><mark v-if="p.on">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template></router-link>
        <span v-if="s.new" class="new">{{ t('ml.new') }}</span>
        <span class="km" dir="auto">{{ s.distance_m != null ? distanceText(s.distance_m) : s.district || s.city }}</span></h3>
      <div class="ms"><span v-if="s.rating != null" class="star">★ {{ s.rating.toFixed(1) }}</span>
        <span v-if="s.reviews">{{ t('bk.ms.reviews', { n: s.reviews }) }}</span>
        <span>{{ t('su.t.' + s.industry) }}</span>
        <span v-if="s.home" class="home" data-testid="mall-service-home">{{ t(s.visit ? 'hv.mall_both' : 'hv.at_home') }}</span>
        <span v-if="people">{{ people }}</span>
        <span v-if="s.licensed.length" class="lic" :title="s.licensed.join('、')">✓ {{ t('bk.ms.f_licensed') }}</span></div>
      <div v-for="(l, i) in s.lines" :key="i" class="sv" data-testid="mall-service-line">
        <span class="sn" dir="auto"><template v-for="(p, j) in marked(named(l), q ?? '')" :key="j"><mark v-if="p.on">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template></span>
        <small>{{ long(l) }}</small><b>{{ money(l.price, s.currency) }}<small v-if="l.from">{{ t('bk.ms.up') }}</small></b></div>
    </div>
    <div class="slots" :class="strip.kind" data-testid="mall-service-strip">
      <div class="row" :class="{ one: s.times.length || s.classes.length }">
        <span v-if="strip.label" class="lb">{{ strip.label }}</span>
        <router-link v-for="x in s.times" :key="x" :to="book(x)" class="tm" data-testid="mall-service-time">{{ x }}</router-link>
        <router-link v-for="c in s.classes" :key="c.id" :to="timetable" class="tm" data-testid="mall-service-class">{{ c.at }} <small>{{ t('bk.ms.left', { n: c.left }) }}</small></router-link>
        <span v-if="strip.note" class="tm" data-testid="mall-service-tables">{{ strip.note }}</span>
      </div>
      <router-link v-if="strip.to" :to="strip.to" class="more">{{ strip.more }} <i aria-hidden="true">›</i></router-link>
    </div>
    <AdWhy v-if="why && s.ad" :ad="s.ad" @click.stop @close="why = false" />
  </article>
</template>

<style scoped>
.sc { position: relative; background: var(--paper); border: 1px solid var(--line); border-radius: 14px; padding: 12px; display: grid; grid-template-columns: 92px minmax(0, 1fr); gap: 10px 12px; color: var(--ink); min-width: 0; }
.pic { width: 92px; height: 92px; border-radius: 11px; display: grid; place-items: center; font-size: 44px; line-height: 1; background-size: cover; background-position: center; }
.l-o { background-color: #eecaa6; } .l-b { background-color: #cbd6ea; } .l-g { background-color: #c6e3d0; } .l-t { background-color: #b3d5c8; } .l-p { background-color: #f6cfd6; } .l-s { background-color: #e5d8c0; }
.info { min-width: 0; }
h3 { font-size: 15.5px; font-weight: 700; display: flex; align-items: center; gap: 6px; line-height: 1.3; margin: 0; }
.nm { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: inherit; text-decoration: none; }
/* the whole card leads to the store; the times and the ⓘ lie over it */
.nm::after { content: ""; position: absolute; inset: 0; border-radius: 14px; }
.nm:focus-visible::after { outline: 2px solid var(--red); outline-offset: 2px; }
.km { margin-inline-start: auto; font-size: 12px; font-weight: 400; color: var(--muted); flex: none; }
.new { font-size: 11px; font-weight: 600; background: #f3e8d8; color: #7a5a2e; border-radius: 5px; padding: 0 5px; line-height: 17px; flex: none; }
.ad { position: relative; z-index: 1; flex: none; display: inline-flex; align-items: center; gap: 3px; font-size: 11px; font-weight: 600; padding: 0 4px 0 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; cursor: pointer; line-height: 16px; }
.ad i { font-style: normal; font-size: 9px; width: 11px; height: 11px; line-height: 9px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.ms { font-size: 12px; color: var(--muted); display: flex; gap: 1px 7px; margin-top: 2px; align-items: center; flex-wrap: wrap; }
.star { color: #e0940f; font-weight: 700; } .lic { color: #1e7b3a; }
.home { font-size: 11.5px; color: #8a5a00; background: #fbf0d9; border-radius: 5px; padding: 0 5px; font-weight: 600; }
.sv { display: flex; font-size: 13px; margin-top: 4px; gap: 8px; white-space: nowrap; align-items: baseline; }
.sn { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.sv small { flex: none; color: var(--muted); font-size: 12px; }
.sv b { flex: none; margin-inline-start: auto; color: var(--red); font-weight: 700; font-variant-numeric: tabular-nums; }
.sv b small { font-weight: 400; margin-inline-start: 3px; }
mark { background: var(--gold-soft); color: inherit; border-radius: 3px; }
.slots { grid-column: 1 / -1; display: flex; align-items: center; gap: 7px; font-size: 13px; border-top: 1px dashed #ecdcc4; padding-top: 10px; min-height: 42px; }
.row { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 6px 7px; }
/* the times in one line: where a language runs long, the last ones give way to “更多” */
.row.one { row-gap: 14px; max-height: 34px; overflow: hidden; }
.lb { font-weight: 600; color: #6f5a4b; } .today .lb { color: #1e7b3a; }
.tm { border: 1px solid #e2cfb2; background: #fff; color: var(--ink); border-radius: 8px; padding: 4px 11px; font-weight: 600; font-variant-numeric: tabular-nums; text-decoration: none; white-space: nowrap; }
a.tm, .more { position: relative; z-index: 1; }
.today .tm { border-color: #b9dcc5; background: #f2faf5; color: #1e7b3a; }
.tm small { font-weight: 400; }
.more { flex: none; color: var(--muted); font-size: 12.5px; text-decoration: none; padding: 5px 0 5px 8px; white-space: nowrap; }
.more i { font-style: normal; }
@media (min-width: 1024px) {
  .sc { grid-template-columns: 104px minmax(0, 1fr); padding: 14px; gap: 12px 16px; }
  .pic { width: 104px; height: 104px; font-size: 52px; }
  .sc:hover { border-color: #d5b98f; }
  a.tm:hover { border-color: var(--red); }
}
</style>
