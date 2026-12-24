<script setup lang="ts">
// The host's page of a meetup (docs/MEETUP_DESIGN.md HZ17–HZ22, 效果图 06):
// who goes, who waits for the host, who waits for a place, who left; their
// answers, only here; let in, decline, remove. Before the deadline "就这些人，
// 去！" makes it on with those going, the deadline can be put off once; a
// meetup for those with its link gets a new link; calling it off wants a
// reason, told to everyone. Its group may be opened or closed (HZ40); one
// held every week skips a week or stops (HZ39); one over is held again (HZ38).
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import {
  cancelMeetup, countText, extendMeetup, goAnyway, meetupDecide, meetupError, meetupPage, meetupPeople, meetupSeriesDo, newMeetupLink, ownMeetup,
  progressText, setMeetupGroup, spanText, whenText, type MeetupPage, type MeetupPerson,
} from '../../meetups'
import { avatarOf } from '../../posts'
import PlazaPage from '../plaza/PlazaPage.vue'
import MeetupCheckin from './MeetupCheckin.vue'
import LevelBadge from '../../level/LevelBadge.vue'

const props = defineProps<{ code: string }>()
const router = useRouter()
const TABS = ['going', 'pending', 'wait', 'out'] as const
type Tab = typeof TABS[number]
const m = ref<MeetupPage | null>(null), people = ref<MeetupPerson[]>([])
const tab = ref<Tab>('going'), error = ref(''), note = ref(''), busy = ref(false)
const cancelling = ref(false), why = ref(''), extending = ref(false), until = ref('')
const open = ref<string>(''), checking = ref(false)

async function load() {
  error.value = ''
  try {
    const pg = await meetupPage(props.code)
    if (pg.mine !== 'host') { error.value = t('hz.e.not_host'); return }
    const [x, p] = await Promise.all([ownMeetup(pg.id), meetupPeople(pg.id)])
    m.value = x; people.value = p.people
    if (tab.value === 'going' && !p.people.some(q => q.status === 'going') && p.people.some(q => q.status === 'pending')) tab.value = 'pending'
  } catch (e) { error.value = meetupError(e) }
}
onMounted(load)

const inTab = (p: MeetupPerson, k: Tab) => k === 'out' ? ['left', 'declined', 'removed', 'missed'].includes(p.status) : p.status === k
const shown = computed(() => people.value.filter(p => inTab(p, tab.value)))
const count = (k: Tab) => people.value.filter(p => inTab(p, k)).length
const live = computed(() => !!m.value && ['signing', 'full', 'closed', 'review', 'folded'].includes(m.value.phase))
const beforeClose = computed(() => !!m.value && Date.parse(m.value.closes_at) > Date.now())
const canGo = computed(() => live.value && beforeClose.value && !m.value!.on && m.value!.going >= 3)
const canExtend = computed(() => live.value && !m.value!.on && !m.value!.extended && Date.parse(m.value!.starts_at) - Date.now() > 30 * 60e3)
const late = computed(() => !!m.value && Date.parse(m.value.starts_at) - Date.now() < 24 * 3600e3)
const over = computed(() => !!m.value && ['done', 'cancelled'].includes(m.value.phase))
const mayGroup = computed(() => !!m.value && m.value.host_kind === 'customer' && (live.value || m.value.phase === 'started'))
const pad = (n: number) => String(n).padStart(2, '0')
const localInput = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const extendMax = computed(() => m.value ? localInput(new Date(Date.parse(m.value.starts_at) - 30 * 60e3)) : '')
const extendMin = computed(() => m.value ? localInput(new Date(Math.max(Date.parse(m.value.closes_at), Date.now()) + 60e3)) : '')

function say(s: string) { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 2600) }
async function act(f: () => Promise<unknown>, done = '') {
  if (busy.value) return
  busy.value = true
  try { await f(); if (done) say(done); await load() } catch (e) { say(meetupError(e)) }
  busy.value = false
}
const decide = (p: MeetupPerson, what: 'approve' | 'decline' | 'remove' | 'noshow' | 'clear') => {
  if (what === 'remove' && !confirm(t('hz.m.remove_ok', { name: p.name }))) return
  if (what === 'noshow' && !confirm(t('hz.ns.ok', { name: p.name }))) return
  void act(() => meetupDecide(m.value!.id, p.handle ?? '', what))
}
const go = () => { if (m.value && confirm(t('hz.m.go_ok', { n: m.value.going }))) void act(() => goAnyway(m.value!.id), t('hz.pg.on')) }
const extend = () => { if (m.value && until.value) void act(async () => { await extendMeetup(m.value!.id, new Date(until.value).toISOString()); extending.value = false }) }
const relink = () => {
  if (!m.value || !confirm(t('hz.m.link_ok'))) return
  void act(async () => { const r = await newMeetupLink(m.value!.id); say(t('hz.m.link_done')); void router.replace(`/events/${r.code}/manage`) })
}
const group = (on: boolean) => {
  if (!m.value || (!on && !confirm(t('hz.m.group_off_ok')))) return
  void act(() => setMeetupGroup(m.value!.id, on))
}
const series = (what: 'skip' | 'unskip' | 'stop') => {
  if (!m.value || (what === 'stop' && !confirm(t('hz.m.stop_ok')))) return
  void act(() => meetupSeriesDo(m.value!.id, what))
}
async function cancel() {
  if (!m.value || !why.value.trim() || busy.value) return
  busy.value = true
  try { await cancelMeetup(m.value.id, why.value.trim()); cancelling.value = false; void router.replace(`/events/${props.code}`) } catch (e) { say(meetupError(e)) }
  busy.value = false
}
const initial = (p: MeetupPerson) => [...p.name][0] ?? ''
</script>

<template>
  <PlazaPage channel="events" :title="t('hz.m.title')" :back="`/events/${code}`" :open="false" narrow tab="me">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-else-if="!m" class="muted">{{ t('loading') }}</div>
    <div v-else class="mm" data-testid="meetup-manage-page">
      <section class="card sum">
        <router-link :to="`/events/${m.code}`" class="tt"><b>{{ m.title }}</b> ›</router-link>
        <small>{{ spanText(m) }}</small>
        <span>{{ countText(m) }}<template v-if="progressText(m)"> · {{ progressText(m) }}</template></span>
        <button v-if="m.checkin && m.checkin_open" type="button" class="btn primary" data-testid="meetup-checkin-open" @click="checking = true">
          {{ t('hz.ci.open') }}</button>
        <small v-else-if="m.checkin && !['done', 'cancelled', 'removed'].includes(m.phase)" class="muted">{{ t('hz.ci.shut') }}</small>
        <p v-if="m.noshow_open" class="warn small" data-testid="meetup-noshow-tip">{{ t('hz.ns.tip') }}</p>
      </section>
      <section v-if="live" class="card tools">
        <button v-if="canGo" type="button" class="btn primary" :disabled="busy" data-testid="meetup-go" @click="go">{{ t('hz.m.go') }}</button>
        <button v-if="canExtend" type="button" class="btn" data-testid="meetup-extend" @click="extending = !extending; until = extendMax">{{ t('hz.m.extend') }}</button>
        <button v-if="m.audience === 'link'" type="button" class="btn" :disabled="busy" data-testid="meetup-relink" @click="relink">{{ t('hz.m.link') }}</button>
        <button type="button" class="btn danger" data-testid="meetup-cancel" @click="cancelling = true">{{ t('hz.m.cancel') }}</button>
        <div v-if="extending" class="ext"><label>{{ t('hz.m.extend_to') }} <input v-model="until" type="datetime-local" :min="extendMin" :max="extendMax" data-testid="meetup-extend-at" /></label>
          <button type="button" class="btn small primary" :disabled="busy || !until" data-testid="meetup-extend-go" @click="extend">{{ t('hz.m.done') }}</button>
          <small class="muted">{{ t('hz.m.extend_note') }}</small></div>
      </section>
      <section v-if="over && m.host_kind === 'customer'" class="card tools">
        <router-link :to="`/events/new?again=${m.code}`" class="btn primary" data-testid="meetup-again">{{ t('hz.m.again') }}</router-link>
      </section>
      <section v-if="mayGroup || m.group_id" class="card side" data-testid="meetup-group-card" :data-on="m.group_on">
        <div class="sh"><b>{{ t('hz.m.group') }}</b>
          <router-link v-if="m.group_id" :to="`/groups/${m.group_id}`" class="linkish" data-testid="meetup-group-open">{{ t('hz.m.group_open') }} ›</router-link></div>
        <small class="muted">{{ t('hz.m.group_note') }}</small>
        <div v-if="mayGroup" class="row">
          <button v-if="!m.group_on" type="button" class="btn small primary" :disabled="busy" data-testid="meetup-group-on" @click="group(true)">{{ t('hz.m.group_on') }}</button>
          <button v-else type="button" class="btn small" :disabled="busy" data-testid="meetup-group-off" @click="group(false)">{{ t('hz.m.group_off') }}</button></div>
      </section>
      <section v-if="m.series" class="card side" data-testid="meetup-series-card">
        <div class="sh"><b>{{ t('hz.m.series', { no: m.series.no, weeks: m.series.weeks }) }}</b></div>
        <small v-if="m.series.stopped" class="muted">{{ t('hz.m.stopped') }}</small>
        <template v-else-if="m.series.next">
          <small data-testid="meetup-series-next" :data-skipped="!!m.series.skipped">{{ t(m.series.skipped ? 'hz.m.series_skipped' : 'hz.m.series_next',
            { no: m.series.next_no ?? 0, when: whenText({ starts_at: m.series.next, tz: m.tz }) }) }}</small>
          <div class="row">
            <button v-if="m.series.skipped" type="button" class="btn small" :disabled="busy" data-testid="meetup-unskip" @click="series('unskip')">{{ t('hz.m.unskip') }}</button>
            <button v-else type="button" class="btn small" :disabled="busy" data-testid="meetup-skip" @click="series('skip')">{{ t('hz.m.skip') }}</button>
            <button type="button" class="btn small danger" :disabled="busy" data-testid="meetup-stop" @click="series('stop')">{{ t('hz.m.stop') }}</button></div>
        </template>
        <small v-else class="muted">{{ t('hz.m.series_done') }}</small>
      </section>

      <nav class="tabs" role="tablist">
        <button v-for="k in TABS" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-tab="k" @click="tab = k">{{ t('hz.m.' + k) }} {{ count(k) }}</button>
      </nav>
      <div class="list" data-testid="meetup-people-list">
        <p v-if="!shown.length" class="muted small empty">{{ t('hz.m.none') }}</p>
        <div v-for="p in shown" :key="p.handle" class="person" :data-handle="p.handle" :data-status="p.status">
          <span class="av" :style="p.color && !avatarOf(p) ? { background: p.color } : {}"><img v-if="avatarOf(p)" :src="avatarOf(p)" alt="" /><template v-else>{{ initial(p) }}</template></span>
          <span class="bd">
            <b>{{ p.name }}<template v-if="p.plus"> {{ t('hz.plus_n', { n: p.plus }) }}</template> <LevelBadge :lv="p.lv" /></b>
            <small>
              <template v-if="tab === 'out'">{{ t('hz.mine.' + p.status) }}</template>
              <template v-if="p.late_leave"> · {{ t('hz.m.late_leave') }}</template>
              <template v-if="p.moved_ok === false"> · {{ t('hz.m.said_no') }}</template>
              <template v-if="p.hidden"> · {{ t('hz.m.hidden') }}</template>
              <template v-if="p.status === 'going' && p.arrived_at"> · ✓ {{ t('hz.ci.mark') }}</template>
              <template v-if="p.noshow_at"> · {{ t('hz.ns.marked') }}</template></small>
            <small v-if="p.status === 'pending' && p.noshows" class="noshows" data-testid="meetup-noshows">{{ t('hz.ns.noshows', { n: p.noshows }) }}</small>
            <button v-if="p.answers.length" type="button" class="linkish small" @click="open = open === p.handle ? '' : (p.handle ?? '')">{{ t('hz.m.answers') }} ▾</button>
            <ol v-if="open === p.handle" class="ans"><li v-for="(a, i) in p.answers" :key="i"><small>{{ m.questions[i] }}</small><span>{{ a }}</span></li></ol>
          </span>
          <span class="ops">
            <template v-if="p.status === 'pending'">
              <button type="button" class="btn small primary" :disabled="busy" data-testid="meetup-approve" @click="decide(p, 'approve')">{{ t('hz.m.approve') }}</button>
              <button type="button" class="btn small" :disabled="busy" data-testid="meetup-decline" @click="decide(p, 'decline')">{{ t('hz.m.decline') }}</button>
            </template>
            <button v-else-if="p.status === 'going' && live" type="button" class="btn small" :disabled="busy" data-testid="meetup-remove" @click="decide(p, 'remove')">{{ t('hz.m.remove') }}</button>
            <template v-else-if="p.status === 'going' && m.noshow_open && !p.arrived_at">
              <button v-if="p.noshow_at" type="button" class="btn small" :disabled="busy" @click="decide(p, 'clear')">{{ t('hz.ci.undo') }}</button>
              <button v-else type="button" class="btn small" :disabled="busy" data-testid="meetup-mark-noshow" @click="decide(p, 'noshow')">{{ t('hz.ns.mark') }}</button>
            </template>
          </span>
        </div>
      </div>
      <p v-if="note" class="toast" data-testid="meetup-note">{{ note }}</p>
    </div>

    <div v-if="cancelling" class="sheet-mask mc" @click.self="cancelling = false">
      <form class="sheet" data-testid="meetup-cancel-sheet" @submit.prevent="cancel">
        <div class="sheet-head"><b>{{ t('hz.m.cancel') }}</b></div>
        <div class="sheet-body">
          <textarea v-model="why" rows="3" maxlength="200" :placeholder="t('hz.m.cancel_note')" data-testid="meetup-cancel-why"></textarea>
          <p v-if="late" class="warn small">{{ t('hz.m.cancel_late') }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="!why.trim() || busy" data-testid="meetup-cancel-go">{{ t('hz.m.cancel_go') }}</button></div>
      </form>
    </div>
    <MeetupCheckin v-if="checking && m" :m="m" :people="people" @close="checking = false; load()" @changed="load" />
  </PlazaPage>
</template>

<style scoped>
.mm { display: grid; gap: 10px; }
.sum { display: grid; gap: 4px; }
.sum .tt { color: var(--ink); text-decoration: none; font-size: 16px; }
.sum small { color: var(--muted); }
.tools { display: flex; flex-wrap: wrap; gap: 8px; }
.btn.danger { color: var(--red); border-color: #e3b5a8; }
.ext { flex-basis: 100%; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.ext input { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; }
.tabs { display: flex; gap: 4px; overflow-x: auto; }
.tabs button { flex: none; border: 0; background: none; padding: 8px 12px; font-size: 14px; color: var(--muted); border-bottom: 2px solid transparent; cursor: pointer; }
.tabs button.on { color: var(--red); border-color: var(--red); font-weight: 600; }
.list { display: grid; gap: 8px; }
.person { display: flex; gap: 10px; align-items: flex-start; background: var(--paper); border-radius: 12px; padding: 10px 12px; }
.av { flex: none; width: 36px; height: 36px; border-radius: 50%; background: #c8b39a; color: #fff; display: grid; place-items: center; overflow: hidden; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.bd { flex: 1; min-width: 0; display: grid; gap: 2px; }
.bd small { color: var(--muted); font-size: 12px; }
.ans { margin: 4px 0 0; padding-inline-start: 18px; display: grid; gap: 4px; font-size: 13.5px; }
.ans li { display: grid; }
.ops { display: flex; gap: 6px; flex: none; }
.linkish { border: 0; background: none; color: var(--red, #9b1c1c); cursor: pointer; padding: 0; text-align: start; }
.empty { text-align: center; padding: 18px; }
.toast { position: fixed; left: 50%; bottom: 100px; transform: translateX(-50%); background: rgba(40, 28, 20, .88); color: #fff; padding: 8px 14px; border-radius: 10px; font-size: 14px; z-index: 90; }
.mc { z-index: 85; }
.mc textarea { width: 100%; box-sizing: border-box; font: inherit; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.noshows { color: #a14a2a !important; font-weight: 600; }
.sum .btn { justify-self: start; margin-top: 4px; }
.warn { background: #fff8e8; border: 1px solid #f0d49a; border-radius: 10px; padding: 8px 10px; color: #7a4c00; }
.side { display: grid; gap: 6px; }
.side .sh { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.side .row { display: flex; flex-wrap: wrap; gap: 8px; }
.side .linkish { text-decoration: none; }
</style>
