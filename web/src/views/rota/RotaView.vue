<script setup lang="ts">
// The back office's "员工 → 排班" (docs/STAFF_REQUEST_DESIGN.md §6.2, effect
// picture 02): one sheet a week, rows the people by post, columns Monday to
// Sunday. A cell takes a tap (the store's shifts, or its hours) or written
// times; approved leave lies over its days; a shift given up waits on the
// open row; the right says what wants doing this week and sends the changes.
// "每周模板" is the week as it usually is; "最少人数和工时" the store's rules.
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post, put } from '../../api'
import { intlTag, locale, t, whenText } from '../../i18n'
import { session } from '../../session'
import { latest } from '../../retry'
import { startAt } from '../staff/time'
import { dayText, leaveName } from '../../requests'
import { clock, groupName, hoursOf, postName, rotaError, spanClock, spanColor, spanLabel, spanTimes, trimHours, weekFrom,
  type RotaChoice, type RotaGroup, type RotaLeave, type RotaMin, type RotaPerson, type RotaShift, type RotaSpan, type RotaTemplate,
  type RotaWeek } from '../../rota'
import '../../officeStrings'
import '../request/strings'
import './strings'

const bid = session.branchId!
const base = `/merchant/branches/${bid}/rota`
const route = useRoute(), router = useRouter()
type Tab = 'week' | 'template' | 'rules'
const tab = ref<Tab>(route.query.tab === 'template' ? 'template' : route.query.tab === 'rules' ? 'rules' : 'week')
const error = ref(''), notice = ref(''), busy = ref(false)
const say = (e: unknown) => { error.value = rotaError(e); notice.value = '' }

// ---- the week ----
const w = ref<RotaWeek | null>(null)
const day = ref(typeof route.query.week === 'string' ? route.query.week : '')
// only the last week asked for is shown, and 下一周 pressed twice goes two
// weeks: it steps from the week asked for, not the one last shown (review
// 5b80f72 F03-19)
const weekTurn = latest()
async function load() {
  const mine = weekTurn.next()
  try {
    const got = await get<RotaWeek>(`${base}?week=${day.value}&lang=${locale.value}`)
    if (!mine()) return
    w.value = got
    day.value = got.monday; error.value = ''
    if (route.query.week !== day.value) void router.replace({ query: { ...route.query, week: day.value } })
  } catch (e) { if (mine()) say(e) }
}
function move(n: number) { const from = day.value || w.value?.monday; if (from) { day.value = weekFrom(from, n); notice.value = ''; void load() } }
const thisWeek = () => { day.value = ''; void load() }

const weekdayName = (wd: number) => new Date(Date.UTC(2026, 0, 4 + wd)).toLocaleDateString(intlTag(), { weekday: 'short', timeZone: 'UTC' })
const md = (d: string) => d.slice(5)
const range = computed(() => w.value ? `${md(w.value.days[0])} – ${md(w.value.days[6])}` : '')

// the rows: groups with people in them
function rowsOf(groups: RotaGroup[], people: RotaPerson[]) {
  return groups.map(g => ({ g, people: people.filter(p => p.group === g.key) })).filter(x => x.people.length)
}
const rows = computed(() => w.value ? rowsOf(w.value.groups, w.value.people) : [])
const nameOf = (who: string) => w.value?.people.find(p => p.who === who)?.name ?? ''
const shiftsAt = (who: string, d: string) => (w.value?.shifts ?? []).filter(s => !s.open && s.who === who && s.day === d)
const openAt = (d: string) => (w.value?.shifts ?? []).filter(s => s.open && s.day === d)
const anyOpen = computed(() => (w.value?.shifts ?? []).some(s => s.open))
const covers = (l: RotaLeave, d: string) => l.first <= d && d <= l.last
const leaveAt = (who: string, d: string) => w.value?.leaves.find(l => l.who === who && covers(l, d))
const askAt = (who: string, d: string) => w.value?.asks.find(l => l.who === who && covers(l, d))
const changedAt = (who: string, d: string) => !!w.value?.changed_cells.includes(`${who}|${d}`)
const clashAt = (who: string, d: string) => w.value?.clashes.find(c => c.who === who && c.day === d)
const leaveText = (l: RotaLeave) => leaveName(l.type_code ?? '', l.type_name ?? '') || t('ro.leave')
const heads = (d: string) => new Set((w.value?.shifts ?? []).filter(s => !s.open && s.day === d).map(s => s.who)).size
const shortAt = (d: string) => (w.value?.short ?? []).filter(s => s.day === d)
const minsOf = (key: string) => (w.value?.mins ?? []).filter(m => m.post === key)
const groupHint = (key: string) => minsOf(key).map(m => t('ro.min_line', { days: daysText(m.days), at: m.label || spanClock(m), n: m.min })).join('；')

// a shift's look: the store's colour for its name, else early / late / all day
const choices = computed<RotaChoice[]>(() => tab.value === 'template' ? tmpl.value?.choices ?? [] : w.value?.choices ?? [])
function chipStyle(s: RotaSpan) {
  const c = spanColor(s, choices.value)
  return c.startsWith('#') ? { background: c + '22', color: c, borderColor: c + '55' } : undefined
}
const chipClass = (s: RotaSpan) => { const c = spanColor(s, choices.value); return c.startsWith('#') ? '' : c }

// the right: what wants doing this week
const overPeople = computed(() => (w.value?.people ?? []).filter(p => p.over))
const todo = computed(() => (w.value?.asks.length ?? 0) + (w.value?.shifts.filter(s => s.open).length ?? 0) + (w.value?.short.length ?? 0)
  + overPeople.value.length + (w.value?.clashes.length ?? 0))

// ---- one cell: the week's or the template's ----
interface Edit { mode: 'week' | 'template'; who: string; day: string; weekday: number; spans: RotaSpan[]; shifts: RotaShift[] }
const edit = ref<Edit | null>(null)
const addFrom = ref(''), addTo = ref(''), addPost = ref('')
const personOf = (who: string) => (tab.value === 'template' ? tmpl.value?.people : w.value?.people)?.find(p => p.who === who)
const postKey = (p: { kind: string; station_id?: number | null; custom_post_id?: number | null }) =>
  p.kind === 'station' && p.station_id ? `station:${p.station_id}` : p.kind === 'custom' && p.custom_post_id ? `custom:${p.custom_post_id}` : p.kind
const postsOf = (who: string) => (personOf(who)?.posts ?? []).map(postKey)
function openCell(who: string, d: string) {
  if (!w.value) return
  const shifts = shiftsAt(who, d)
  edit.value = { mode: 'week', who, day: d, weekday: new Date(d + 'T00:00:00Z').getUTCDay(), spans: shifts.map(s => ({ start: s.start, end: s.end, label: s.label, post: s.post })), shifts }
  startAdd(who)
}
function openTemplateCell(who: string, wd: number) {
  const spans = (tmpl.value?.week[who]?.[wd] ?? []).map(s => ({ ...s }))
  edit.value = { mode: 'template', who, day: '', weekday: wd, spans, shifts: [] }
  startAdd(who)
}
function startAdd(who: string) {
  const ch = choices.value[0]
  addFrom.value = ch ? clock(ch.start % 1440) : '10:00'; addTo.value = ch ? clock(ch.end % 1440) : '16:00'
  addPost.value = postsOf(who)[0] ?? ''
}
const same = (a: RotaSpan, b: { start: number; end: number; label: string }) => a.start === b.start && a.end === b.end && a.label === b.label
function toggle(c: RotaChoice) {
  const e = edit.value
  if (!e) return
  const i = e.spans.findIndex(s => same(s, c))
  if (i >= 0) e.spans.splice(i, 1)
  else e.spans = [...e.spans.filter(s => !(s.start < c.end && c.start < s.end)), { start: c.start, end: c.end, label: c.label, post: addPost.value }]
      .sort((a, b) => a.start - b.start)
}
const minOf = (hm: string) => { const [h, m] = hm.split(':').map(Number); return (h || 0) * 60 + (m || 0) }
function addTimes() {
  const e = edit.value
  if (!e || !addFrom.value || !addTo.value) return
  const start = minOf(addFrom.value)
  let end = minOf(addTo.value)
  if (end <= start) end += 1440 // past midnight
  // a time typed over ones already there takes their place, as a picked one does
  e.spans = [...e.spans.filter(s => !(s.start < end && start < s.end)), { start, end, label: '', post: addPost.value }].sort((a, b) => a.start - b.start)
}
async function saveCell() {
  const e = edit.value
  if (!e) return
  busy.value = true
  try {
    if (e.mode === 'week') {
      await put(`${base}/cell`, { day: e.day, who: e.who, shifts: e.spans })
      edit.value = null; await load()
    } else {
      await put(`${base}/template/cell`, { weekday: e.weekday, who: e.who, shifts: e.spans })
      edit.value = null; await loadTemplate()
    }
    error.value = ''
  } catch (x) { say(x) }
  busy.value = false
}
// a shift given up for the post to take; an open one given or taken away
async function act(s: RotaShift, action: 'open' | 'assign' | 'delete', who = '') {
  if (action === 'delete' && !confirm(t('ro.delete_sure'))) return
  busy.value = true
  try {
    await post(`${base}/shifts/${s.id}/${action}`, { who })
    edit.value = null; giving.value = null; notice.value = t('ro.done_' + action, { name: nameOf(who) }); error.value = ''
    await load()
  } catch (x) { say(x) }
  busy.value = false
}
const giving = ref<RotaShift | null>(null)
const giveTo = ref('')
const takers = computed(() => {
  const s = giving.value
  if (!s || !w.value) return []
  return w.value.people.filter(p => p.user_id !== null || p.staff_id !== null)
    .map(p => ({ p, busy: shiftsAt(p.who, s.day).length > 0, off: !!leaveAt(p.who, s.day), fits: !s.post || p.posts.some(x => postKey(x) === s.post) }))
    .sort((a, b) => Number(b.fits) - Number(a.fits) || Number(a.busy) - Number(b.busy))
})
// opens on whoever the shift came from, unless they cannot take it (on leave, a shift already that day): then on
// nobody, so 给他 is not offered for a person the server will refuse (review R11 F03-17)
function openGive(s: RotaShift) {
  giving.value = s
  const from = takers.value.find(x => x.p.who === s.from_who)
  giveTo.value = from && !from.off && !from.busy ? from.p.who : ''
}

// ---- the week's buttons ----
async function weekAct(action: 'copy' | 'template' | 'save_template') {
  if (!w.value) return
  const ask = action === 'save_template' ? 'ro.save_template_sure' : w.value.made ? 'ro.replace_sure' : ''
  if (ask && !confirm(t(ask))) return
  busy.value = true
  try {
    await post(`${base}/week/${action}`, { week: w.value.monday })
    notice.value = t('ro.done_' + action); error.value = ''
    await load()
  } catch (e) { say(e) }
  busy.value = false
}
async function publish() {
  if (!w.value) return
  busy.value = true
  try {
    const r = await post<{ sent: number }>(`${base}/publish`, { week: w.value.monday })
    notice.value = r.sent ? t('ro.sent', { n: r.sent }) : t('ro.sent_none'); error.value = ''
    await load()
  } catch (e) { say(e) }
  busy.value = false
}
const publishN = computed(() => w.value ? (w.value.published_at ? w.value.changes : w.value.people.filter(p => p.hours > 0).length) : 0)

// ---- the template ----
const tmpl = ref<RotaTemplate | null>(null)
async function loadTemplate() {
  try { tmpl.value = await get<RotaTemplate>(`${base}/template?lang=${locale.value}`); error.value = '' } catch (e) { say(e) }
}
const tmplRows = computed(() => tmpl.value ? rowsOf(tmpl.value.groups, tmpl.value.people) : [])
const order = [1, 2, 3, 4, 5, 6, 0]

// ---- the rules: the least people, the hours cap ----
const mins = ref<RotaMin[]>([])
const hoursMax = ref(48)
const grace = ref(5)
const postKeys = computed(() => (w.value?.groups ?? []).filter(g => !['manager', 'desk', 'service', 'none'].includes(g.key)))
function rulesFromWeek() { mins.value = (w.value?.mins ?? []).map(m => ({ ...m })); hoursMax.value = w.value?.hours_max ?? 48; grace.value = w.value?.grace ?? 5 }
const addMin = () => mins.value.push({ id: 0, post: postKeys.value[0]?.key ?? '', days: 127, start: 600, end: 1020, label: '', min: 1 })
const flip = (m: RotaMin, wd: number) => { m.days ^= 1 << wd }
const timeOf = (m: number) => clock(m % 1440)
// the start moved: startAt keeps the end in step (review 5b80f72 F03-19)
function setTime(m: RotaMin, which: 'start' | 'end', v: string) {
  const x = minOf(v)
  if (which === 'start') [m.start, m.end] = startAt(m.start, m.end, x)
  else m.end = x <= m.start ? x + 1440 : x
}
function useChoice(m: RotaMin, c: RotaChoice) { m.start = c.start; m.end = c.end; m.label = c.label === '@all' ? '' : c.label }
async function saveRules() {
  busy.value = true
  try {
    mins.value = (await put<{ mins: RotaMin[] }>(`${base}/mins`, { mins: mins.value })).mins
    await put(`${base}/settings`, { hours_max: hoursMax.value, grace: grace.value })
    notice.value = t('ro.saved'); error.value = ''
    await load(); rulesFromWeek()
  } catch (e) { say(e) }
  busy.value = false
}
function daysText(bits: number): string {
  if (bits === 127) return t('ro.every_day')
  if (bits === 62) return t('ro.weekdays')
  if (bits === 65) return t('ro.weekend')
  return order.filter(wd => bits & (1 << wd)).map(weekdayName).join('')
}

function go(which: Tab) {
  tab.value = which; error.value = ''; notice.value = ''; edit.value = null
  void router.replace({ query: { ...route.query, tab: which === 'week' ? undefined : which } })
  if (which === 'template') void loadTemplate()
  if (which === 'rules') rulesFromWeek()
}
onMounted(async () => {
  await load()
  if (tab.value === 'template') await loadTemplate()
  if (tab.value === 'rules') rulesFromWeek()
})
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page" data-testid="rota">
      <div class="ox-head">
        <div><h1>{{ t('ro.nav') }}</h1><p class="ox-sub">{{ t('ro.sub') }}</p></div>
        <div v-if="tab === 'week' && w" class="ox-acts">
          <div class="ro-weeknav">
            <button class="btn" :aria-label="t('ro.prev')" data-testid="ro-prev" @click="move(-1)"><span class="rtl-flip">‹</span></button>
            <button class="ro-range" data-testid="ro-range" :title="t('ro.this_week')" @click="thisWeek">{{ range }}</button>
            <button class="btn" :aria-label="t('ro.next')" data-testid="ro-next" @click="move(1)"><span class="rtl-flip">›</span></button>
          </div>
          <button data-help="ro-copy" class="btn" :disabled="busy" data-testid="ro-copy" @click="weekAct('copy')">{{ t('ro.copy') }}</button>
          <button class="btn" :disabled="busy || !w.has_template" data-testid="ro-from-template" @click="weekAct('template')">{{ t('ro.from_template') }}</button>
          <button class="btn" :disabled="busy" data-testid="ro-save-template" @click="weekAct('save_template')">{{ t('ro.save_template') }}</button>
          <button data-help="ro-publish" class="btn primary" :disabled="busy || (!!w.published_at && !w.changes)" data-testid="ro-publish" @click="publish">
            {{ w.published_at ? (w.changes ? t('ro.publish_n', { n: w.changes }) : t('ro.published')) : t('ro.publish') }}</button>
        </div>
      </div>
      <nav class="ox-tabs">
        <button :class="{ on: tab === 'week' }" data-tab="week" @click="go('week')">{{ t('ro.tab.week') }}</button>
        <button :class="{ on: tab === 'template' }" data-tab="template" @click="go('template')">{{ t('ro.tab.template') }}</button>
        <button :class="{ on: tab === 'rules' }" data-tab="rules" @click="go('rules')">{{ t('ro.tab.rules') }}</button>
      </nav>
      <div v-if="error" class="banner bad" data-testid="ro-error">{{ error }}</div>
      <div v-if="notice" class="banner ok" data-testid="ro-notice">{{ notice }}</div>

      <!-- the week -->
      <section v-if="tab === 'week' && w" class="ro-wrap">
        <div class="ox-panel flush ro-sheet">
          <div class="ro-legend small">
            <span class="muted">{{ w.choices.some(c => c.label) ? t('ro.legend_shifts') : t('ro.legend_hours') }}</span>
            <span v-for="c in w.choices" :key="c.start + '-' + c.end + c.label" class="ro-chip" :class="chipClass(c)" :style="chipStyle(c)">
              {{ spanLabel(c) || t('ro.hours') }} {{ spanTimes(c) }}</span>
            <span class="grow"></span>
            <span class="ro-key leave">{{ t('ro.leave') }}</span><span class="ro-key open">{{ t('ro.open') }}</span>
            <span class="ro-key ask">{{ t('ro.ask') }}</span><span class="ro-key changed">{{ t('ro.changed') }}</span>
          </div>
          <div v-if="!w.made" class="ro-note small" data-testid="ro-not-made">{{ w.has_template ? t('ro.not_made') : t('ro.empty_week') }}</div>
          <div class="ox-scroll">
            <table class="ro-grid">
              <thead>
                <tr>
                  <th class="ro-who-h">{{ t('ro.person_hours') }}</th>
                  <th v-for="d in w.days" :key="d" :class="{ today: d === w.today }">
                    <span class="small">{{ weekdayName(new Date(d + 'T00:00:00Z').getUTCDay()) }}</span><b>{{ md(d) }}</b>
                    <span v-if="d === w.today" class="small"> {{ t('ro.today') }}</span></th>
                </tr>
              </thead>
              <tbody>
                <template v-for="r in rows" :key="r.g.key">
                  <tr class="ro-group"><td :colspan="8">{{ groupName(r.g) }}<span v-if="groupHint(r.g.key)" class="muted"> · {{ groupHint(r.g.key) }}</span></td></tr>
                  <tr v-for="p in r.people" :key="p.who" :data-who="p.who" :data-name="p.name">
                    <th class="ro-who">
                      <b>{{ p.name }}</b>
                      <span class="small" :class="p.over ? 'bad' : 'muted'" data-testid="ro-hours">
                        {{ t('ro.n_hours', { n: trimHours(p.hours) }) }}<template v-if="p.over"> · {{ t('ro.over', { n: w.hours_max }) }}</template></span>
                    </th>
                    <td v-for="d in w.days" :key="d" class="ro-cell" :class="{ today: d === w.today, changed: changedAt(p.who, d) }" :data-day="d">
                      <button class="ro-cellbtn" @click="openCell(p.who, d)">
                        <span v-if="leaveAt(p.who, d)" class="ro-leave" :data-request="leaveAt(p.who, d)!.request_id">
                          {{ t('ro.leave') }}<small>{{ leaveText(leaveAt(p.who, d)!) }}</small></span>
                        <span v-else-if="askAt(p.who, d)" class="ro-ask">{{ t('ro.ask') }}<small>{{ leaveText(askAt(p.who, d)!) }}</small></span>
                        <span v-for="s in shiftsAt(p.who, d)" :key="s.id + '-' + s.start" class="ro-chip" :class="[chipClass(s), { changed: s.changed, kept: s.leave_request_id }]"
                          :style="chipStyle(s)" :data-shift="s.id">
                          <b>{{ spanLabel(s) || spanTimes(s) }}</b><small v-if="spanLabel(s)">{{ spanTimes(s) }}</small>
                          <small v-if="s.from_who" class="ro-from">{{ t('ro.for', { name: nameOf(s.from_who) }) }}</small>
                          <small v-if="s.leave_request_id && !s.from_who" class="ro-from bad">{{ t('ro.kept') }}</small>
                        </span>
                        <span v-if="!shiftsAt(p.who, d).length && !leaveAt(p.who, d) && !askAt(p.who, d)" class="ro-rest">{{ t('ro.rest') }}</span>
                        <span v-if="clashAt(p.who, d)" class="ro-clash">{{ t('ro.clash', { store: clashAt(p.who, d)!.store }) }}</span>
                      </button>
                    </td>
                  </tr>
                </template>
                <tr v-if="anyOpen" class="ro-openrow" data-testid="ro-open-row">
                  <th class="ro-who"><b>{{ t('ro.open') }}</b><span class="small muted">{{ t('ro.open_hint') }}</span></th>
                  <td v-for="d in w.days" :key="d" class="ro-cell" :data-day="d">
                    <button v-for="s in openAt(d)" :key="s.id" class="ro-chip open" :data-shift="s.id" @click="openGive(s)">
                      <b>{{ t('ro.open') }} {{ spanLabel(s) }}</b><small>{{ spanTimes(s) }}<template v-if="s.post"> · {{ postName(s.post, w.groups) }}</template></small>
                      <small v-if="s.from_who">{{ t('ro.from', { name: nameOf(s.from_who) }) }}</small>
                    </button>
                  </td>
                </tr>
                <tr class="ro-foot">
                  <th class="ro-who small muted">{{ t('ro.heads') }}</th>
                  <td v-for="d in w.days" :key="d" class="small" :data-day="d">
                    {{ t('ro.n_people', { n: heads(d) }) }}
                    <div v-for="s in shortAt(d)" :key="s.post + s.start" class="bad" data-testid="ro-short"
                      :title="t('ro.short', { post: s.post ? postName(s.post, w.groups) : t('ro.any_post'), at: s.label || spanTimes(s), n: s.min - s.have })">
                      {{ t('ro.short_n', { n: s.min - s.have }) }}</div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-if="!rows.length" class="ox-empty">{{ t('ro.no_people') }}</p>
        </div>

        <aside class="ro-side">
          <div class="ox-panel" data-testid="ro-todo">
            <div class="ox-panel-h"><h2>{{ t('ro.todo') }}</h2><span v-if="todo" class="ox-pill brand plain n">{{ todo }}</span></div>
            <router-link v-for="a in w.asks" :key="a.request_id" class="ro-item" :to="`/merchant/requests?id=${a.request_id}`" data-testid="ro-ask">
              <b>🏖️ {{ t('ro.ask_item', { name: nameOf(a.who), kind: leaveText(a) }) }}</b>
              <span class="small muted">{{ a.first === a.last ? dayText(a.first) : `${dayText(a.first)} – ${dayText(a.last)}` }} · {{ a.no }}</span></router-link>
            <button v-for="s in w.shifts.filter(x => x.open)" :key="s.id" class="ro-item" data-testid="ro-open-item" @click="openGive(s)">
              <b>{{ t('ro.open_item', { day: dayText(s.day), at: spanLabel(s) || spanTimes(s) }) }}</b>
              <span class="small muted">{{ s.from_who ? t('ro.from', { name: nameOf(s.from_who) }) : '' }} {{ t('ro.give_who') }}</span></button>
            <div v-for="s in w.short" :key="s.day + s.post + s.start" class="ro-item">
              <b class="bad">{{ t('ro.short', { post: s.post ? postName(s.post, w.groups) : t('ro.any_post'), at: s.label || spanTimes(s), n: s.min - s.have }) }}</b>
              <span class="small muted">{{ dayText(s.day) }} · {{ t('ro.have_of', { have: s.have, min: s.min }) }}</span></div>
            <div v-for="p in overPeople" :key="p.who" class="ro-item">
              <b>{{ t('ro.over_item', { name: p.name, n: trimHours(p.hours) }) }}</b><span class="small muted">{{ t('ro.over_hint', { n: w.hours_max }) }}</span></div>
            <div v-for="c in w.clashes" :key="c.who + c.day + c.start" class="ro-item">
              <b class="bad">{{ t('ro.clash_item', { name: nameOf(c.who), day: dayText(c.day), store: c.store }) }}</b></div>
            <p v-if="!todo" class="small muted">{{ t('ro.todo_none') }}</p>
          </div>
          <div class="ox-panel" data-testid="ro-publish-card">
            <div class="ox-panel-h"><h2>{{ t('ro.publish_h') }}</h2></div>
            <p v-if="w.published_at" class="small">{{ t('ro.published_at', { at: whenText(w.published_at), by: w.published_by }) }}
              {{ w.changes ? t('ro.changes_wait', { n: w.changes }) : t('ro.no_changes') }}</p>
            <p v-else class="small">{{ t('ro.not_published', { n: publishN }) }}</p>
            <p class="small muted">{{ t('ro.publish_hint') }}</p>
          </div>
          <div v-if="w.service" class="ox-panel small muted">{{ t('ro.service_hint') }}</div>
        </aside>
      </section>

      <!-- the week as it usually is -->
      <section v-else-if="tab === 'template' && tmpl" class="ox-panel flush ro-sheet" data-testid="ro-template">
        <div class="ro-note small">{{ t('ro.template_hint') }}</div>
        <div class="ox-scroll">
          <table class="ro-grid">
            <thead><tr><th class="ro-who-h">{{ t('ro.person_hours') }}</th><th v-for="wd in order" :key="wd">{{ weekdayName(wd) }}</th></tr></thead>
            <tbody>
              <template v-for="r in tmplRows" :key="r.g.key">
                <tr class="ro-group"><td :colspan="8">{{ groupName(r.g) }}</td></tr>
                <tr v-for="p in r.people" :key="p.who" :data-who="p.who" :data-name="p.name">
                  <th class="ro-who"><b>{{ p.name }}</b><span class="small muted">{{ t('ro.n_hours', { n: trimHours(p.hours) }) }}</span></th>
                  <td v-for="wd in order" :key="wd" class="ro-cell" :data-weekday="wd">
                    <button class="ro-cellbtn" @click="openTemplateCell(p.who, wd)">
                      <span v-for="s in tmpl.week[p.who]?.[wd] ?? []" :key="s.start" class="ro-chip" :class="chipClass(s)" :style="chipStyle(s)">
                        <b>{{ spanLabel(s) || spanTimes(s) }}</b><small v-if="spanLabel(s)">{{ spanTimes(s) }}</small></span>
                      <span v-if="!(tmpl.week[p.who]?.[wd] ?? []).length" class="ro-rest">{{ t('ro.rest') }}</span>
                    </button>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
      </section>

      <!-- the least people, the hours cap -->
      <section v-else-if="tab === 'rules' && w" class="ox-split" data-testid="ro-rules">
        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('ro.mins') }}</h2><span class="grow"></span><button class="btn small" data-testid="ro-min-add" @click="addMin">＋ {{ t('ro.min_add') }}</button></div>
          <p class="small muted">{{ t('ro.mins_hint') }}</p>
          <div v-for="(m, i) in mins" :key="i" class="ro-min" data-testid="ro-min">
            <div class="row wrap">
              <select v-model="m.post" :aria-label="t('ro.post')"><option value="">{{ t('ro.any_post') }}</option>
                <option v-for="g in postKeys" :key="g.key" :value="g.key">{{ groupName(g) }}</option></select>
              <input :value="timeOf(m.start)" type="time" :aria-label="t('ro.from_at')" @change="setTime(m, 'start', ($event.target as HTMLInputElement).value)" />
              <input :value="timeOf(m.end)" type="time" :aria-label="t('ro.to_at')" @change="setTime(m, 'end', ($event.target as HTMLInputElement).value)" />
              <label class="ro-n">{{ t('ro.at_least') }}<input v-model.number="m.min" type="number" min="1" max="50" data-testid="ro-min-n" /></label>
              <button class="btn link" :aria-label="t('ro.remove')" @click="mins.splice(i, 1)">×</button>
            </div>
            <div class="ox-chips">
              <button v-for="wd in order" :key="wd" type="button" :class="{ on: m.days & (1 << wd) }" @click="flip(m, wd)">{{ weekdayName(wd) }}</button>
              <button v-for="c in w.choices.filter(x => x.label)" :key="'c' + c.start + c.label" type="button" class="ro-use" @click="useChoice(m, c)">{{ spanLabel(c) }}</button>
            </div>
          </div>
          <p v-if="!mins.length" class="small muted">{{ t('ro.mins_none') }}</p>
        </div>
        <div class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('ro.hours_h') }}</h2></div>
          <label class="ro-setrow">{{ t('ro.hours_max') }}<input v-model.number="hoursMax" type="number" min="1" max="168" data-testid="ro-hours-max" /></label>
          <p class="small muted">{{ t('ro.hours_hint') }}</p>
          <label class="ro-setrow">{{ t('ro.grace') }}<input v-model.number="grace" type="number" min="0" max="60" data-testid="ro-grace" /></label>
          <p class="small muted">{{ t('ro.grace_hint') }}</p>
          <button class="btn primary" :disabled="busy" data-testid="ro-rules-save" @click="saveRules">{{ t('ro.save') }}</button>
        </div>
      </section>
    </div>

    <!-- one cell -->
    <div v-if="edit" class="sheet-mask" @click.self="edit = null">
      <div class="sheet ox-sheet" data-testid="ro-cell-sheet">
        <div class="sheet-head row between">
          <h2>{{ personOf(edit.who)?.name }} · {{ edit.mode === 'week' ? dayText(edit.day) : t('ro.every', { day: weekdayName(edit.weekday) }) }}</h2>
          <button class="btn link" :aria-label="t('close')" @click="edit = null">×</button></div>
        <div class="sheet-body stack">
          <div v-if="error" class="banner bad small">{{ error }}</div>
          <div v-if="edit.mode === 'week' && leaveAt(edit.who, edit.day)" class="ro-warn small">
            {{ t('ro.on_leave', { kind: leaveText(leaveAt(edit.who, edit.day)!) }) }}</div>
          <div v-if="choices.length" class="stack">
            <span class="small muted">{{ t('ro.tap') }}</span>
            <div class="ox-chips">
              <button v-for="c in choices" :key="c.start + '-' + c.end + c.label" type="button" :class="{ on: edit.spans.some(s => same(s, c)) }"
                :data-choice="c.label || spanTimes(c)" @click="toggle(c)">{{ spanLabel(c) || t('ro.hours') }} {{ spanTimes(c) }}</button>
            </div>
          </div>
          <div class="stack">
            <span class="small muted">{{ t('ro.or_write') }}</span>
            <div class="row wrap ro-add">
              <input v-model="addFrom" type="time" :aria-label="t('ro.from_at')" data-testid="ro-add-from" />
              <input v-model="addTo" type="time" :aria-label="t('ro.to_at')" data-testid="ro-add-to" />
              <select v-if="postsOf(edit.who).length > 1" v-model="addPost" :aria-label="t('ro.post')">
                <option v-for="k in postsOf(edit.who)" :key="k" :value="k">{{ postName(k, w?.groups ?? tmpl?.groups ?? []) }}</option></select>
              <button class="btn" type="button" data-testid="ro-add" @click="addTimes">＋ {{ t('ro.add') }}</button>
            </div>
          </div>
          <div class="stack" data-testid="ro-cell-spans">
            <div v-for="(s, i) in edit.spans" :key="i" class="row between ro-span">
              <span><b>{{ spanLabel(s) || t('ro.shift') }}</b> {{ spanClock(s) }} <span class="muted small">· {{ t('ro.n_hours', { n: trimHours(hoursOf(s)) }) }}</span></span>
              <span class="row">
                <template v-if="edit.mode === 'week'">
                  <button v-for="x in edit.shifts.filter(y => y.id && same(y, s))" :key="x.id" class="btn small" :disabled="busy" data-testid="ro-give-up"
                    @click="act(x, 'open')">{{ t('ro.give_up') }}</button>
                </template>
                <button class="btn link" :aria-label="t('ro.remove')" @click="edit.spans.splice(i, 1)">×</button>
              </span>
            </div>
            <p v-if="!edit.spans.length" class="small muted">{{ t('ro.rest_day') }}</p>
          </div>
          <p v-if="edit.mode === 'week' && !w?.made" class="small muted">{{ t('ro.makes_week') }}</p>
          <button class="btn primary block" :disabled="busy" data-testid="ro-cell-save" @click="saveCell">{{ t('ro.save') }}</button>
        </div>
      </div>
    </div>

    <!-- an open shift: given to someone, or taken away -->
    <div v-if="giving" class="sheet-mask" @click.self="giving = null">
      <div class="sheet ox-sheet" data-testid="ro-give-sheet">
        <div class="sheet-head row between">
          <h2>{{ t('ro.open') }} · {{ dayText(giving.day) }} {{ spanLabel(giving) }} {{ spanTimes(giving) }}</h2>
          <button class="btn link" :aria-label="t('close')" @click="giving = null">×</button></div>
        <div class="sheet-body stack">
          <p v-if="giving.from_who" class="small muted">{{ t('ro.from', { name: nameOf(giving.from_who) }) }}</p>
          <select v-model="giveTo" data-testid="ro-give-to">
            <option value="">{{ t('ro.give_who') }}</option>
            <option v-for="x in takers" :key="x.p.who" :value="x.p.who" :disabled="x.off || x.busy">{{ x.p.name }} · {{ t('ro.n_hours', { n: trimHours(x.p.hours + hoursOf(giving)) }) }}{{
              x.off ? ' · ' + t('ro.leave') : x.busy ? ' · ' + t('ro.has_shift') : '' }}{{ x.fits ? '' : ' · ' + t('ro.other_post') }}</option>
          </select>
          <button class="btn primary block" :disabled="busy || !giveTo" data-testid="ro-give" @click="act(giving, 'assign', giveTo)">{{ t('ro.give') }}</button>
          <button class="btn block danger" :disabled="busy" data-testid="ro-delete" @click="act(giving, 'delete')">{{ t('ro.delete') }}</button>
          <p class="small muted">{{ t('ro.give_hint') }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ro-weeknav { display: inline-flex; align-items: stretch; }
.ro-weeknav .btn { border-radius: 0; padding: 6px 12px; }
.ro-weeknav .btn:first-child { border-start-start-radius: 10px; border-end-start-radius: 10px; }
.ro-weeknav .btn:last-child { border-start-end-radius: 10px; border-end-end-radius: 10px; }
.ro-range { border: 0; background: #2f1810; color: #fff; font: inherit; font-weight: 700; padding: 6px 16px; cursor: pointer; font-variant-numeric: tabular-nums; }
.ro-wrap { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 14px; align-items: start; }
.ro-wrap > * { min-width: 0; }
.ro-sheet { overflow: hidden; }
.ro-legend { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; padding: 10px 14px; border-bottom: 1px solid var(--line); }
.ro-note { padding: 8px 14px; background: #fdf3df; color: #6b4a12; border-bottom: 1px solid #f1d9a6; }
.ro-grid { width: 100%; border-collapse: separate; border-spacing: 0; min-width: 860px; table-layout: fixed; }
.ro-grid th, .ro-grid td { border-bottom: 1px solid #f0e6d8; padding: 4px; vertical-align: top; }
.ro-grid thead th { font-weight: 600; text-align: center; padding: 8px 4px; background: #fff; display: table-cell; }
.ro-grid thead th b { display: block; font-size: 15px; }
.ro-grid thead th.today { color: var(--brand); }
.ro-who-h, .ro-who { width: 150px; text-align: start !important; position: sticky; inset-inline-start: 0; background: #fff; z-index: 1; }
.ro-who { display: table-cell; font-weight: 400; padding: 8px 10px !important; }
.ro-who b { display: block; }
.ro-group td { background: #fbf4ea; font-size: 13px; font-weight: 600; color: #5b4636; padding: 5px 10px; }
.ro-cell.today { background: #fff7f3; }
.ro-cell.changed .ro-cellbtn { outline: 2px solid var(--bad); outline-offset: -2px; }
.ro-cellbtn { width: 100%; min-height: 48px; display: grid; gap: 3px; align-content: start; border: 0; background: none; padding: 2px; cursor: pointer; font: inherit; color: inherit; border-radius: 8px; }
.ro-cellbtn:hover { background: #fbf4ea; }
.ro-chip { display: grid; justify-items: center; gap: 0; border: 1px solid transparent; border-radius: 8px; padding: 4px 6px; font-size: 13px; line-height: 1.25; background: #f3efe8; color: #5b4636; text-align: center; }
.ro-legend .ro-chip { display: inline-block; padding: 2px 10px; }
.ro-chip small { font-size: 11.5px; opacity: .85; }
.ro-chip.early { background: #e6f2e2; color: #2f6b2a; border-color: #cfe5c9; }
.ro-chip.late { background: #e5eefb; color: #1d4f91; border-color: #cddcf3; }
.ro-chip.all { background: #efeafc; color: #5b3fa8; border-color: #ddd3f6; }
.ro-chip.changed { box-shadow: 0 0 0 2px var(--bad); }
.ro-chip.kept { box-shadow: 0 0 0 2px #e0a12b; }
.ro-chip.open { width: 100%; background: #fff; border: 1.5px dashed var(--bad); color: var(--bad); cursor: pointer; font: inherit; font-size: 13px; }
.ro-from { font-size: 11px; }
.ro-from.bad { color: var(--bad); }
.ro-leave, .ro-ask { display: grid; justify-items: center; border-radius: 8px; padding: 6px; font-size: 13px; font-weight: 700;
  background: repeating-linear-gradient(135deg, #fdf0d9 0 8px, #fbe6bf 8px 16px); color: #9a5b00; border: 1px solid #f1d9a6; }
.ro-leave small, .ro-ask small { font-weight: 400; font-size: 11.5px; }
.ro-ask { background: #fff; border-style: dashed; }
.ro-rest { color: #b9a999; font-size: 13px; padding-top: 12px; text-align: center; }
.ro-clash { font-size: 11px; color: #fff; background: var(--bad); border-radius: 6px; padding: 1px 4px; text-align: center; }
.ro-openrow th, .ro-openrow td { background: #fffafa; }
.ro-foot td, .ro-foot th { text-align: center; padding: 8px 4px; background: #fffdf9; }
.ro-key { font-size: 12px; border-radius: 6px; padding: 2px 8px; border: 1px solid var(--line); }
.ro-key.leave { background: repeating-linear-gradient(135deg, #fdf0d9 0 6px, #fbe6bf 6px 12px); color: #9a5b00; }
.ro-key.open { border: 1.5px dashed var(--bad); color: var(--bad); }
.ro-key.ask { border: 1px dashed #e0a12b; color: #9a5b00; }
.ro-key.changed { border: 2px solid var(--bad); color: var(--bad); }
.ro-side { display: grid; gap: 14px; position: sticky; top: 12px; }
.ro-item { display: grid; gap: 2px; padding: 8px 0; border: 0; border-bottom: 1px solid #f0e6d8; background: none; text-align: start; font: inherit; color: inherit; text-decoration: none; cursor: pointer; width: 100%; }
.ro-item:last-of-type { border-bottom: 0; }
.bad { color: var(--bad); }
.ro-warn { border: 1px solid #f1d9a6; background: #fdf3df; color: #6b4a12; border-radius: 10px; padding: 8px 10px; }
.ro-add input { flex: 1 1 110px; min-width: 0; }
.ro-span { padding: 6px 0; border-bottom: 1px solid #f0e6d8; gap: 8px; }
.ro-min { display: grid; gap: 6px; padding: 10px 0; border-bottom: 1px solid #f0e6d8; }
.ro-min .row > * { flex: 1 1 100px; min-width: 0; }
.ro-min .row > .btn.link { flex: none; }
.ro-n { display: flex; gap: 6px; align-items: center; white-space: nowrap; }
.ro-n input { width: 70px; }
.ro-use { border-style: dashed !important; }
.ro-setrow { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 8px 0; }
.ro-setrow input { width: 90px; }
@media (max-width: 1180px) { .ro-wrap { grid-template-columns: minmax(0, 1fr); } .ro-side { position: static; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); } }
</style>
