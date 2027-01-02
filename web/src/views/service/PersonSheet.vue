<script setup lang="ts">
// A person's page (docs/SERVICE_STORE_STYLE_DESIGN.md FD8): who they are,
// their next free times, what they do and what guests said, before anything
// is booked. Nothing is picked for the guest: without a service of theirs the
// button asks for one.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { post } from '../../api'
import { intlTag, pick, t } from '../../i18n'
import { canServe, todayIn, type PublicStaff, type SlotDay, type StoreBooking } from '../../service'
import type { Review } from '../../types'
import LookSheet from './LookSheet.vue'
import { lensOf, type BookPick, type PickedLine, type SvcCard } from './svcLook'
import { dayName, lenMins, lenText, lineOf, minsOf, priceText, weekday } from './svcWords'

const props = defineProps<{ slug: string; p: PublicStaff; cards: SvcCard[]; lines: PickedLine[]; currency: string; book: StoreBooking; home: boolean; reviews: Review[]; canBook: boolean }>()
const emit = defineEmits<{ close: []; toggle: [l: PickedLine]; go: [at: Pick<BookPick, 'day' | 'time'>] }>()

const today = computed(() => todayIn(props.book.timezone))
// what they do, a card's lengths that are theirs
const does = computed(() => props.cards.map(c => ({ ...c, items: c.items.filter(i => (i.service?.staff_need ?? 1) > 0 && canServe(i, props.p.id)) })).filter(c => c.items.length))
const all = computed(() => new Map(props.cards.flatMap(c => c.items).map(i => [i.id, i])))
const theirs = computed(() => props.lines.filter(l => { const i = all.value.get(l.item_id); return i && (i.service?.staff_need ?? 1) > 0 && canServe(i, props.p.id) }))
// what was picked that they do not do
const others = computed(() => props.lines.filter(l => !theirs.value.includes(l)).map(l => all.value.get(l.item_id)?.name_tr || pick(all.value.get(l.item_id)?.name ?? '', all.value.get(l.item_id)?.name_en ?? '')).filter(Boolean))
const pickedOf = (c: SvcCard) => props.lines.find(l => c.items.some(i => i.id === l.item_id))
const lengths = (c: SvcCard) => lensOf(c.items).map(l => lenText(lenMins(l)))
function priceOf(c: SvcCard) {
  const l = pickedOf(c)
  return priceText(c.items.find(i => i.id === l?.item_id) ?? c.items[0], props.currency, l?.option_ids, !l && lengths(c).length > 1)
}

// ---- their next free times, for what was picked, else for the shortest they do ----
const shortest = computed(() => does.value.flatMap(c => c.items).sort((a, b) => minsOf(a) - minsOf(b))[0])
const asked = computed<PickedLine[]>(() => props.lines.length ? props.lines : shortest.value ? [lineOf(shortest.value)] : [])
const askedMin = computed(() => asked.value.reduce((n, l) => n + (all.value.has(l.item_id) ? minsOf(all.value.get(l.item_id)!, l.option_ids) : 0), 0))
const days = ref<SlotDay[] | null>(null), at = ref({ day: '', time: '' }), open = ref('')
let turn = 0, timer = 0
async function load() {
  const n = ++turn
  if (!asked.value.length) { days.value = []; return }
  const mine = new Set(theirs.value.length ? theirs.value.map(l => l.item_id) : asked.value.map(l => l.item_id))
  const lines = asked.value.map(l => ({ guest: 1, item_id: l.item_id, option_ids: l.option_ids, staff_id: mine.has(l.item_id) ? props.p.id : 0 }))
  try {
    const r = await post<{ days: SlotDay[] }>(`/stores/${props.slug}/booking/slots`, { from: today.value, days: 7, lines, where: props.home ? 'home' : 'visit' })
    if (n !== turn) return
    days.value = r.days.filter(d => d.times.length).slice(0, 2)
    if (!r.days.find(d => d.day === at.value.day)?.times.includes(at.value.time)) at.value = { day: '', time: '' }
  } catch { if (n === turn) days.value = [] }
}
watch(() => JSON.stringify(asked.value), () => { clearTimeout(timer); timer = window.setTimeout(load, days.value ? 250 : 0) }, { immediate: true })
onBeforeUnmount(() => { turn++; clearTimeout(timer) })
const shown = (d: SlotDay) => open.value === d.day || d.times.length <= 4 ? d.times : d.times.slice(0, 3)
const dayText = (d: string) => { const n = dayName(d, today.value), w = weekday(d); return n === w ? w : `${n} · ${w}` }

// ---- what guests said of them ----
const said = computed(() => props.reviews.filter(r => r.comment && r.staff?.some(s => s.id === props.p.id)).slice(0, 2))
const when = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { timeZone: props.book.timezone, month: 'short', day: 'numeric' })

// ---- the button ----
const list = ref<HTMLElement | null>(null), nudge = ref(false)
function go() {
  if (theirs.value.length) { emit('go', at.value); return }
  nudge.value = true
  list.value?.scrollIntoView({ block: 'center', behavior: 'smooth' })
}
watch(theirs, l => { if (l.length) nudge.value = false })
</script>

<template>
  <LookSheet :name="p.name" data-testid="person-sheet" @close="emit('close')">
    <div class="in">
      <div class="hd">
        <img v-if="p.photo" :src="p.photo" alt="" /><span v-else class="ph" aria-hidden="true">{{ p.name.slice(0, 1) }}</span>
        <div class="grow"><h2>{{ p.name }}</h2>
          <div v-if="p.level_name || p.certified" class="tags"><i v-if="p.level_name" class="gold">{{ p.level_name }}</i><i v-if="p.certified" class="ok">{{ t('bk.lc.certified') }}</i></div>
          <div v-if="p.stars" class="st">★ {{ p.stars.toFixed(1) }} <small>{{ t('bk.s.reviews', { n: p.reviews }) }}</small></div>
          <div v-if="p.tags.length" class="tags"><i v-for="x in p.tags" :key="x">{{ x }}</i></div>
        </div>
      </div>
      <p v-if="p.bio" class="bio">{{ p.bio }}</p>

      <template v-if="does.length">
        <h3>{{ t('bk.s.free') }}<small v-if="askedMin">{{ t('bk.s.by_length', { len: lenText(askedMin) }) }}</small></h3>
        <p v-if="!days" class="muted">{{ t('loading') }}</p>
        <p v-else-if="!days.length" class="muted" data-testid="person-full">{{ t('bk.s.week_full') }}</p>
        <template v-for="d in days ?? []" :key="d.day">
          <div class="dl">{{ dayText(d.day) }}</div>
          <div class="times">
            <button v-for="x in shown(d)" :key="x" type="button" :class="{ on: at.day === d.day && at.time === x }" :aria-pressed="at.day === d.day && at.time === x" data-testid="person-time" @click="at = at.day === d.day && at.time === x ? { day: '', time: '' } : { day: d.day, time: x }">{{ x }}</button>
            <button v-if="shown(d).length < d.times.length" type="button" class="mo" @click="open = d.day">{{ t('bk.s.more_times') }} ›</button>
          </div>
        </template>

        <div ref="list" class="does" :class="{ nudge }">
          <h3>{{ t('bk.s.does', { name: p.name }) }}</h3>
          <p v-if="nudge" class="ask" role="alert" data-testid="person-pick-first">{{ t('bk.s.pick_first', { name: p.name }) }}</p>
          <div v-for="c in does" :key="c.key" class="row">
            <span class="grow"><b>{{ c.name }}</b><small>{{ lengths(c).join(' / ') }}</small></span>
            <span class="pr">{{ priceOf(c) }}</span>
            <button type="button" class="pick" :class="{ on: !!pickedOf(c) }" :aria-pressed="!!pickedOf(c)" :data-testid="'person-item-' + c.items[0].name" @click="emit('toggle', pickedOf(c) ?? lineOf(c.items[0]))"><template v-if="pickedOf(c)">✓ </template>{{ t(pickedOf(c) ? 'bk.s.picked' : 'bk.s.pick') }}</button>
          </div>
        </div>
        <p v-if="others.length && theirs.length" class="muted">{{ t('bk.s.not_by', { item: others[0], name: p.name }) }}</p>
      </template>

      <template v-if="said.length"><h3>{{ t('bk.s.said') }}</h3>
        <p v-for="r in said" :key="r.id" class="say">{{ r.comment }} <small>{{ r.display_name }} · {{ when(r.created_at) }}</small></p></template>
    </div>
    <template #foot>
      <button type="button" class="btn primary block big" :disabled="!canBook || !does.length" data-testid="person-go" @click="go">{{ t('bk.s.book_name', { name: p.name }) }}<template v-if="at.time"> · {{ dayName(at.day, today) }} {{ at.time }}</template></button>
    </template>
  </LookSheet>
</template>

<style scoped>
.in { padding: 18px 16px 16px; }
.hd { display: flex; gap: 14px; align-items: center; padding-inline-end: 36px; }
.hd img, .ph { width: 82px; height: 82px; border-radius: 50%; object-fit: cover; flex: none; }
.ph { background: #f4e7d3; display: grid; place-items: center; font-weight: 700; font-size: 28px; color: var(--brand); }
.grow { flex: 1; min-width: 0; }
h2 { margin: 0; font-size: 19px; overflow-wrap: anywhere; }
h3 { margin: 15px 0 6px; font-size: 14px; } h3 small { margin-inline-start: 6px; font-weight: 400; font-size: 12.5px; color: var(--muted); }
.tags { display: flex; flex-wrap: wrap; gap: 5px; margin-top: 5px; }
.tags i { font-style: normal; font-size: 12px; line-height: 19px; padding: 0 7px; border-radius: 5px; background: #f3e6d2; color: #6f5a49; }
.tags .gold { background: #fdeec6; color: #8a5a10; } .tags .ok { background: #e6f4ea; color: #1f7a3f; }
.st { margin-top: 4px; color: #b8741a; font-weight: 700; font-size: 13.5px; } .st small { font-weight: 400; color: var(--muted); font-size: 12.5px; }
.bio { margin: 12px 0 0; font-size: 13.5px; line-height: 1.65; white-space: pre-wrap; overflow-wrap: anywhere; }
.muted { margin: 4px 0 0; font-size: 13px; }
.dl { font-size: 12.5px; color: var(--muted); margin: 8px 0 5px; }
.times { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 7px; }
.times button { border: 1px solid #e3d3bb; background: #fff; border-radius: 9px; padding: 7px 2px; font: inherit; font-size: 13.5px; font-weight: 600; color: var(--ink); cursor: pointer; }
.times button.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.times .mo { font-weight: 400; color: var(--muted); }
.does { margin: 0 -8px; padding: 0 8px; border-radius: 12px; } .does.nudge { background: #fff1ec; }
.ask { margin: 0 0 4px; font-size: 13px; color: var(--red, var(--brand)); font-weight: 600; }
.row { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-top: 1px solid #efe3d1; }
.row b { font-size: 14px; overflow-wrap: anywhere; } .row small { margin-inline-start: 7px; color: var(--muted); font-size: 12.5px; }
.pr { font-weight: 700; color: var(--red, var(--brand)); font-size: 14.5px; white-space: nowrap; }
.pick { border: 1.3px solid var(--brand); background: #fff; color: var(--brand); border-radius: 999px; padding: 2px 13px; font: inherit; font-size: 13px; line-height: 20px; font-weight: 600; cursor: pointer; white-space: nowrap; }
.pick.on { background: var(--brand); color: #fff; }
.say { margin: 4px 0 0; font-size: 13.5px; line-height: 1.6; } .say small { color: var(--muted); font-size: 12px; margin-inline-start: 4px; }
</style>
