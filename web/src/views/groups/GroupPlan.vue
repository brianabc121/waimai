<script setup lang="ts">
// 福利日历和数据 (docs/CUSTOMER_GROUP_DESIGN.md §9.5, §9.6, mockup 09): what
// goes out when, a week at a glance (offers, polls and plain messages in their
// colours, the night without offers striped, what was skipped in red with
// why), a form to schedule words or a perk once or every week, templates that
// fill the form, and on the right whether the groups are worth the work.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import { brandsHere, multiBrand, useBrandPick } from '../../brands'
import { couponTitle } from '../../coupons'
import { money, t } from '../../i18n'
import { session } from '../../session'
import {
  cancelGroupSchedule, deskGroups, groupError, groupGift, groupSchedules, groupStats, saveGroupSchedule,
  type GroupDesk, type GroupPerkIn, type GroupSchedule, type GroupStats, type ScheduleWhat,
} from '../../groups'
import '../../officeStrings'
import BrandSeg from '../brands/BrandSeg.vue'
import PerkForm from './PerkForm.vue'
import { fromPerkIn, newDraft, perkIn, type PerkDraft } from './perkDraft'
import { whyNot } from './perkWords'
import './deskStrings'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const { pick: brand } = useBrandPick('groups-perks', brandsHere)
const error = ref(''), note = ref('')
const desk = ref<GroupDesk | null>(null)
// the brand's groups: a meetup's has none of its plans and numbers (docs/MEETUP_GROUP_DESIGN.md HZ89)
const groups = computed(() => (desk.value?.groups ?? []).filter(g => g.status === 'active' && !g.meetup && (!brand.value || g.brand_id === brand.value)))
const offersDay = computed(() => groups.value[0]?.offers?.day ?? 3)
const quiet = computed(() => ({ from: desk.value?.quiet_from ?? 21, to: desk.value?.quiet_to ?? 9 }))
const list = ref<GroupSchedule[]>([])
const currency = ref('')

async function load() {
  error.value = ''
  try {
    const [d, s] = await Promise.all([deskGroups(bid), groupSchedules(bid, brand.value)])
    desk.value = d; list.value = s.schedules
    currency.value = (await groupGift(bid, brand.value).catch(() => null))?.currency ?? currency.value
  } catch (e) { error.value = groupError(e) }
}
onMounted(async () => {
  await load()
  void loadStats()
  if (route.query.new === 'perk') {
    try {
      const d = JSON.parse(sessionStorage.getItem('group-perk-draft') || 'null') as { kind: Kind; draft: PerkDraft; groups: number[]; brand: number } | null
      sessionStorage.removeItem('group-perk-draft')
      if (d) { if (d.brand) brand.value = d.brand; open(null); Object.assign(form, { what: d.kind, groups: d.groups }); draft.value = d.draft }
    } catch { /* nothing kept */ }
  } else if (route.query.new) {
    open(null)
    // a group's "schedule" button: the page goes to the group's brand, as
    // the perks page does (review 5b80f72 F10b-10)
    const g = desk.value?.groups.find(x => x.id === (Number(route.query.g) || 0))
    if (g) {
      if (brand.value && g.brand_id !== brand.value) brand.value = g.brand_id
      form.groups = [g.id]
    }
  }
})
// another brand: its groups only, in the form and in the numbers
watch(brand, () => {
  void load()
  form.groups = form.groups.filter(id => groups.value.some(g => g.id === id))
  if (statGroup.value) statGroup.value = 0 // read again by its own watcher
  else void loadStats()
})

// ---- the week ----
const WD = computed(() => t('grpd.pl.wd').split(','))
// the week and its days are the store's, wherever the browser is
const tz = computed(() => desk.value?.timezone || undefined)
const ymd = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
function storeDay(at: Date): string {
  try { return at.toLocaleDateString('en-CA', { timeZone: tz.value }) } catch { return ymd(at) }
}
const today = computed(() => storeDay(new Date()))
const days = computed(() => {
  const [y, m, d] = today.value.split('-').map(Number)
  const monday = new Date(y, m - 1, d)
  monday.setDate(monday.getDate() - ((monday.getDay() + 6) % 7))
  return Array.from({ length: 7 }, (_, i) => { const x = new Date(monday); x.setDate(x.getDate() + i); return x })
})
const kindOf = (s: GroupSchedule) => s.what.kind === 'perk' ? (s.what.perk?.kind === 'poll' ? 'poll' : 'offer') : s.offer ? 'offer' : 'text'
// a skipped send stands on the day it was due, in red
function skippedOn(s: GroupSchedule, d: Date) { return !!s.last_at && s.last_result !== 'sent' && storeDay(new Date(s.last_at)) === ymd(d) }
function onDay(s: GroupSchedule, d: Date) {
  if (skippedOn(s, d)) return true
  if (s.status !== 'active') return false
  return s.once_on ? s.once_on === ymd(d) : s.weekdays.includes(((d.getDay() + 6) % 7) + 1)
}
const times = computed(() => [...new Set(list.value.filter(s => days.value.some(d => onDay(s, d))).map(s => s.at))].sort())
const cell = (at: string, d: Date) => list.value.filter(s => s.at === at && onDay(s, d))
function whatLine(w: ScheduleWhat): string {
  if (w.kind === 'text') return w.body ?? ''
  if (w.kind === 'cards') return t('grp.kind_cards')
  const p = w.perk
  if (!p) return ''
  if (p.kind === 'poll') return t('grpd.pk.line_poll', { q: p.poll?.question ?? '' })
  const c = p.coupon!, what = c.name || couponTitle(c, currency.value)
  return t(p.kind === 'rush' ? 'grpd.pk.line_rush' : 'grpd.pk.line_coupon', { what, n: c.total ?? '∞' })
}
const skipLine = (s: GroupSchedule) => {
  const why = s.last_skips[0]?.why
  return why ? whyNot(why, undefined, why === 'polls' ? desk.value?.max_polls ?? 3 : 0) : t('grpd.pl.r.' + (s.last_result || 'skipped'))
}
function when(at: string | null): string {
  if (!at) return ''
  const o: Intl.DateTimeFormatOptions = { month: 'numeric', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
  try { return new Date(at).toLocaleString(undefined, { ...o, timeZone: tz.value }) } catch { return new Date(at).toLocaleString(undefined, o) }
}
// an offer in the numbers: a perk says which, a message what it said
const offerLine = (kind: string, text: string) =>
  ['coupon', 'rush', 'poll', 'run'].includes(kind) ? `[${t('grpd.pl.w.' + kind)}] ${text}`.trim() : text || t('grp.kind_' + kind)
const groupNames = (ids: number[]) => ids.map(id => desk.value?.groups.find(g => g.id === id)?.name ?? '#' + id).join('、')

// ---- the form ----
type Kind = 'text' | 'coupon' | 'rush' | 'poll'
const editing = ref<GroupSchedule | null>(null), formOpen = ref(false), busy = ref(false), formErr = ref('')
const form = reactive({ what: 'text' as Kind | 'cards', body: '', groups: [] as number[], at: '11:00', repeat: 'weekly' as 'once' | 'weekly', once_on: today.value, weekdays: [1, 2, 3, 4, 5] })
const draft = ref<PerkDraft>(newDraft())
let keptCards: ScheduleWhat['cards'] = []
function open(s: GroupSchedule | null) {
  editing.value = s; formErr.value = ''; formOpen.value = true
  draft.value = newDraft(); keptCards = []
  if (!s) {
    Object.assign(form, { what: 'text', body: '', groups: groups.value.map(g => g.id), at: '11:00', repeat: 'weekly', once_on: today.value, weekdays: [1, 2, 3, 4, 5] })
    return
  }
  const w = s.what
  Object.assign(form, { what: w.kind === 'perk' ? w.perk!.kind : w.kind, body: w.body ?? '', groups: [...s.group_ids], at: s.at, repeat: s.once_on ? 'once' : 'weekly',
    once_on: s.once_on || today.value, weekdays: s.weekdays.length ? [...s.weekdays] : [1, 2, 3, 4, 5] })
  if (w.perk) draft.value = fromPerkIn(w.perk)
  keptCards = w.cards ?? []
}
function toggleDay(d: number) { form.weekdays = form.weekdays.includes(d) ? form.weekdays.filter(x => x !== d) : [...form.weekdays, d].sort() }
function what(): ScheduleWhat {
  if (form.what === 'text') return { kind: 'text', body: form.body.trim() }
  if (form.what === 'cards') return { kind: 'cards', cards: keptCards }
  return { kind: 'perk', perk: perkIn(form.what, draft.value, brand.value, form.groups) as GroupPerkIn }
}
function scheduleError(e: unknown): string {
  if (e instanceof ApiError && (e.code === 'SCHEDULE_QUIET' || e.code === 'SCHEDULE_TOO_MANY')) {
    const d = (e.details ?? {}) as Record<string, number>
    return t('grpd.pl.e.' + e.code, { from: d.from ?? quiet.value.from, to: d.to ?? quiet.value.to, n: d.day ?? offersDay.value })
  }
  return groupError(e)
}
async function save() {
  if (busy.value) return
  busy.value = true; formErr.value = ''
  try {
    await saveGroupSchedule(bid, editing.value?.id ?? 0, { brand_id: brand.value, group_ids: form.groups.filter(id => groups.value.some(g => g.id === id)), what: what(), at: form.at,
      once_on: form.repeat === 'once' ? form.once_on : '', weekdays: form.repeat === 'weekly' ? form.weekdays : [] })
    formOpen.value = false; note.value = t('grpd.pl.saved')
    await load()
  } catch (e) { formErr.value = scheduleError(e) } finally { busy.value = false }
}
async function cancel(s: GroupSchedule) {
  if (!window.confirm(t('grpd.pl.cancel_confirm'))) return
  try { await cancelGroupSchedule(bid, s.id); formOpen.value = false; note.value = t('grpd.pl.cancelled'); await load() } catch (e) { error.value = groupError(e) }
}

// ---- templates: they fill the form, nothing is saved before a look ----
interface Tpl { at: string; weekdays: number[]; what: Kind; body?: string; perk?: Partial<PerkDraft> }
const TEMPLATES: Record<string, Tpl[]> = {
  lunch: [
    { at: '11:00', weekdays: [1, 2, 3, 4, 5], what: 'coupon', perk: { kind: 'store_threshold', value: 30, threshold: 250, days: 1, total: 50, note: '' }, body: 'grpd.pl.tpl.lunch_1' },
    { at: '17:00', weekdays: [1, 3, 5], what: 'text', body: 'grpd.pl.tpl.lunch_2' },
  ],
  tea: [{ at: '15:00', weekdays: [1, 2, 3, 4, 5], what: 'text', body: 'grpd.pl.tpl.tea_1' }],
  weekend: [{ at: '11:00', weekdays: [6, 7], what: 'text', body: 'grpd.pl.tpl.weekend_1' }],
}
const tpl = ref('')
function useTpl(x: Tpl) {
  open(null)
  Object.assign(form, { what: x.what, at: x.at, repeat: 'weekly', weekdays: [...x.weekdays], body: x.what === 'text' && x.body ? t(x.body) : '' })
  if (x.perk) draft.value = { ...newDraft(), ...x.perk, note: x.body ? t(x.body) : '' }
}

// ---- the numbers (§9.6) ----
const range = ref(30), statGroup = ref(0)
const stats = ref<GroupStats | null>(null)
async function loadStats() {
  const [y, m, d] = today.value.split('-').map(Number), from = new Date(y, m - 1, d - range.value + 1)
  try { stats.value = await groupStats(bid, { brand: brand.value, group: statGroup.value, from: ymd(from), to: today.value }) } catch (e) { error.value = groupError(e) }
}
watch([range, statGroup], () => void loadStats())
const cm = (n: number) => money(n, stats.value?.currency ?? currency.value)
const used = computed(() => stats.value ? stats.value.gift.used + stats.value.coupons.used + stats.value.rush.used : 0)
const given = computed(() => stats.value ? stats.value.gift.given + stats.value.coupons.given + stats.value.rush.given : 0)
const pct = (a: number, n: number) => n ? Math.round(100 * a / n) + '%' : '—'
const barMax = computed(() => Math.max(1, ...(stats.value?.days ?? []).map(d => d.joins + d.leaves)))
</script>

<template>
  <div class="page ox-page gpl" data-testid="group-plan">
    <div class="ox-head">
      <div><h1>{{ t('grpd.pl.title') }}</h1><p class="ox-sub">{{ quiet.from === quiet.to ? t('grpd.pl.hint_all', { n: offersDay }) : t('grpd.pl.hint', { n: offersDay, from: quiet.from, to: quiet.to }) }}</p></div>
      <div class="ox-acts">
        <router-link class="btn" to="/merchant/groups">‹ {{ t('grpd.nav') }}</router-link>
        <select v-model="tpl" class="btn" data-testid="gpl-tpl"><option value="">{{ t('grpd.pl.template') }} ▾</option>
          <option v-for="k in Object.keys(TEMPLATES)" :key="k" :value="k">{{ t('grpd.pl.tpl.' + k) }}</option></select>
        <button class="btn primary" data-testid="gpl-new" @click="open(null)">{{ t('grpd.pl.new') }}</button>
      </div>
    </div>
    <BrandSeg v-if="multiBrand()" v-model="brand" :brands="brandsHere()" />
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="gpl-note" @click="note = ''">{{ note }}</div>
    <div v-if="tpl" class="ox-tip gpl-tpl" data-testid="gpl-tpl-items">
      <span class="small">{{ t('grpd.pl.tpl_hint') }}</span>
      <button v-for="(x, i) in TEMPLATES[tpl]" :key="i" type="button" class="btn small" data-testid="gpl-tpl-item" @click="useTpl(x); tpl = ''">
        {{ x.at }} · {{ x.weekdays.map(d => WD[d - 1]).join('') }} · {{ x.what === 'text' ? t(x.body!) : t('grpd.pl.w.' + x.what) }}</button>
      <button type="button" class="btn link small" @click="tpl = ''">×</button>
    </div>

    <div class="gpl-cols">
      <section class="ox-panel gpl-cal">
        <div class="gpl-grid" :style="{ gridTemplateRows: `auto repeat(${times.length + (quiet.from !== quiet.to ? 1 : 0)}, minmax(64px, auto))` }" data-testid="gpl-week">
          <span class="gpl-h"></span>
          <span v-for="(d, i) in days" :key="i" class="gpl-h" :class="{ today: ymd(d) === today }">{{ WD[i] }} {{ d.getMonth() + 1 }}-{{ d.getDate() }}</span>
          <template v-for="at in times" :key="at">
            <span class="gpl-time">{{ at }}</span>
            <div v-for="(d, i) in days" :key="i" class="gpl-cell">
              <button v-for="s in cell(at, d)" :key="s.id" type="button" class="gpl-chip" :class="[kindOf(s), { skip: skippedOn(s, d) }]" data-testid="gpl-chip" :data-id="s.id"
                :title="whatLine(s.what)" @click="open(s)">
                <template v-if="skippedOn(s, d)">{{ t('grpd.pl.r.skipped') }}：{{ skipLine(s) }}</template><template v-else>{{ whatLine(s.what) }}</template></button>
            </div>
          </template>
          <template v-if="quiet.from !== quiet.to">
            <span class="gpl-time">{{ quiet.from }}:00–{{ quiet.to }}:00</span>
            <div v-for="i in 7" :key="'n' + i" class="gpl-cell gpl-night">{{ t('grpd.pl.night') }}</div>
          </template>
        </div>
        <div class="gpl-legend small">
          <span><i class="gpl-chip offer">{{ t('grpd.pk.menu') }}</i>{{ t('grpd.pl.legend_offer', { n: offersDay }) }}</span>
          <span><i class="gpl-chip poll">{{ t('grpd.pk.t_poll') }}</i>{{ t('grpd.pl.legend_poll') }}</span>
          <span><i class="gpl-chip text">{{ t('grpd.pl.w.text') }}</i>{{ t('grpd.pl.legend_text') }}</span>
          <span><i class="gpl-chip skip">{{ t('grpd.pl.r.skipped') }}</i>{{ t('grpd.pl.legend_skip') }}</span>
        </div>

        <h3>{{ t('grpd.pl.list') }}</h3>
        <div v-if="!list.length" class="ox-empty">{{ t('grpd.pl.none') }}</div>
        <div v-for="s in list" :key="s.id" class="gpl-row" data-testid="gpl-row" :data-id="s.id" :data-status="s.status" :data-result="s.last_result">
          <span class="gpl-chip" :class="kindOf(s)">{{ s.at }}</span>
          <span class="grow"><b>{{ whatLine(s.what) }}</b>
            <small class="muted">{{ s.once_on || s.weekdays.map(d => WD[d - 1]).join('、') }} · {{ groupNames(s.group_ids) }} · {{ t('grpd.pl.st.' + s.status) }}
              <template v-if="s.next_at && s.status === 'active'"> · {{ t('grpd.pl.next', { t: when(s.next_at) }) }}</template>
              <template v-if="s.last_at"> · {{ t('grpd.pl.last', { t: when(s.last_at), r: s.last_result === 'sent' ? t('grpd.pl.r.sent') : skipLine(s) }) }}</template>
              · {{ t('grpd.pl.by', { who: s.by }) }}</small></span>
          <button v-if="s.status === 'active'" type="button" class="btn small" data-testid="gpl-edit" @click="open(s)">{{ t('grpd.pl.edit') }}</button>
        </div>
      </section>

      <aside class="ox-panel gpl-data" data-testid="gpl-stats">
        <div class="ox-panel-h"><h2 class="grow">{{ t('grpd.st.title') }}</h2>
          <select v-model.number="statGroup" data-testid="gpl-stat-group"><option :value="0">{{ t('grpd.st.all') }}</option><option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option></select>
          <select v-model.number="range"><option v-for="n in [7, 30, 90]" :key="n" :value="n">{{ t('grpd.st.range', { n }) }}</option></select></div>
        <template v-if="stats">
          <div class="gpl-tiles">
            <div class="gpl-tile"><b data-testid="gpl-members">{{ stats.members }}</b><span>{{ t('grpd.st.members') }} {{ t('grpd.st.members_d', { j: stats.joins, l: stats.leaves + stats.removed }) }}</span></div>
            <div class="gpl-tile"><b>{{ stats.leave_rate.toFixed(1) }}%</b><span>{{ t('grpd.st.leave_rate') }}</span></div>
            <div class="gpl-tile"><b>{{ stats.speakers }}</b><span>{{ t('grpd.st.speakers') }}</span></div>
            <div class="gpl-tile"><b>{{ stats.member_orders }}</b><span>{{ t('grpd.st.member_orders') }} · {{ cm(stats.member_sales) }}</span></div>
            <div class="gpl-tile"><b data-testid="gpl-group-orders">{{ stats.group_orders }}</b><span>{{ t('grpd.st.group_orders') }} · {{ cm(stats.group_sales) }}</span></div>
            <div class="gpl-tile"><b>{{ used }}</b><span>{{ t('grpd.st.coupons_used', { n: given }) }}</span></div>
          </div>
          <div v-if="stats.repurchase && (stats.repurchase.members || stats.repurchase.others)" class="gpl-again" data-testid="gpl-again">
            <h3>{{ t('grpd.st.again') }}</h3>
            <div class="gpl-again-row"><span>{{ t('grpd.st.again_members') }}</span><b data-testid="gpl-again-members">{{ pct(stats.repurchase.members_again, stats.repurchase.members) }}</b>
              <small class="muted">{{ t('grpd.st.again_n', { a: stats.repurchase.members_again, n: stats.repurchase.members }) }}</small></div>
            <div class="gpl-again-row"><span>{{ t('grpd.st.again_others') }}</span><b>{{ pct(stats.repurchase.others_again, stats.repurchase.others) }}</b>
              <small class="muted">{{ t('grpd.st.again_n', { a: stats.repurchase.others_again, n: stats.repurchase.others }) }}</small></div>
            <p class="small muted">{{ t('grpd.st.again_h') }}</p>
          </div>
          <h3>{{ t('grpd.st.joins_leaves') }}</h3>
          <div class="gpl-bars" data-testid="gpl-bars">
            <span v-for="d in stats.days" :key="d.day" class="gpl-bar" :title="`${d.day} · ${t('grpd.st.joins')} ${d.joins} · ${t('grpd.st.leaves')} ${d.leaves}`">
              <i class="lv" :style="{ height: 100 * d.leaves / barMax + '%' }"></i><i class="jn" :style="{ height: 100 * d.joins / barMax + '%' }"></i></span>
          </div>
          <div class="gpl-axis small muted"><span>{{ stats.from.slice(5) }}</span><span>{{ stats.to.slice(5) }}</span></div>
          <h3>{{ t('grpd.st.coupons') }}</h3>
          <table class="gpl-table">
            <thead><tr><th></th><th>{{ t('grpd.st.c_given') }}</th><th>{{ t('grpd.st.c_used') }}</th><th>{{ t('grpd.st.c_off') }}</th><th>{{ t('grpd.st.c_sales') }}</th></tr></thead>
            <tbody><tr v-for="k in (['gift', 'coupons', 'rush'] as const)" :key="k" :data-testid="'gpl-c-' + k">
              <td>{{ t('grpd.st.k.' + k) }}</td><td>{{ stats[k].given }}</td><td>{{ stats[k].used }}</td><td>{{ cm(stats[k].off) }}</td><td>{{ cm(stats[k].sales) }}</td></tr></tbody>
          </table>
          <template v-if="stats.offer_taps.length">
            <h3>{{ t('grpd.st.offers') }} · {{ stats.offers }}</h3>
            <div v-for="o in stats.offer_taps.slice(0, 8)" :key="o.group_id + '-' + o.seq" class="gpl-tap small">
              <span class="grow">{{ when(o.at) }} · {{ offerLine(o.kind, o.text) }}</span><b>{{ t('grpd.st.taps', { n: o.taps }) }}</b></div>
          </template>
          <p class="small muted">{{ t('grpd.st.note') }}</p>
        </template>
      </aside>
    </div>

    <div v-if="formOpen" class="sheet-mask" @click.self="formOpen = false">
      <form class="sheet gpl-form" data-testid="gpl-form" @submit.prevent="save">
        <div class="sheet-head row between"><b>{{ editing ? t('grpd.pl.edit') : t('grpd.pl.new') }}</b><button type="button" class="btn link" @click="formOpen = false">{{ t('close') }}</button></div>
        <div class="pkf">
          <span class="l">{{ t('grpd.pl.what') }}</span>
          <div class="pkf-kinds">
            <button v-for="k in (['text', 'coupon', 'rush', 'poll'] as const)" :key="k" type="button" :class="{ on: form.what === k }" :data-testid="'gpl-w-' + k"
              :disabled="form.what === 'cards'" @click="form.what = k">{{ t('grpd.pl.w.' + k) }}</button>
          </div>
          <template v-if="form.what === 'text'">
            <span class="l">{{ t('grpd.pl.body') }}</span>
            <div><textarea v-model="form.body" rows="3" maxlength="500" required data-testid="gpl-body"></textarea><div class="h">{{ t('grpd.pl.image_note') }}</div></div>
          </template>
          <template v-else-if="form.what === 'cards'"><span class="l"></span><div>{{ t('grp.kind_cards') }}</div></template>
        </div>
        <PerkForm v-if="form.what === 'coupon' || form.what === 'rush' || form.what === 'poll'" v-model="draft" :kind="form.what" :bid="bid" :brand="brand" :max-polls="desk?.max_polls" :tz="tz" />
        <div class="pkf">
          <span class="l">{{ t('grpd.pk.to') }}</span>
          <div class="gpk-groups"><label v-for="g in groups" :key="g.id" class="chk"><input v-model="form.groups" type="checkbox" :value="g.id" data-testid="gpl-group" /> {{ g.name }}</label></div>
          <span class="l">{{ t('grpd.pl.at') }}</span>
          <div><input v-model="form.at" type="time" required data-testid="gpl-at" /></div>
          <span class="l"></span>
          <div class="pkf-kinds">
            <button type="button" :class="{ on: form.repeat === 'weekly' }" data-testid="gpl-weekly" @click="form.repeat = 'weekly'">{{ t('grpd.pl.weekly') }}</button>
            <button type="button" :class="{ on: form.repeat === 'once' }" data-testid="gpl-once" @click="form.repeat = 'once'">{{ t('grpd.pl.once') }}</button>
          </div>
          <template v-if="form.repeat === 'once'"><span class="l">{{ t('grpd.pl.day') }}</span><div><input v-model="form.once_on" type="date" :min="today" required data-testid="gpl-day" /></div></template>
          <template v-else>
            <span class="l">{{ t('grpd.pl.days') }}</span>
            <div class="pkf-kinds"><button v-for="d in 7" :key="d" type="button" :class="{ on: form.weekdays.includes(d) }" :data-testid="'gpl-wd-' + d" @click="toggleDay(d)">{{ WD[d - 1] }}</button></div>
          </template>
        </div>
        <div v-if="formErr" class="banner bad small" data-testid="gpl-form-error">{{ formErr }}</div>
        <div class="row between">
          <button v-if="editing" type="button" class="btn bad" data-testid="gpl-cancel" @click="cancel(editing)">{{ t('grpd.pl.cancel') }}</button><span v-else></span>
          <button class="btn primary" :disabled="busy || !form.groups.length || (form.repeat === 'weekly' && !form.weekdays.length)" data-testid="gpl-save">{{ t('grpd.pl.save') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style>
.gpl { display: grid; gap: 14px; }
.gpl .ox-acts select.btn { width: auto; flex: 0 0 auto; }
.gpl-cols { display: grid; grid-template-columns: minmax(0, 1fr) 400px; gap: 14px; align-items: start; }
.gpl-tpl { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.gpl-cal { overflow-x: auto; }
.gpl-grid { display: grid; grid-template-columns: 64px repeat(7, minmax(92px, 1fr)); border: 1px solid var(--line); border-radius: 10px; overflow: hidden; min-width: 720px; }
.gpl-h { padding: 8px; text-align: center; font-weight: 600; color: #5b4636; border-bottom: 1px solid var(--line); background: #fbf7f1; }
.gpl-h.today { color: var(--brand); }
.gpl-time { padding: 8px; color: var(--muted); font-size: 13px; border-top: 1px solid var(--line); display: flex; align-items: center; }
.gpl-cell { border-top: 1px solid var(--line); border-inline-start: 1px solid var(--line); padding: 5px; display: grid; gap: 4px; align-content: start; }
.gpl-night { background: repeating-linear-gradient(135deg, #f6f1ea, #f6f1ea 6px, #efe8de 6px, #efe8de 12px); color: #a8998a; font-size: 12.5px; place-items: center; }
.gpl-chip { display: block; border: 0; border-inline-start: 3px solid #c2410c; border-radius: 6px; background: #fdebe3; color: #8a2b12; padding: 4px 6px; font: inherit; font-size: 12.5px;
  text-align: start; cursor: pointer; overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
.gpl-chip.poll { background: #e8eef9; color: #2f4f8a; border-color: #2f4f8a; }
.gpl-chip.text { background: #f3efe9; color: #5b4636; border-color: #a8998a; }
.gpl-chip.skip { background: #fde2e1; color: #b42318; border-color: #b42318; }
i.gpl-chip { display: inline-block; font-style: normal; margin-inline-end: 6px; cursor: default; }
.gpl-legend { display: flex; flex-wrap: wrap; gap: 8px 16px; margin: 10px 0; color: var(--muted); }
.gpl-row { display: flex; gap: 10px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--line); }
.gpl-row .grow { flex: 1; display: grid; gap: 2px; min-width: 0; }
.gpl-row > .gpl-chip { flex: none; cursor: default; }
.gpl-tiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.gpl-tile { background: #fbf7f1; border-radius: 10px; padding: 10px; display: grid; gap: 2px; }
.gpl-tile b { font-size: 22px; font-variant-numeric: tabular-nums; }
.gpl-tile span { color: var(--muted); font-size: 12.5px; }
.gpl-bars { display: flex; align-items: flex-end; gap: 2px; height: 110px; border-bottom: 1px solid var(--line); }
.gpl-bar { flex: 1; height: 100%; display: flex; flex-direction: column-reverse; }
.gpl-bar i { display: block; }
.gpl-bar .jn { background: #d9480f; border-radius: 2px 2px 0 0; } .gpl-bar .lv { background: #f5b68e; }
.gpl-axis { display: flex; justify-content: space-between; }
.gpl-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.gpl-table th, .gpl-table td { padding: 6px 4px; border-bottom: 1px solid var(--line); text-align: end; }
.gpl-table th:first-child, .gpl-table td:first-child { text-align: start; }
.gpl-tap { display: flex; gap: 8px; padding: 4px 0; }
.gpl-tap .grow { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gpl-form { display: grid; gap: 12px; width: min(680px, 100vw); max-height: 92dvh; overflow-y: auto; }
.gpl label.chk { display: flex; gap: 6px; align-items: center; }
.gpl .gpk-groups { display: flex; flex-direction: column; gap: 6px; }
@media (max-width: 1200px) { .gpl-cols { grid-template-columns: 1fr; } }
@media (max-width: 640px) { .gpl-tiles { grid-template-columns: repeat(2, 1fr); } }
.gpl-again { display: grid; gap: 4px; }
.gpl-again-row { display: flex; gap: 10px; align-items: baseline; }
.gpl-again-row span { min-width: 120px; }
.gpl-again-row b { font-size: 18px; font-variant-numeric: tabular-nums; }
</style>
