<script setup lang="ts">
// The tables, rooms and courts of a place that charges by the time (台球、
// KTV、球场; docs/SERVICE_STORE_STYLE_DESIGN.md FD23): how many there are and
// how many are free now, how the time is cut and what it costs, standard and
// at peak, as the plan a table opened now is charged by (rule G6, the
// server's). One that guests may book online leads to the booking page; else
// they ask the store.
import { computed } from 'vue'
import { money, pick, t } from '../../i18n'
import type { PeakSpan, PublicVenue } from '../../service'
import type { Item } from '../../types'
import type { PickedLine } from './svcLook'
import { isTable, lenText, weekday } from './svcWords'

const props = defineProps<{ venues: PublicVenue[]; items: Item[]; picked: PickedLine[]; currency: string; open: boolean; canBook: boolean; chat: string }>()
const emit = defineEmits<{ book: [it: Item] }>()
const m = (v: number) => money(v, props.currency)
// the service a kind of table is booked with, when guests may book it themselves
const itemOf = (v: PublicVenue) => props.items.find(i => isTable(i) && i.service!.room_kinds.includes(v.id))
const rows = computed(() => props.venues.map(v => { const it = itemOf(v); return { v, it, online: !!it?.service?.online_bookable && !it.sold_out, on: !!it && props.picked.some(l => l.item_id === it.id) } }))
const askOnly = computed(() => !rows.value.some(r => r.online))

// "6 张", "3 间": by what the store calls them
function countOf(v: PublicVenue, n: number) {
  const s = v.name + ' ' + v.name_en
  return t(/[桌台]|table/i.test(s) ? 'bk.v.n_table' : /[房厢廂间間室]|room/i.test(s) ? 'bk.v.n_room' : 'bk.v.n', { n })
}
// "每天 18:00–02:00", "周末 10:00–22:00", "周五、周六 19:00–02:00"
const days = (l: number[]) => {
  const k = [...l].sort().join('')
  // a day in the week of Sunday, 4 January 2026
  return k === '0123456' ? t('bk.v.every') : k === '12345' ? t('bk.v.workdays') : k === '06' ? t('bk.v.weekend') : [...l].sort().map(d => weekday(`2026-01-${String(4 + d).padStart(2, '0')}`)).join(pick('、', ', '))
}
const peakText = (l: PeakSpan[]) => l.map(p => `${days(p.days)} ${p.from}–${p.to}`).join(pick('；', '; '))
const peaked = (v: PublicVenue) => v.plan.peaks.length > 0 && v.plan.peak_price !== v.plan.price
</script>

<template>
  <section class="vs" data-testid="store-venues" data-help="svc-tables">
    <div class="list">
      <article v-for="{ v, it, online, on } in rows" :key="v.id" class="vc" :class="{ on }" data-testid="venue-kind" :data-name="v.name">
        <img v-if="it?.image_url" v-small="104" :src="it.image_url" alt="" loading="lazy" />
        <div class="bd">
          <b class="nm">{{ pick(v.name, v.name_en) }}</b>
          <p>{{ [countOf(v, v.count), t('bk.v.block', { len: lenText(v.plan.block_min) }), v.plan.min_blocks > 1 ? t('bk.v.least', { len: lenText(v.plan.min_blocks * v.plan.block_min) }) : ''].filter(Boolean).join(' · ') }}</p>
          <dl>
            <dt v-if="peaked(v)">{{ t('bk.v.plain') }}</dt><dd><b data-testid="venue-price">{{ m(v.plan.price) }}</b></dd>
            <template v-if="peaked(v)"><dt>{{ t('bk.v.peak') }}</dt><dd><b data-testid="venue-peak">{{ m(v.plan.peak_price) }}</b><small>{{ peakText(v.plan.peaks) }}</small></dd></template>
          </dl>
          <div class="ft"><span v-if="open" class="now" :class="{ none: !v.free }" data-testid="venue-free">{{ v.free ? t('bk.v.free', { n: countOf(v, v.free) }) : t('bk.v.none_free') }}</span>
            <small v-if="v.plan.grace_min">{{ t('bk.v.grace', { n: v.plan.grace_min }) }}</small>
            <button v-if="online" type="button" class="go" :disabled="!canBook" :aria-pressed="on" data-testid="venue-book" @click="emit('book', it!)"><template v-if="on">✓ </template>{{ t('bk.v.book') }}</button></div>
        </div>
      </article>
    </div>
    <router-link v-if="askOnly" class="ask" :to="chat" data-testid="venue-ask">{{ t(open && venues.some(v => v.free) ? 'bk.v.ask_hold' : 'bk.v.ask') }}</router-link>
  </section>
</template>

<style scoped>
.vs { display: grid; gap: 10px; } .list { display: grid; grid-template-columns: minmax(0, 1fr); gap: 9px; }
.vc { display: flex; gap: 12px; min-width: 0; padding: 12px; background: #fffdf9; border: 1px solid #efe3d1; border-radius: 14px; }
.vc.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); background: #fff8f4; }
.vc img { flex: none; width: 92px; height: 92px; object-fit: cover; border-radius: 11px; }
.bd { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 5px; }
.nm { font-size: 15.5px; overflow-wrap: anywhere; } p { margin: 0; font-size: 12.5px; line-height: 1.5; color: var(--muted); }
dl { margin: 0; display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 2px 14px; align-items: baseline; font-size: 13px; }
dt { color: var(--muted); } dd { margin: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 9px; grid-column: 2; } dd:first-child { grid-column: 1 / -1; }
dd b { font-size: 17px; color: var(--red, var(--brand)); } dd small { font-size: 12.5px; color: var(--muted); }
.ft { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 10px; margin-top: auto; font-size: 12.5px; } .ft small { color: var(--muted); }
.now { font-weight: 600; color: #1f7a3f; } .now.none { color: #8a5a10; }
.go { margin-inline-start: auto; border: 1.3px solid var(--brand); background: #fff; color: var(--brand); border-radius: 999px; padding: 3px 14px; font: inherit; font-size: 13.5px; line-height: 20px; font-weight: 600; cursor: pointer; }
.go[aria-pressed="true"] { background: var(--brand); color: #fff; } .go:disabled { opacity: .5; }
.ask { display: block; text-align: center; border: 1.3px solid var(--brand); color: var(--brand); background: #fff; border-radius: 12px; padding: 10px 14px; font-weight: 700; text-decoration: none; }
@media (min-width: 768px) { .list { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; } .ask { justify-self: start; padding-inline: 28px; } }
</style>
