<script setup lang="ts">
// What was picked on a service store's page and the way on to the booking
// page (docs/SERVICE_STORE_STYLE_DESIGN.md FD9, FD18): a bar at the foot of a
// phone, there only once something is picked; beside the services on a
// computer. The amount is what the store lists; offers are worked out by the
// server once there is a time.
import { computed } from 'vue'
import { money, t } from '../../i18n'
import { lineName, type BookingSoon, type StoreBooking } from '../../service'
import type { Item, Storefront } from '../../types'
import SoonDays from './SoonDays.vue'
import { cardName, lengthGroup, type BookPick } from './svcLook'
import { lenText, listed, minsOf } from './svcWords'

const props = defineProps<{ store: Storefront; slug: string; info: StoreBooking | null; soon: BookingSoon | null; pick: BookPick; canBook: boolean; side?: boolean }>()
const emit = defineEmits<{ go: [] }>()
const byId = computed(() => new Map(props.store.categories.flatMap(c => c.items).map(i => [i.id, i])))
const cur = computed(() => props.store.branch.currency)
const rows = computed(() => props.pick.lines.map(l => ({ l, it: byId.value.get(l.item_id) })).filter((r): r is { l: typeof r.l; it: Item } => !!r.it))
const mins = computed(() => rows.value.reduce((n, r) => n + minsOf(r.it, r.l.option_ids), 0))
const sum = computed(() => rows.value.reduce((n, r) => n + listed(r.it, r.l.option_ids), 0))
const home = computed(() => !!props.info && !props.info.settings.visit)
// the choices made, but for the length, which is said already
const chosen = (it: Item, ids: number[]) => it.groups.filter(g => g.id !== lengthGroup(it)?.id).flatMap(g => g.options).filter(o => ids.includes(o.id)).map(o => lineName(o)).join(' · ')
// eslint-disable-next-line vue/no-mutating-props -- the pick is shared by the blocks of the page
function drop(id: number) { props.pick.lines = props.pick.lines.filter(l => l.item_id !== id) }
</script>

<template>
  <section v-if="side" class="side" data-testid="book-side">
    <h3>{{ t('bk.c.title') }}</h3>
    <p v-if="!rows.length" class="muted">{{ t('bk.s.side_empty') }}</p>
    <div v-for="r in rows" :key="r.it.id" class="ln" data-testid="book-side-line">
      <span class="grow"><b>{{ cardName(lineName(r.it), minsOf(r.it)) }}</b><small>{{ lenText(minsOf(r.it, r.l.option_ids)) }}<template v-if="chosen(r.it, r.l.option_ids)"> · {{ chosen(r.it, r.l.option_ids) }}</template></small></span>
      <span class="pr">{{ money(listed(r.it, r.l.option_ids), cur) }}</span>
      <button type="button" class="x" :aria-label="t('bk.s.drop')" @click="drop(r.it.id)">✕</button></div>
    <SoonDays :slug="slug" :soon="soon" :info="info" :timezone="store.branch.timezone" :pick="pick" grid class="days" />
    <div v-if="rows.length" class="tot"><span class="grow">{{ t('bk.estimate') }}<small>{{ lenText(mins) }} · {{ t(home ? 'bk.s.pay_after' : 'bk.c.pay_at_store') }}</small></span><b>{{ money(sum, cur) }}</b></div>
    <button type="button" class="btn primary block big" :disabled="!rows.length || !canBook" data-help="svc-time" data-testid="book-go" @click="emit('go')">{{ t('bk.c.pick_time') }}</button>
    <p v-if="rows.length" class="muted foot">{{ t('bk.s.side_note') }}</p>
  </section>
  <div v-else-if="rows.length" class="bar" data-testid="book-bar">
    <div class="grow"><b>{{ t('bk.c.picked', { n: rows.length }) }} · {{ lenText(mins) }}</b>
      <small>{{ t(home ? 'bk.s.est_home' : 'bk.s.est', { amt: money(sum, cur) }) }}</small></div>
    <button type="button" class="btn primary" :disabled="!canBook" data-help="svc-time" data-testid="book-go" @click="emit('go')">{{ t('bk.c.pick_time') }}</button>
  </div>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.bar { position: fixed; inset-inline: 0; bottom: var(--tabs, 0px); z-index: 20; display: flex; align-items: center; gap: 12px; padding: 9px 16px; background: var(--paper, #fff); border-top: 1px solid #efe3d1; box-shadow: 0 -4px 14px rgba(59, 31, 20, .06); }
.bar .grow { display: grid; } .bar b { font-size: 14.5px; } .bar small { color: var(--muted); font-size: 12.5px; }
.bar .btn { padding: 10px 20px; border-radius: 12px; font-weight: 700; }
.side { background: var(--paper, #fff); border: 1px solid #efe3d1; border-radius: 14px; padding: 15px 16px 16px; }
h3 { margin: 0 0 9px; font-size: 16px; }
.muted { margin: 0; font-size: 13px; } .foot { margin-top: 8px; font-size: 12px; text-align: center; }
.ln { display: flex; align-items: center; gap: 8px; border: 1px solid #efe3d1; background: #fffdf9; border-radius: 11px; padding: 8px 8px 8px 12px; margin-bottom: 7px; }
.ln b { font-size: 14px; overflow-wrap: anywhere; } .ln small { display: block; font-size: 12.5px; color: var(--muted); }
.pr { color: var(--red, var(--brand)); font-weight: 700; white-space: nowrap; }
.x { border: 0; background: none; color: var(--muted); width: 26px; height: 26px; cursor: pointer; font-size: 13px; }
.days { margin-top: 13px; }
.tot { display: flex; align-items: center; gap: 8px; border-top: 1px solid #efe3d1; margin-top: 14px; padding-top: 11px; font-size: 14px; }
.tot small { display: block; font-size: 12.5px; color: var(--muted); } .tot b { font-size: 20px; color: var(--red, var(--brand)); }
.side .btn { margin-top: 12px; border-radius: 12px; }
@media (max-width: 1023.98px) { .side { display: none; } }
@media (min-width: 1024px) { .bar { display: none; } }
</style>
